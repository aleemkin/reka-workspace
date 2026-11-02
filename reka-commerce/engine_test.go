package commerce

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/aleemkin/reka-platform/testdb"
	_ "github.com/jackc/pgx/v5/stdlib"
	"math"
	"net/url"
	"os"

	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testRate() RateCard {
	return RateCard{Version: "v1", Model: "model", InputPaisePerMillion: 100, CachedPaisePerMillion: 25, OutputPaisePerMillion: 500}
}
func testEngine(t *testing.T) *Engine {
	t.Helper()
	db, _ := testdb.Open(t)
	if err := Migrate(context.Background(), db); err != nil {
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
func TestPriceExactAndRejectsMetadataAndOverflow(t *testing.T) {
	p, err := Price(testRate(), measured())
	if err != nil || p != 8125 {
		t.Fatal(p, err)
	}
	for _, kind := range []string{"cache", "total", "unknown"} {
		u := measured()
		switch kind {
		case "cache":
			u.CachedTokens = 21
		case "total":
			u.TotalTokens++
		case "unknown":
			u.Known = false
		}
		if _, err = Price(testRate(), u); !errors.Is(err, ErrInvalidUsage) {
			t.Fatal(kind, err)
		}
	}
	r := testRate()
	r.OutputPaisePerMillion = math.MaxInt64
	if _, err = Estimate(r, 1, 2); err == nil {
		t.Fatal("overflow accepted")
	}
}
func TestChargeOnceCheckpointEncryptionAndFailure(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	fund(t, e, "owner", "fund", 10000)
	i := invocation("first")
	if err := reserve(e, i); err != nil {
		t.Fatal(err)
	}
	b, _ := e.Balance(ctx, "owner")
	if b.ReservedUnits != 9500 {
		t.Fatal(b)
	}
	for range 2 {
		if err := settle(e, i.ID, "success", measured()); err != nil {
			t.Fatal(err)
		}
	}
	b, _ = e.Balance(ctx, "owner")
	if b.BalanceUnits != 10000*UnitsPerPaise-8125 || b.ReservedUnits != 0 {
		t.Fatal(b)
	}
	c, err := e.LookupCall(ctx, "owner", i.LogicalCallID, "digest")
	if err != nil || !bytes.Equal(c.Response, measured().Response) {
		t.Fatal(c, err)
	}
	var sealed []byte
	if err = e.db.QueryRow("SELECT response FROM commerce_calls").Scan(&sealed); err != nil || bytes.Contains(sealed, []byte("private")) {
		t.Fatal("plaintext checkpoint", err)
	}
	if _, err = e.LookupCall(ctx, "owner", i.LogicalCallID, "other"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if foreign, _ := e.LookupCall(ctx, "foreign", i.LogicalCallID, "digest"); foreign != nil {
		t.Fatal("foreign checkpoint")
	}
	i = invocation("failed")
	if err = reserve(e, i); err != nil {
		t.Fatal(err)
	}
	if err = settle(e, i.ID, "failed", UsageReport{}); err != nil {
		t.Fatal(err)
	}
	invariants(t, e)
}
func TestUnknownExpiryMissingUsageAndLateEvidence(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	fund(t, e, "owner", "fund", 10000)
	i := invocation("unknown")
	if err := reserve(e, i); err != nil {
		t.Fatal(err)
	}
	if err := settle(e, i.ID, "success", UsageReport{Response: []byte("content")}); err != nil {
		t.Fatal(err)
	}
	b, _ := e.Balance(ctx, "owner")
	if b.ReservedUnits != 9500 {
		t.Fatal(b)
	}
	if err := e.Maintain(ctx, time.Now().Add(25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := settle(e, i.ID, "success", measured()); err != nil {
		t.Fatal(err)
	}
	b, _ = e.Balance(ctx, "owner")
	if b.ReservedUnits != 0 || b.BalanceUnits != 10000*UnitsPerPaise {
		t.Fatal(b)
	}
	usage, _ := e.ListUsage(ctx, "owner", Page{})
	if usage[0].Disposition != "platform_expense" || !usage[0].UsageKnown {
		t.Fatal(usage)
	}
	invariants(t, e)
}
func TestCapturedPaymentReplayAndUncertainOrder(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	c, err := e.CreateCheckout(ctx, "owner", "key", 10000)
	if err != nil || c.State != "created" {
		t.Fatal(c, err)
	}
	again, err := e.CreateCheckout(ctx, "owner", "key", 10000)
	if err != nil || again.State != "creation_unknown" {
		t.Fatal(again, err)
	}
	if _, err = e.CreateCheckout(ctx, "owner", "other", 10000); !errors.Is(err, ErrUnknownCall) {
		t.Fatal(err)
	}
	if _, err = e.CreateCheckout(ctx, "owner", "key", 20000); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	c, err = e.AttachOrder(ctx, "owner", c.ID, "order")
	if err != nil {
		t.Fatal(err)
	}
	cap := Capture{CheckoutID: c.ID, OrderID: "order", PaymentID: "pay", AmountPaise: 10000, Currency: "INR", Environment: "live"}
	if _, err = e.Capture(ctx, cap); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	cap.Environment = "test"
	cap.AmountPaise++
	if _, err = e.Capture(ctx, cap); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	cap.AmountPaise--
	for range 3 {
		if _, err = e.Capture(ctx, cap); err != nil {
			t.Fatal(err)
		}
	}
	receipts, _ := e.ListReceipts(ctx, "owner", Page{})
	foreign, _ := e.ListReceipts(ctx, "foreign", Page{})
	if len(receipts) != 1 || len(foreign) != 0 || receipts[0].MerchantStatus != "non_gst_registered" {
		t.Fatal(receipts, foreign)
	}
	invariants(t, e)
}
func TestRefundReservesPaidBalanceAndSurvivesUnknownExpiry(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	fund(t, e, "owner", "fund", 10000)
	r, err := e.PrepareRefund(ctx, "owner", "refund", "pay_fund", 9000)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Maintain(ctx, time.Now().Add(48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	b, _ := e.Balance(ctx, "owner")
	if b.ReservedUnits != 9000*UnitsPerPaise {
		t.Fatal(b)
	}
	if _, err = e.PrepareRefund(ctx, "owner", "other", "pay_fund", 9000); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	for range 2 {
		if _, err = e.CompleteRefund(ctx, r.ID, "rf_gateway", "processed"); err != nil {
			t.Fatal(err)
		}
	}
	b, _ = e.Balance(ctx, "owner")
	if b.BalanceUnits != 1000*UnitsPerPaise || b.ReservedUnits != 0 {
		t.Fatal(b)
	}
	if err = e.Adjust(ctx, "owner", "gift", 10000*UnitsPerPaise, "support compensation"); err != nil {
		t.Fatal(err)
	}
	if _, err = e.PrepareRefund(ctx, "owner", "excess", "pay_fund", 2000); !errors.Is(err, ErrBillingRequired) {
		t.Fatal(err)
	}
	invariants(t, e)
}
func TestShadowAndImmutableJournal(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	e.cfg.Mode = ModeShadow
	i := invocation("shadow")
	if err := reserve(e, i); err != nil {
		t.Fatal(err)
	}
	if err := settle(e, i.ID, "success", measured()); err != nil {
		t.Fatal(err)
	}
	b, _ := e.Balance(ctx, "owner")
	if b.BalanceUnits != 0 || b.ReservedUnits != 0 {
		t.Fatal(b)
	}
	usage, _ := e.ListUsage(ctx, "owner", Page{})
	if usage[0].ChargeUnits != 8125 || usage[0].Disposition != "shadow" {
		t.Fatal(usage)
	}
	fund(t, e, "owner", "fund", 10000)
	r := testRate()
	r.OutputPaisePerMillion++
	if err := e.PublishRate(ctx, r); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	for _, table := range []string{"commerce_journal", "commerce_entries", "commerce_rates", "commerce_receipts"} {
		if _, err := e.db.Exec("DELETE FROM " + table); err == nil {
			t.Fatalf("mutable %s", table)
		}
	}
	invariants(t, e)
}
func TestGatesAndBoundedCharge(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	fund(t, e, "owner", "fund", 10000)
	e.cfg.RequireRecoveryGate = true
	i := invocation("call")
	if err := reserve(e, i); !errors.Is(err, ErrRecoveryPaused) {
		t.Fatal(err)
	}
	if err := e.SetRecoveryGate(ctx, true, true); err != nil {
		t.Fatal(err)
	}
	if err := e.Suspend(ctx, "owner", true, "dispute"); err != nil {
		t.Fatal(err)
	}
	if err := reserve(e, i); !errors.Is(err, ErrSuspended) {
		t.Fatal(err)
	}
	if err := e.Suspend(ctx, "owner", false, "resolved"); err != nil {
		t.Fatal(err)
	}
	i.InputTokens = 1
	i.MaxOutputTokens = 1
	if err := reserve(e, i); err != nil {
		t.Fatal(err)
	}
	if err := settle(e, i.ID, "success", measured()); err != nil {
		t.Fatal(err)
	}
	b, _ := e.Balance(ctx, "owner")
	if b.BalanceUnits != 10000*UnitsPerPaise-600 {
		t.Fatal(b)
	}
	invariants(t, e)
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
	if err := Migrate(context.Background(), db); err != nil {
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
func TestPostgresIndependentPoolsAndClaimFencing(t *testing.T) {
	ctx := context.Background()
	e, dsn := postgresEngine(t)
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	peer, err := New(ctx, db, e.cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Adjust(ctx, "owner", "seed", 1000, "test funding"); err != nil {
		t.Fatal(err)
	}
	var accepted atomic.Int64
	var wg sync.WaitGroup
	for n := range 20 {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			engine := e
			if n%2 != 0 {
				engine = peer
			}
			i := invocation(fmt.Sprintf("concurrent-%d", n))
			i.InputTokens = 5
			i.MaxOutputTokens = 1
			err := reserve(engine, i)
			if err == nil {
				accepted.Add(1)
			} else if !errors.Is(err, ErrBillingRequired) {
				t.Error(err)
			}
		}(n)
	}
	wg.Wait()
	if accepted.Load() != 1 {
		t.Fatal("admitted", accepted.Load())
	}
	invariants(t, e)
	if _, err = e.db.Exec("CREATE TABLE jobs(id TEXT PRIMARY KEY,claim_token TEXT,status TEXT,lease_until BIGINT,tenant_id TEXT,tariff_version TEXT,model TEXT,billing_exempt INTEGER DEFAULT 0)"); err != nil {
		t.Fatal(err)
	}
	if _, err = e.db.Exec("INSERT INTO jobs VALUES('job','claim','running',$1,'owner','v1','model',0)", time.Now().Add(time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err = e.Adjust(ctx, "owner", "more", 100000, "test funding"); err != nil {
		t.Fatal(err)
	}
	i := invocation("fenced")
	i.JobID = "job"
	i.ClaimToken = "stale"
	if err = reserve(e, i); !errors.Is(err, ErrClaimLost) {
		t.Fatal(err)
	}
	i.ClaimToken = "claim"
	i.TenantID = "foreign"
	if err = reserve(e, i); !errors.Is(err, ErrClaimLost) {
		t.Fatal(err)
	}
	i.TenantID = "owner"
	if err = reserve(e, i); err != nil {
		t.Fatal(err)
	}
	if _, err = e.db.Exec("UPDATE jobs SET claim_token='new'"); err != nil {
		t.Fatal(err)
	}
	if err = settle(e, i.ID, "success", measured()); err != nil {
		t.Fatal("financial settlement incorrectly fenced", err)
	}
	if _, err = e.db.Exec("UPDATE jobs SET billing_exempt=1,tariff_version=''"); err != nil {
		t.Fatal(err)
	}
	legacy := invocation("legacy")
	legacy.JobID, legacy.ClaimToken, legacy.TariffVersion = "job", "new", ""
	legacy.InputTokens = 40000
	if err = reserve(e, legacy); err != nil {
		t.Fatal("legacy nonbillable job incorrectly constrained by paid input limits", err)
	}
	if err = settle(e, legacy.ID, "success", measured()); err != nil {
		t.Fatal(err)
	}
	var disposition string
	var charge int64
	if err = e.db.QueryRow("SELECT billing_disposition,charge_units FROM commerce_invocations WHERE id='legacy'").Scan(&disposition, &charge); err != nil || disposition != "legacy_nonbillable" || charge != 0 {
		t.Fatal(disposition, charge, err)
	}
	invariants(t, e)
}

func TestReconciliationRotatesPastUnpaidOrdersAndPoisonEvents(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	for i := range 103 {
		key := fmt.Sprintf("checkout-%03d", i)
		c, err := e.CreateCheckout(ctx, "owner", key, 10000)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = e.AttachOrder(ctx, "owner", c.ID, "order_"+key); err != nil {
			t.Fatal(err)
		}
		if _, err = e.IngestWebhook(ctx, key, "unhandled", []byte(`{}`)); err != nil {
			t.Fatal(err)
		}
	}
	for _, next := range []func() (int, error){
		func() (int, error) { rows, err := e.PendingCheckouts(ctx, 100); return len(rows), err },
		func() (int, error) { rows, err := e.PendingWebhooks(ctx, 100); return len(rows), err },
	} {
		for _, want := range []int{100, 3, 0} {
			if got, err := next(); err != nil || got != want {
				t.Fatal("reconciliation batch", got, want, err)
			}
		}
	}
	orders, refunds, events, err := e.ReconciliationOutstanding(ctx)
	if err != nil || orders != 0 || refunds != 0 || events != 103 {
		t.Fatal(orders, refunds, events, err)
	}
	// A retry remains due after its durable scheduling interval.
	if _, err = e.db.Exec("UPDATE commerce_webhooks SET next_attempt=0"); err != nil {
		t.Fatal(err)
	}
	if rows, err := e.PendingWebhooks(ctx, 100); err != nil || len(rows) != 100 {
		t.Fatal(len(rows), err)
	}
}

func TestVerificationBindingAndOutOfOrderRefunds(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	c := fund(t, e, "owner", "fund", 10000)
	for range 2 {
		if err := e.BindVerification(ctx, "owner", "verify-key", c.ID, c.PaymentID); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.BindVerification(ctx, "owner", "verify-key", c.ID, "different-payment"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if err := e.BindVerification(ctx, "foreign", "verify-key", c.ID, c.PaymentID); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign verification", err)
	}
	r, err := e.PrepareRefund(ctx, "owner", "refund", c.PaymentID, 100)
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"processed", "pending", "unknown", "processed"} {
		got, err := e.CompleteRefund(ctx, r.ID, "rf_test", state)
		if err != nil || got.State != "processed" {
			t.Fatal(got, err)
		}
	}
	if err = e.ApplyGatewayRefund(ctx, "rf_external", c.PaymentID, 200, "processed"); err != nil {
		t.Fatal(err)
	}
	b, err := e.Balance(ctx, "owner")
	if err != nil || !b.Suspended || b.BalanceUnits != 9700*UnitsPerPaise || b.ReservedUnits != 0 {
		t.Fatal(b, err)
	}
	invariants(t, e)
}

func TestInvocationSettlementUsesAdmissionModeSnapshot(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	fund(t, e, "owner", "fund", 10000)
	if err := reserve(e, invocation("enforced")); err != nil {
		t.Fatal(err)
	}
	e.cfg.Mode = ModeShadow
	if err := settle(e, "enforced", "success", measured()); err != nil {
		t.Fatal(err)
	}
	if err := reserve(e, invocation("shadow")); err != nil {
		t.Fatal(err)
	}
	e.cfg.Mode = ModeEnforced
	if err := settle(e, "shadow", "success", measured()); err != nil {
		t.Fatal(err)
	}
	b, _ := e.Balance(ctx, "owner")
	if b.BalanceUnits != 10000*UnitsPerPaise-8125 || b.ReservedUnits != 0 {
		t.Fatal(b)
	}
	invariants(t, e)
}

func TestExternalRefundUnknownRecoveryAndOriginalPaymentRefundCeiling(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	c := fund(t, e, "owner", "fund", 10000)
	var h Hold
	if err := e.withTx(ctx, func(tx *sql.Tx) error {
		b, err := e.lockAccount(ctx, tx, "owner")
		if err != nil {
			return err
		}
		h, err = e.createHold(ctx, tx, b, "in-flight", "invocation", 9000*UnitsPerPaise, "", "")
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := e.ApplyGatewayRefund(ctx, "external", c.PaymentID, 3000, "unknown"); err != nil {
		t.Fatal(err)
	}
	_, unknown, _, err := e.ReconciliationOutstanding(ctx)
	if err != nil || unknown != 1 {
		t.Fatal("unknown external refund not visible to recovery gate", unknown, err)
	}
	for _, state := range []string{"processed", "pending", "processed"} {
		if err = e.ApplyGatewayRefund(ctx, "external", c.PaymentID, 3000, state); err != nil {
			t.Fatal(err)
		}
	}
	b, _ := e.Balance(ctx, "owner")
	if !b.Suspended || b.BalanceUnits != 9000*UnitsPerPaise || b.ReservedUnits != 9000*UnitsPerPaise {
		t.Fatal(b)
	}
	var loss int64
	if err = e.db.QueryRow("SELECT -SUM(amount_units) FROM commerce_entries WHERE account='platform:external_refund_loss'").Scan(&loss); err != nil || loss != 2000*UnitsPerPaise {
		t.Fatal("reserved refund portion is not a platform expense", loss, err)
	}
	if err = e.ReleaseHold(ctx, "owner", h.ID); err != nil {
		t.Fatal(err)
	}
	if err = e.Suspend(ctx, "owner", false, "verified external refund reconciled"); err != nil {
		t.Fatal(err)
	}
	if _, err = e.PrepareRefund(ctx, "owner", "too-much", c.PaymentID, 8000); !errors.Is(err, ErrBillingRequired) {
		t.Fatal("refunded original cash became refundable again after resume", err)
	}
	r, err := e.PrepareRefund(ctx, "owner", "remaining", c.PaymentID, 7000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.CompleteRefund(ctx, r.ID, "remaining-refund", "processed"); err != nil {
		t.Fatal(err)
	}
	b, _ = e.Balance(ctx, "owner")
	if b.BalanceUnits != 2000*UnitsPerPaise || b.ReservedUnits != 0 {
		t.Fatal(b)
	}
	invariants(t, e)
}

func TestPostgresClaimExpiresWhileWaitingForMoneyLock(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	e, _ := postgresEngine(t)
	if err := e.Adjust(ctx, "owner", "fund", 100000, "test funds"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec("CREATE TABLE jobs(id TEXT PRIMARY KEY,claim_token TEXT,status TEXT,lease_until BIGINT,tenant_id TEXT,tariff_version TEXT,model TEXT,billing_exempt INTEGER DEFAULT 0)"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec("INSERT INTO jobs VALUES('job','claim','running',$1,'owner','v1','model',0)", time.Now().Add(150*time.Millisecond).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	blocking, err := e.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer blocking.Rollback()
	if _, err = e.lockAccount(ctx, blocking, "owner"); err != nil {
		t.Fatal(err)
	}
	i := invocation("expired-wait")
	i.JobID, i.ClaimToken = "job", "claim"
	i.Now = time.Now().Add(-time.Hour)
	done := make(chan error, 1)
	go func() { done <- reserve(e, i) }()
	time.Sleep(250 * time.Millisecond)
	if err = blocking.Commit(); err != nil {
		t.Fatal(err)
	}
	select {
	case err = <-done:
		if !errors.Is(err, ErrClaimLost) {
			t.Fatal("expired claim admitted after account lock wait", err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	var invocations int
	if err = e.db.QueryRow("SELECT COUNT(*) FROM commerce_invocations").Scan(&invocations); err != nil || invocations != 0 {
		t.Fatal(invocations, err)
	}
	invariants(t, e)
}
