// Command reka-inference serves learning tasks and speech transcription on
// Cloudflare Workers AI. It holds the account tokens and no database.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	"github.com/aleemkin/reka/internal/inference/rpcserver"
	"github.com/aleemkin/reka/internal/inference/workersai"
	"github.com/aleemkin/reka/internal/platform/probes"
	"github.com/aleemkin/reka/internal/platform/telemetry"
	"github.com/aleemkin/reka/internal/platform/transport"
	pool "github.com/aleemkin/reka/internal/platform/workersai"
)

// Default task routing. Each can be overridden by configuration.
const (
	DefaultExtractModel  = "@cf/qwen/qwen3.8-27b"
	DefaultQuestionModel = "@cf/qwen/qwen3.8-27b"
	DefaultJudgeModel    = "@cf/google/gemma-4-26b-a4b-it"
	DefaultSpeechModel   = "@cf/openai/whisper-large-v3-turbo"
)

// Config is the service configuration, read from the environment.
type Config struct {
	AccountsFile        string
	BaseURL             string
	CoreTarget          string
	Listen              string
	Models              rpcserver.Models
	SpeechModel         string
	NeuronsPer1KTokens  float64
	SpeechNeuronsPerMin float64
	SpeechConcurrency   int
	ThinkingOffModels   []string
}

func main() {
	if err := run(); err != nil {
		slog.Error("inference stopped", "error", err)
		os.Exit(1)
	}
}

func loadConfig(getenv func(string) string) (Config, error) {
	value := func(key, fallback string) string {
		if v := getenv(key); v != "" {
			return v
		}
		return fallback
	}
	c := Config{
		AccountsFile: getenv("WORKERS_AI_ACCOUNTS_FILE"),
		BaseURL:      getenv("WORKERS_AI_BASE_URL"),
		CoreTarget:   getenv("CORE_RPC_TARGET"),
		Listen:       value("RPC_LISTEN", ":9091"),
		Models: rpcserver.Models{
			Extract:  value("WORKERS_AI_EXTRACT_MODEL", DefaultExtractModel),
			Question: value("WORKERS_AI_QUESTION_MODEL", DefaultQuestionModel),
			Judge:    value("WORKERS_AI_JUDGE_MODEL", DefaultJudgeModel),
		},
		SpeechModel: value("WORKERS_AI_SPEECH_MODEL", DefaultSpeechModel),
	}
	if models := value("WORKERS_AI_THINKING_OFF_MODELS", DefaultExtractModel); models != "none" {
		for _, model := range strings.Split(models, ",") {
			if model = strings.TrimSpace(model); model != "" {
				c.ThinkingOffModels = append(c.ThinkingOffModels, model)
			}
		}
	}
	if c.CoreTarget == "" {
		return c, errors.New("CORE_RPC_TARGET is required")
	}
	var err error
	if c.NeuronsPer1KTokens, err = strconv.ParseFloat(value("WORKERS_AI_ESTIMATE_NEURONS_PER_1K_TOKENS", "400"), 64); err != nil || c.NeuronsPer1KTokens <= 0 {
		return c, errors.New("WORKERS_AI_ESTIMATE_NEURONS_PER_1K_TOKENS must be a positive number")
	}
	if c.SpeechNeuronsPerMin, err = strconv.ParseFloat(value("WORKERS_AI_SPEECH_NEURONS_PER_MINUTE", "47"), 64); err != nil || c.SpeechNeuronsPerMin <= 0 {
		return c, errors.New("WORKERS_AI_SPEECH_NEURONS_PER_MINUTE must be a positive number")
	}
	if c.SpeechConcurrency, err = strconv.Atoi(value("SPEECH_CONCURRENCY", "2")); err != nil || c.SpeechConcurrency < 1 || c.SpeechConcurrency > 64 {
		return c, fmt.Errorf("SPEECH_CONCURRENCY must be 1..64")
	}
	if getenv("REKA_DEVELOPMENT") == "1" {
		u, err := url.Parse(c.BaseURL)
		if err != nil || u.Host == "" {
			return c, errors.New("development inference requires an explicit loopback provider")
		}
		for _, address := range []string{c.Listen, c.CoreTarget, u.Host} {
			host, _, err := net.SplitHostPort(address)
			ip := net.ParseIP(host)
			if err != nil || (host != "localhost" && (ip == nil || !ip.IsLoopback())) {
				return c, errors.New("development inference requires loopback listeners and provider")
			}
		}
	}
	return c, nil
}

func run() error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	obs, err := telemetry.Init(ctx, telemetry.Config{ServiceName: "reka-inference", Endpoint: os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT")}, nil)
	if err != nil {
		return err
	}
	slog.SetDefault(obs.Logger)
	defer func() {
		flush, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		_ = obs.Shutdown(flush)
	}()
	cfg, err := loadConfig(os.Getenv)
	if err != nil {
		return err
	}
	accounts, err := pool.LoadFile(cfg.AccountsFile, true)
	if err != nil {
		return err
	}
	client, err := workersai.NewClient(accounts, cfg.BaseURL)
	if err != nil {
		return err
	}
	client.DisableThinking(cfg.ThinkingOffModels...)
	conn, err := transport.DialTimeout(cfg.CoreTarget, 10*time.Second)
	if err != nil {
		return err
	}
	admission, err := commerce.NewClient(ctx, conn)
	if err != nil {
		conn.Close()
		return err
	}
	defer admission.Close()
	generator, err := workersai.NewGenerator(client, admission, cfg.NeuronsPer1KTokens)
	if err != nil {
		return err
	}
	transcriber, err := workersai.NewTranscriber(client, admission, cfg.SpeechModel, cfg.SpeechNeuronsPerMin)
	if err != nil {
		return err
	}
	server, health, err := transport.NewServerTimeout(transport.TaskTimeout, "core", "operator")
	if err != nil {
		return err
	}
	pb.RegisterLanguageModelServer(server, &rpcserver.Learning{Provider: generator, Models: cfg.Models})
	pb.RegisterWhisperServer(server, rpcserver.NewSpeech(transcriber, cfg.SpeechConcurrency))
	probeErrs := probes.Go(ctx, func(context.Context) error { return nil })
	slog.Info("inference ready", "accounts", len(accounts), "extract_model", cfg.Models.Extract, "question_model", cfg.Models.Question, "judge_model", cfg.Models.Judge, "speech_model", cfg.SpeechModel)
	if err := transport.Serve(ctx, server, health, cfg.Listen); err != nil {
		return err
	}
	cancel()
	return <-probeErrs
}
