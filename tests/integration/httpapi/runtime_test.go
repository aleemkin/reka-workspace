package httpapi_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/app"
	"github.com/aleemkin/reka/internal/platform/postgres"
	"github.com/aleemkin/reka/internal/platform/postgres/bootstrap"
	"github.com/aleemkin/reka/internal/testkit/fakes"
	"github.com/aleemkin/reka/internal/testkit/pgtest"
)

func TestHTTPRuntimeWithoutCertificates(t *testing.T) {
	pool, dsn := pgtest.Open(t)
	database, err := postgres.Open(dsn, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	if err := database.Migrate(); err != nil {
		t.Fatal(err)
	}
	if err := bootstrap.WithLock(context.Background(), pool, func(conn *sql.Conn) error {
		return bootstrap.Activate(context.Background(), conn)
	}); err != nil {
		t.Fatal(err)
	}
	couch := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	t.Cleanup(couch.Close)
	t.Setenv("PROBE_ADDR", "127.0.0.1:0")
	cfg := app.DefaultConfig()
	cfg.DatabaseURL, cfg.HTTPAddr = dsn, "127.0.0.1:0"
	cfg.PublicBaseURL, cfg.Development = "https://reka.example", false
	cfg.CouchDBURL, cfg.CouchDBUser, cfg.CouchDBPassword = couch.URL, "test", "fixture-only"
	cfg.ChatGPTCredentialKey = "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="
	cfg.RecordingStorage = &fakes.Recordings{}
	cfg.GoogleClientID, cfg.GoogleClientSecret = "test-client", "fixture-only"
	cfg.GoogleRedirectURL = cfg.PublicBaseURL + "/api/v1/auth/google/callback"
	application, err := app.New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := application.Stop(ctx); err != nil {
			t.Error(err)
		}
	})
	if err := application.Start(context.Background()); err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	origin := fmt.Sprintf("http://127.0.0.1:%d", application.Port())
	for _, path := range []string{"/healthz", "/api/v1/health", "/readyz"} {
		response, err := client.Get(origin + path)
		if err != nil {
			t.Fatal(err)
		}
		var health map[string]any
		err = json.NewDecoder(response.Body).Decode(&health)
		response.Body.Close()
		if response.StatusCode != http.StatusOK || err != nil || response.TLS != nil {
			t.Fatalf("%s: status=%d, error=%v", path, response.StatusCode, err)
		}
		if path != "/readyz" {
			if health["status"] != "ok" || health["host"] != cfg.PublicBaseURL {
				t.Fatalf("invalid health response: %v", health)
			}
			for _, field := range []string{"spki_pin", "tls_mode"} {
				if _, exists := health[field]; exists {
					t.Errorf("obsolete health field: %s", field)
				}
			}
		}
	}
	response, err := client.Get(origin + "/api/v1/auth/google/login")
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusFound || len(response.Cookies()) != 1 || !response.Cookies()[0].Secure {
		t.Fatalf("public OAuth cookie lost HTTPS protection: status=%d", response.StatusCode)
	}
}
