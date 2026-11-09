package main

import (
	"os"

	"github.com/aleemkin/reka/internal/app"
	"github.com/aleemkin/reka/internal/speech/workersai"
	"github.com/aleemkin/reka/internal/speech/workersai/accounts"
)

func work(args []string) error {
	cfg, err := app.ParseServerFlags(app.RoleTranscribe, args)
	if err != nil {
		return err
	}
	pool, err := accounts.LoadFile(os.Getenv("WORKERS_AI_ACCOUNTS_FILE"), true)
	if err != nil {
		return err
	}
	client, err := workersai.NewClient(pool, cfg.WorkersAIURL)
	if err != nil {
		return err
	}
	model := os.Getenv("WORKERS_AI_SPEECH_MODEL")
	if model == "" {
		model = "@cf/openai/whisper-large-v3-turbo"
	}
	cfg.ASR, err = workersai.NewTranscriber(client, model)
	if err != nil {
		return err
	}
	return app.RunConfigured(cfg)
}
