// Command server runs the hosted learning inference service.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"

	"github.com/aleemkin/reka-inference/internal/provider"
	"github.com/aleemkin/reka-inference/internal/provider/gemini"
)

type Config struct {
	Projects                                                                   []gemini.ProjectKeys
	APIKeys                                                                    []string
	Model, StarterModel, BalancedModel, FlagshipModel, Project, CommerceTarget string
	AllowedModels                                                              []string
}

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	if err := run(logger); err != nil {
		logger.Error("inference stopped", "error", err)
		os.Exit(1)
	}
}
func run(logger *slog.Logger) error { return runGRPC(logger) }
func loadConfig() (Config, error) {
	c := Config{StarterModel: strings.TrimSpace(os.Getenv("STARTER_MODEL")), BalancedModel: strings.TrimSpace(os.Getenv("BALANCED_MODEL")), FlagshipModel: strings.TrimSpace(os.Getenv("FLAGSHIP_MODEL")), Project: strings.TrimSpace(os.Getenv("GEMINI_PROJECT")), CommerceTarget: strings.TrimSpace(os.Getenv("COMMERCE_RPC_TARGET"))}
	c.Model = c.BalancedModel
	if c.StarterModel == "" || c.BalancedModel == "" || c.FlagshipModel == "" || c.Project == "" || c.CommerceTarget == "" {
		return c, errors.New("STARTER_MODEL, BALANCED_MODEL, FLAGSHIP_MODEL, GEMINI_PROJECT and COMMERCE_RPC_TARGET are required")
	}
	for _, x := range strings.Split(os.Getenv("LLM_ALLOWED_MODELS"), ",") {
		if x = strings.TrimSpace(x); x != "" {
			c.AllowedModels = append(c.AllowedModels, x)
		}
	}
	if raw := os.Getenv("GEMINI_PROJECT_KEYS_JSON"); raw != "" {
		if json.Unmarshal([]byte(raw), &c.Projects) != nil {
			return c, errors.New("invalid GEMINI_PROJECT_KEYS_JSON")
		}
		if err := gemini.ValidateProjects(c.Projects); err != nil {
			return c, err
		}
		return c, nil
	}
	raw := os.Getenv("GEMINI_API_KEYS")
	if raw == "" {
		raw = os.Getenv("GEMINI_API_KEY")
	}
	for _, key := range strings.Split(raw, ",") {
		if key = strings.TrimSpace(key); key != "" {
			c.APIKeys = append(c.APIKeys, key)
		}
	}
	if len(c.APIKeys) == 0 {
		return c, errors.New("GEMINI_API_KEYS is required")
	}
	return c, nil
}
func initializeProvider(ctx context.Context, c Config) (provider.Provider, error) {
	if len(c.Projects) > 0 {
		return gemini.NewProjectRouter(ctx, c.Projects, func(group gemini.ProjectKeys) (provider.Provider, error) {
			return initializeProvider(ctx, Config{APIKeys: group.APIKeys, Project: group.Project, Model: c.Model, StarterModel: c.StarterModel, BalancedModel: c.BalancedModel, FlagshipModel: c.FlagshipModel, AllowedModels: c.AllowedModels, CommerceTarget: c.CommerceTarget})
		})
	}
	ledger, err := gemini.OpenRemoteLedger(ctx, c.CommerceTarget)
	if err != nil {
		return nil, err
	}
	p, err := gemini.NewProvider(ctx, gemini.Config{APIKeys: c.APIKeys, AllowedModels: append([]string{c.StarterModel, c.BalancedModel, c.FlagshipModel}, c.AllowedModels...), Project: c.Project, Ledger: ledger, Model: c.Model, ProjectRPM: 15})
	if err != nil {
		ledger.Close()
		return nil, err
	}
	return p, nil
}
