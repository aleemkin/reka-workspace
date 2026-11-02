package main

import (
	"context"
	pb "github.com/aleemkin/reka-contracts/rpc/v1"
	"github.com/aleemkin/reka-inference/internal/rpcserver"
	"github.com/aleemkin/reka-platform/telemetry"
	"github.com/aleemkin/reka-platform/transport"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func runGRPC(logger *slog.Logger) error {
	cfg, err := loadConfig()
	if err != nil {
		return err
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	obs, err := telemetry.Init(ctx, telemetry.Config{ServiceName: "reka-llm", Socket: os.Getenv("OTEL_SOCKET"), LogPath: os.Getenv("LOG_PATH")}, logger)
	if err != nil {
		return err
	}
	slog.SetDefault(obs.Logger)
	defer func() {
		flush, done := context.WithTimeout(context.Background(), 3*time.Second)
		defer done()
		_ = obs.Shutdown(flush)
	}()
	p, err := initializeProvider(ctx, cfg)
	if err != nil {
		return err
	}
	defer p.Close()
	server, health, err := transport.NewServerTimeout(transport.TaskTimeout, "core", "operator", "llm")
	if err != nil {
		return err
	}
	pb.RegisterLanguageModelServer(server, &rpcserver.Learning{Provider: p})
	address := os.Getenv("RPC_LISTEN")
	if address == "" {
		address = ":9091"
	}
	return transport.Serve(ctx, server, health, address)
}
