package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/aleemkin/reka/internal/speech/pockettts"
)

func serve() error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	return pockettts.Serve(ctx, os.Getenv("REKA_TTS_ASSETS"))
}
