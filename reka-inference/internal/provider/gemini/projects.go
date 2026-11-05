package gemini

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"time"

	"github.com/aleemkin/reka-contracts/commerce"
	"github.com/aleemkin/reka-inference/internal/provider"
	"github.com/aleemkin/reka-inference/internal/provider/resilience"
	"google.golang.org/genai"
)

// ProjectKeys explicitly associates credentials with a stable Google project.
// Never infer quota capacity from the number of API keys.
type ProjectKeys struct {
	Project string   `json:"project"`
	APIKeys []string `json:"api_keys"`
}

func ValidateProjects(groups []ProjectKeys) error {
	projects, keys := map[string]bool{}, map[string]bool{}
	if len(groups) == 0 {
		return errors.New("Gemini projects required")
	}
	for _, group := range groups {
		if strings.TrimSpace(group.Project) == "" || strings.TrimSpace(group.Project) != group.Project || projects[group.Project] || len(group.APIKeys) == 0 {
			return errors.New("invalid or duplicate Gemini project")
		}
		projects[group.Project] = true
		for _, key := range group.APIKeys {
			if strings.TrimSpace(key) == "" || strings.TrimSpace(key) != key || keys[key] {
				return errors.New("empty or duplicate Gemini key")
			}
			keys[key] = true
		}
	}
	return nil
}

type ProjectRouter struct {
	providers []provider.Provider
	next      atomic.Uint64
}

func NewProjectRouter(ctx context.Context, groups []ProjectKeys, build func(ProjectKeys) (provider.Provider, error)) (*ProjectRouter, error) {
	if err := ValidateProjects(groups); err != nil {
		return nil, err
	}
	router := &ProjectRouter{}
	for _, group := range groups {
		if err := ctx.Err(); err != nil {
			router.Close()
			return nil, err
		}
		instance, err := build(group)
		if err != nil {
			router.Close()
			return nil, err
		}
		router.providers = append(router.providers, instance)
	}
	return router, nil
}

func (router *ProjectRouter) GenerateContent(ctx context.Context, request provider.GenerateRequest) (*provider.GenerateResponse, error) {
	start := int((router.next.Add(1) - 1) % uint64(len(router.providers)))
	var earliest time.Time
	for offset := range router.providers {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		result, err := router.providers[(start+offset)%len(router.providers)].GenerateContent(ctx, request)
		if err == nil {
			return result, nil
		}
		var deferred interface{ RetryAt() time.Time }
		var upstream genai.APIError
		at := time.Now().Add(time.Minute)
		switch {
		case errors.As(err, &deferred):
			at = deferred.RetryAt()
		case errors.Is(err, resilience.ErrCircuitOpen):
		case errors.As(err, &upstream) && (upstream.Code == 500 || upstream.Code == 502 || upstream.Code == 503 || upstream.Code == 504):
		default:
			// Uncertain execution and accounting conflicts must never trigger a
			// second provider call; preserve checkpoint reconciliation.
			return nil, err
		}
		if earliest.IsZero() || at.Before(earliest) {
			earliest = at
		}
	}
	return nil, &commerce.RetryError{At: earliest}
}

func (router *ProjectRouter) Close() error {
	var result error
	for _, instance := range router.providers {
		result = errors.Join(result, instance.Close())
	}
	return result
}
