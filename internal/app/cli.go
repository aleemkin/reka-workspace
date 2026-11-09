package app

import (
	"context"
	"flag"
	"fmt"
)

// ParseServerFlags parses command-line flags and populates an Config instance for API or Worker roles.
func ParseServerFlags(role string, args []string) (Config, error) {
	cfg := DefaultConfig()
	cfg.Role = role

	fs := flag.NewFlagSet(role, flag.ContinueOnError)
	fs.StringVar(&cfg.DatabaseURL, "database-url", cfg.DatabaseURL, "PostgreSQL DSN")
	fs.StringVar(&cfg.HTTPAddr, "http-addr", cfg.HTTPAddr, "TCP listen address (:0 lets the OS automatically assign any free port)")
	fs.StringVar(&cfg.ServerID, "server-id", cfg.ServerID, "Server identifier / node ULID (defaults to SERVER_ID environment variable)")
	fs.StringVar(&cfg.GoogleClientID, "google-client-id", cfg.GoogleClientID, "Google OAuth 2 client ID (defaults to GOOGLE_CLIENT_ID environment variable)")
	fs.StringVar(&cfg.GoogleClientSecret, "google-client-secret", cfg.GoogleClientSecret, "Google OAuth 2 client secret (defaults to GOOGLE_CLIENT_SECRET environment variable)")
	fs.StringVar(&cfg.GoogleRedirectURL, "google-redirect-url", cfg.GoogleRedirectURL, "Google OAuth 2 redirect URI (defaults to GOOGLE_REDIRECT_URL environment variable)")

	if err := fs.Parse(args); err != nil {
		return Config{}, err
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}

	return cfg, nil
}

func RunCommand(role string, args []string) error {
	cfg, err := ParseServerFlags(role, args)
	if err != nil {
		return fmt.Errorf("parsing flags: %w", err)
	}
	return RunConfigured(cfg)
}

func RunConfigured(cfg Config) error {
	application, err := New(cfg, nil)
	if err != nil {
		return fmt.Errorf("starting: %w", err)
	}
	return application.Run(context.Background())
}
