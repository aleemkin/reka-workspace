package main

import (
	"flag"

	"github.com/aleemkin/reka/internal/core/app"
)

func parseServerFlags(role string, args []string) (app.Config, error) {
	cfg := app.DefaultConfig()
	cfg.Role = role

	fs := flag.NewFlagSet(role, flag.ContinueOnError)
	fs.StringVar(&cfg.DatabaseURL, "database-url", cfg.DatabaseURL, "PostgreSQL DSN")
	fs.StringVar(&cfg.DataDir, "data", cfg.DataDir, "Root directory for persistent server data, certificates, and state")
	fs.StringVar(&cfg.HTTPSAddr, "https-addr", cfg.HTTPSAddr, "TCP listen address (:0 lets the OS automatically assign any free port)")
	fs.StringVar(&cfg.FFmpegPath, "ffmpeg-path", cfg.FFmpegPath, "Path to ffmpeg binary for audio transcoding fallback")
	fs.StringVar(&cfg.ServerID, "server-id", cfg.ServerID, "Server identifier / node ULID (defaults to SERVER_ID environment variable)")
	fs.StringVar(&cfg.GoogleClientID, "google-client-id", cfg.GoogleClientID, "Google OAuth 2 client ID (defaults to GOOGLE_CLIENT_ID environment variable)")
	fs.StringVar(&cfg.GoogleClientSecret, "google-client-secret", cfg.GoogleClientSecret, "Google OAuth 2 client secret (defaults to GOOGLE_CLIENT_SECRET environment variable)")
	fs.StringVar(&cfg.GoogleRedirectURL, "google-redirect-url", cfg.GoogleRedirectURL, "Google OAuth 2 redirect URI (defaults to GOOGLE_REDIRECT_URL environment variable)")

	if err := fs.Parse(args); err != nil {
		return app.Config{}, err
	}

	if err := cfg.Validate(); err != nil {
		return app.Config{}, err
	}

	cfg.Version = version
	return cfg, nil
}
