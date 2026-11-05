package gemini

import (
	"bytes"
	"context"
	"database/sql"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-commerce/migrations"
	"github.com/aleemkin/reka-commerce/quota"
	"github.com/aleemkin/reka-commerce/rpcserver"
	v1 "github.com/aleemkin/reka-contracts/rpc/v1"
	"github.com/aleemkin/reka-platform/testdb"
	"github.com/aleemkin/reka-platform/transport"
	"github.com/aleemkin/reka-platform/transport/testkit"
	"google.golang.org/genai"
)

func commercialLedger(t *testing.T) *testLedger {
	t.Helper()
	l := openTestLedger(t, testDSN(t), Limits{RPM: 60000}, commerce.Config{Mode: commerce.ModeEnforced, RequireRecoveryGate: true, Models: []string{"model"}, CheckpointKey: bytes.Repeat([]byte{5}, 32), Rates: []commerce.RateCard{{Version: "v1", Model: "model", InputPaisePerMillion: 100, CachedPaisePerMillion: 25, OutputPaisePerMillion: 500}}})
	if err := l.commerce.SetRecoveryGate(context.Background(), true, true); err != nil {
		t.Fatal(err)
	}
	return l
}

// testProvider uses real HTTP and mTLS Commerce boundaries for both paid and
// unbilled requests. Tests supply only configuration and upstream behavior.
func testProvider(t *testing.T, ledger *testLedger, config Config, handler http.HandlerFunc) *Provider {
	t.Helper()
	config.Project, config.Ledger = "project", ledger.Ledger
	if config.Model == "" {
		config.Model = "model"
	}
	if config.APIKeys == nil {
		config.APIKeys = []string{"test"}
	}
	if config.ProjectRPM == 0 {
		config.ProjectRPM = 60000
	}
	var server *httptest.Server
	if handler != nil {
		server = httptest.NewServer(handler)
		t.Cleanup(server.Close)
	}
	instance, err := NewProvider(context.Background(), config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { instance.Close() })
	if server != nil {
		for _, slot := range instance.pool.slots {
			slot.client, err = genai.NewClient(context.Background(), &genai.ClientConfig{
				APIKey: "test", Backend: genai.BackendGeminiAPI,
				HTTPClient:  &http.Client{Transport: retryCaptureTransport{base: http.DefaultTransport}},
				HTTPOptions: genai.HTTPOptions{BaseURL: server.URL},
			})
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	return instance
}

type Limits = quota.Limits
type testLedger struct {
	*Ledger
	db *sql.DB
}

func testDSN(t *testing.T) string {
	t.Helper()
	pool, dsn := testdb.Open(t)
	if err := quota.Migrate(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	return dsn
}
func openTestLedger(t *testing.T, dsn string, limits Limits, cfg commerce.Config) *testLedger {
	t.Helper()
	ctx := context.Background()
	real, err := quota.OpenLedger(ctx, dsn, limits)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { real.Close() })
	if err = real.ConfigureCommerce(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	pki := testkit.New(t)
	pki.Role("commerce")
	server, _, err := transport.NewServer("operator")
	if err != nil {
		t.Fatal(err)
	}
	v1.RegisterCommerceServer(server, &rpcserver.Server{Engine: real.Commerce(), Ledger: real, Project: "project", Projects: map[string]bool{"project": true, "other": true}, Models: map[string]bool{"model": true, "balanced": true, "flagship": true}})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(listener)
	t.Cleanup(func() { server.Stop(); listener.Close() })
	pki.Role("operator")
	remote, err := OpenRemoteLedger(ctx, listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { remote.Close() })
	return &testLedger{Ledger: remote, db: real.DB()}
}
