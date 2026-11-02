package accounting

import (
	"bytes"
	"context"
	"database/sql"
	"net/url"
	"os"
	"testing"

	"github.com/aleemkin/reka-commerce/migrations"
	"github.com/aleemkin/reka-platform/testdb"
	_ "github.com/jackc/pgx/v5/stdlib"
)

func testRate() RateCard {
	return RateCard{Version: "v1", Model: "model", InputPaisePerMillion: 100, CachedPaisePerMillion: 25, OutputPaisePerMillion: 500}
}

func testEngine(t *testing.T) *Engine {
	t.Helper()
	db, _ := testdb.Open(t)
	if err := migrations.Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	e, err := New(context.Background(), db, Config{Mode: ModeOff, CheckpointKey: bytes.Repeat([]byte{1}, 32), Rates: []RateCard{testRate()}})
	if err != nil {
		t.Fatal(err)
	}
	e.cfg.Mode = ModeEnforced
	return e
}

func fund(t *testing.T, e *Engine, tenant, key string, paise int64) Checkout {
	t.Helper()
	ctx := context.Background()
	c, err := e.CreateCheckout(ctx, tenant, key, paise)
	if err != nil {
		t.Fatal(err)
	}
	c, err = e.AttachOrder(ctx, tenant, c.ID, "order_"+key)
	if err != nil {
		t.Fatal(err)
	}
	c, err = e.Capture(ctx, Capture{CheckoutID: c.ID, OrderID: c.OrderID, PaymentID: "pay_" + key, AmountPaise: paise, Currency: "INR", Environment: "test"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func invocation(id string) Invocation {
	return Invocation{ID: id, TenantID: "owner", LogicalCallID: id, Fingerprint: "digest", Model: "model", TariffVersion: "v1", InputTokens: 20, MaxOutputTokens: 15}
}

func measured() UsageReport {
	return UsageReport{Known: true, InputTokens: 20, CachedTokens: 5, OutputTokens: 10, ThinkingTokens: 3, TotalTokens: 33, ActualModel: "model-actual", Response: []byte(`{"content":"private response"}`)}
}

func reserve(e *Engine, i Invocation) error {
	return e.withTx(context.Background(), func(tx *sql.Tx) error { return e.ReserveInvocationTx(context.Background(), tx, i) })
}

func settle(e *Engine, id, outcome string, u UsageReport) error {
	return e.withTx(context.Background(), func(tx *sql.Tx) error { return e.SettleInvocationTx(context.Background(), tx, id, outcome, u) })
}

func invariants(t *testing.T, e *Engine) {
	t.Helper()
	if err := e.CheckInvariants(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func postgresEngine(t *testing.T) (*Engine, string) {
	t.Helper()
	dsn := os.Getenv("COMMERCE_TEST_DATABASE_URL")
	if dsn == "" {
		t.Fatal("COMMERCE_TEST_DATABASE_URL is required")
	}
	admin, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "commerce_test_" + uid()
	if _, err = admin.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := sql.Open("pgx", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close(); admin.Exec("DROP SCHEMA " + schema + " CASCADE"); admin.Close() })
	if err := migrations.Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	e, err := New(context.Background(), db, Config{Mode: ModeEnforced, RequireRecoveryGate: true, Models: []string{"model"}, CheckpointKey: bytes.Repeat([]byte{2}, 32), Rates: []RateCard{testRate()}})
	if err != nil {
		t.Fatal(err)
	}
	if err = e.SetRecoveryGate(context.Background(), true, true); err != nil {
		t.Fatal(err)
	}
	return e, u.String()
}
