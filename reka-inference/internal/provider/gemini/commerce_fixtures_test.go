package gemini

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"google.golang.org/genai"
)

func commercialLedger(t *testing.T) *testLedger {
	t.Helper()
	l, err := openTestLedger(t, context.Background(), testDSN(t), Limits{RPM: 60000}, commerce.Config{Mode: commerce.ModeEnforced, RequireRecoveryGate: true, Models: []string{"model"}, CheckpointKey: bytes.Repeat([]byte{5}, 32), Rates: []commerce.RateCard{{Version: "v1", Model: "model", InputPaisePerMillion: 100, CachedPaisePerMillion: 25, OutputPaisePerMillion: 500}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = l.commerce.SetRecoveryGate(context.Background(), true, true); err != nil {
		t.Fatal(err)
	}
	return l
}

func commercialProvider(t *testing.T, l *testLedger, handler http.HandlerFunc) *Provider {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	p, err := NewProvider(context.Background(), Config{APIKeys: []string{"test"}, Project: "project", Model: "model", RPMPerKey: 60000, Ledger: l.Ledger})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.Close() })
	client, err := genai.NewClient(context.Background(), &genai.ClientConfig{APIKey: "test", Backend: genai.BackendGeminiAPI, HTTPOptions: genai.HTTPOptions{BaseURL: server.URL}})
	if err != nil {
		t.Fatal(err)
	}
	p.pool.slots[0].client = client
	return p
}
