package app_test

import (
	"github.com/aleemkin/reka/internal/core/app"
	"testing"
)

func TestDevelopmentCannotBindHostedListeners(t *testing.T) {
	hostedEnv(t)
	cfg := app.DefaultConfig()
	cfg.Development = true
	if err := cfg.Validate(); err == nil {
		t.Fatal("development auth accepted a hosted origin")
	}
	cfg.PublicBaseURL = "https://localhost:8443"
	cfg.HTTPSAddr = "127.0.0.1:8443"
	cfg.InferenceRPCTarget = "localhost:9091"
	cfg.AdmissionListen = "127.0.0.1:9093"
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	cfg.AdmissionListen = "0.0.0.0:9093"
	if err := cfg.Validate(); err == nil {
		t.Fatal("public development admission accepted")
	}
}
