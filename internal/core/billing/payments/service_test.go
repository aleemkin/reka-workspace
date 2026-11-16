package payments

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	commerce "github.com/aleemkin/reka/internal/core/billing/accounting"
	"github.com/aleemkin/reka/internal/core/billing/migrations"
	"github.com/aleemkin/reka/internal/core/billing/payment/razorpay"
	"github.com/aleemkin/reka/internal/platform/testdb"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func paymentDatabase(t *testing.T) *sql.DB {
	t.Helper()
	pool, _ := testdb.Open(t)
	if err := migrations.Apply(context.Background(), pool); err != nil {
		t.Fatal(err)
	}
	return pool
}
func TestLostOrderResponseAndVerifiedCaptureReconcile(t *testing.T) {
	database := paymentDatabase(t)
	ctx := context.Background()
	engine, e := commerce.New(ctx, database, commerce.Config{Mode: "shadow", MerchantName: "Test merchant"})
	if e != nil {
		t.Fatal(e)
	}
	var mu sync.Mutex
	calls := 0
	receipt := ""
	captured := false
	gateway, e := razorpay.New(razorpay.Config{KeyID: "rzp_test_id", KeySecret: "key", WebhookSecret: "webhook", Environment: "test", HTTPClient: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		defer mu.Unlock()
		var result any
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/orders":
			calls++
			var body struct {
				Receipt string `json:"receipt"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			receipt = body.Receipt
			return nil, errors.New("response lost after gateway creation")
		case r.URL.Path == "/v1/orders":
			result = map[string]any{"items": []razorpay.Order{{ID: "order1", Receipt: receipt, Amount: 10000, Currency: "INR", Status: "created"}}}
		case r.URL.Path == "/v1/orders/order1":
			result = razorpay.Order{ID: "order1", Receipt: receipt, Amount: 10000, Currency: "INR"}
		case r.URL.Path == "/v1/orders/order1/payments":
			items := []razorpay.Payment{}
			if captured {
				items = append(items, razorpay.Payment{ID: "pay1", OrderID: "order1", Amount: 10000, Currency: "INR", Status: "captured", Captured: true})
			}
			result = map[string]any{"items": items}
		case r.URL.Path == "/v1/payments/pay1":
			result = razorpay.Payment{ID: "pay1", OrderID: "order1", Amount: 10000, Currency: "INR", Status: "captured", Captured: true}
		default:
			t.Fatalf("unexpected gateway request %s %s", r.Method, r.URL)
		}
		b, _ := json.Marshal(result)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(b)))}, nil
	})}})
	if e != nil {
		t.Fatal(e)
	}
	svc := &Service{Engine: engine, Gateway: gateway}
	checkout, e := svc.Checkout(ctx, "tenant", "stable-checkout", 10000)
	if e == nil || checkout.ID == "" {
		t.Fatalf("unknown creation lost intent %+v %v", checkout, e)
	}
	retry, e := svc.Checkout(ctx, "tenant", "stable-checkout", 10000)
	if e != nil || retry.State != "creation_unknown" || calls != 1 {
		t.Fatalf("blind duplicate order %+v %v calls=%d", retry, e, calls)
	}
	if e = svc.Reconcile(ctx); e != nil {
		t.Fatal(e)
	}
	checkout, e = engine.GetCheckout(ctx, "tenant", checkout.ID)
	if e != nil || checkout.OrderID != "order1" {
		t.Fatalf("%+v %v", checkout, e)
	}
	forged := context.Background()
	if _, e = svc.Verify(forged, "foreign", checkout.ID, "pay1", "bad"); !errors.Is(e, commerce.ErrNotFound) {
		t.Fatal("foreign checkout access", e)
	}
	balance, _ := engine.Balance(ctx, "tenant")
	if balance.BalanceUnits != 0 {
		t.Fatal("uncaptured payment credited")
	}
	captured = true
	raw := []byte(`{"event":"payment.captured","payload":{"payment":{"entity":{"id":"pay1","order_id":"order1"}}}}`)
	mac := hmac.New(sha256.New, []byte("webhook"))
	mac.Write(raw)
	signature := hex.EncodeToString(mac.Sum(nil))
	if e = svc.Webhook(ctx, "event1", raw, signature); e != nil {
		t.Fatal(e)
	}
	if e = svc.Webhook(ctx, "event1", raw, signature); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e = svc.Reconcile(ctx); e != nil {
			t.Fatal(e)
		}
	}
	balance, _ = engine.Balance(ctx, "tenant")
	if balance.BalanceUnits != 10000*commerce.UnitsPerPaise {
		t.Fatalf("duplicate/missing credit %+v", balance)
	}
	receipts, _ := engine.ListReceipts(ctx, "tenant", commerce.Page{Limit: 10})
	if len(receipts) != 1 || receipts[0].MerchantStatus != "non_gst_registered" {
		t.Fatalf("receipts %+v", receipts)
	}
	if e = engine.CheckInvariants(ctx); e != nil {
		t.Fatal(e)
	}
}

func TestCaptureIdentityRefundAndVerificationIdempotency(t *testing.T) {
	database := paymentDatabase(t)
	ctx := context.Background()
	engine, err := commerce.New(ctx, database, commerce.Config{Mode: "shadow", MerchantName: "Test merchant"})
	if err != nil {
		t.Fatal(err)
	}
	checkout, err := engine.CreateCheckout(ctx, "owner", "checkout-original", 10000)
	if err != nil {
		t.Fatal(err)
	}
	checkout, err = engine.AttachOrder(ctx, "owner", checkout.ID, "order1")
	if err != nil {
		t.Fatal(err)
	}
	order := razorpay.Order{ID: "order1", Receipt: checkout.ID, Amount: 10000, Currency: "INR"}
	payment := razorpay.Payment{ID: "pay1", OrderID: "order1", Amount: 10000, Currency: "INR", Status: "captured", Captured: true}
	gateway, err := razorpay.New(razorpay.Config{KeyID: "rzp_test_id", KeySecret: "secret", Environment: "test", HTTPClient: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		var entity any = payment
		if strings.HasPrefix(r.URL.Path, "/v1/orders/") {
			entity = order
		}
		body, _ := json.Marshal(entity)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})}})
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{Engine: engine, Gateway: gateway}
	signature := func(id string) string {
		mac := hmac.New(sha256.New, []byte("secret"))
		mac.Write([]byte("order1|" + id))
		return hex.EncodeToString(mac.Sum(nil))
	}
	for _, mutate := range []func(){func() { order.ID = "substituted" }, func() { payment.ID = "substituted" }, func() { payment.AmountRefunded = 1000 }} {
		originalOrder, originalPayment := order, payment
		mutate()
		if _, err = svc.VerifyIdempotent(ctx, "owner", "verify-payment", checkout.ID, "pay1", signature("pay1")); err == nil {
			t.Fatal("invalid capture accepted")
		}
		balance, _ := engine.Balance(ctx, "owner")
		if balance.BalanceUnits != 0 {
			t.Fatal("invalid capture credited")
		}
		order, payment = originalOrder, originalPayment
	}
	for range 2 {
		if _, err = svc.VerifyIdempotent(ctx, "owner", "verify-payment", checkout.ID, "pay1", signature("pay1")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = svc.VerifyIdempotent(ctx, "owner", "verify-payment", checkout.ID, "pay2", signature("pay2")); !errors.Is(err, commerce.ErrConflict) {
		t.Fatalf("verification key accepted different payment: %v", err)
	}
	balance, _ := engine.Balance(ctx, "owner")
	if balance.BalanceUnits != 10000*commerce.UnitsPerPaise {
		t.Fatalf("duplicate or missing capture: %+v", balance)
	}
}

func TestReconcileContinuesPastPoisonEventsAndOrders(t *testing.T) {
	database := paymentDatabase(t)
	ctx := context.Background()
	engine, err := commerce.New(ctx, database, commerce.Config{Mode: "shadow", MerchantName: "Test merchant"})
	if err != nil {
		t.Fatal(err)
	}
	bad, err := engine.CreateCheckout(ctx, "bad", "bad-checkout", 10000)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = database.ExecContext(ctx, engine.Bind("UPDATE commerce_checkouts SET created_at=$1 WHERE id=$2"), time.Now().Add(-time.Hour).UnixMilli(), bad.ID); err != nil {
		t.Fatal(err)
	}
	good, err := engine.CreateCheckout(ctx, "good", "good-checkout", 10000)
	if err != nil {
		t.Fatal(err)
	}
	good, err = engine.AttachOrder(ctx, "good", good.ID, "order1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = engine.IngestWebhook(ctx, "poison-event", "payment.dispute.created", []byte(`{"payload":{"dispute":{"entity":{}}}}`)); err != nil {
		t.Fatal(err)
	}
	if _, err = engine.IngestWebhook(ctx, "valid-event", "payment.captured", []byte(`{"payload":{"payment":{"entity":{"id":"pay1","order_id":"order1"}}}}`)); err != nil {
		t.Fatal(err)
	}
	gateway, err := razorpay.New(razorpay.Config{KeyID: "rzp_test_id", KeySecret: "secret", Environment: "test", HTTPClient: &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		var result any
		switch r.URL.Path {
		case "/v1/orders":
			result = map[string]any{"items": []any{}}
		case "/v1/orders/order1":
			result = razorpay.Order{ID: "order1", Receipt: good.ID, Amount: 10000, Currency: "INR"}
		case "/v1/orders/order1/payments":
			result = map[string]any{"items": []any{}}
		case "/v1/payments/pay1":
			result = razorpay.Payment{ID: "pay1", OrderID: "order1", Amount: 10000, Currency: "INR", Status: "captured", Captured: true}
		default:
			t.Errorf("unexpected request %s", r.URL)
		}
		body, _ := json.Marshal(result)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
	})}})
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{Engine: engine, Gateway: gateway}
	if err = svc.Reconcile(ctx); err == nil {
		t.Fatal("unresolved events and orders not reported")
	}
	balance, _ := engine.Balance(ctx, "good")
	if balance.BalanceUnits != 10000*commerce.UnitsPerPaise {
		t.Fatal("unrelated valid event starved", balance)
	}
	var state string
	if err = database.QueryRowContext(ctx, `SELECT state FROM commerce_webhooks WHERE id='valid-event'`).Scan(&state); err != nil || state != "done" {
		t.Fatal(state, err)
	}
}

func TestDisabledBillingNeverDispatchesGatewayMutations(t *testing.T) {
	database := paymentDatabase(t)
	ctx := context.Background()
	engine, err := commerce.New(ctx, database, commerce.Config{Mode: commerce.ModeOff, MerchantName: "Test"})
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	gateway, err := razorpay.New(razorpay.Config{KeyID: "rzp_test_id", KeySecret: "secret", WebhookSecret: "webhook", Environment: "test", HTTPClient: &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) {
		calls++
		return nil, errors.New("gateway must not be called")
	})}})
	if err != nil {
		t.Fatal(err)
	}
	svc := &Service{Engine: engine, Gateway: gateway}
	if svc.PaymentsEnabled() {
		t.Fatal("payments enabled on disabled deployment")
	}
	if _, err = svc.Checkout(ctx, "tenant", "disabled-checkout", 10000); !errors.Is(err, ErrPaymentsUnavailable) {
		t.Fatal("checkout accepted", err)
	}
	if _, err = svc.Verify(ctx, "tenant", "checkout", "payment", "signature"); !errors.Is(err, ErrPaymentsUnavailable) {
		t.Fatal("verification accepted", err)
	}
	if err = svc.Reconcile(ctx); !errors.Is(err, ErrPaymentsUnavailable) {
		t.Fatal("reconciliation accepted", err)
	}
	if err = svc.Webhook(ctx, "event", []byte(`{"event":"payment.captured"}`), "signature"); !errors.Is(err, ErrPaymentsUnavailable) {
		t.Fatal("webhook accepted", err)
	}
	var checkouts, webhooks int
	if err = database.QueryRow(`SELECT (SELECT COUNT(*) FROM commerce_checkouts),(SELECT COUNT(*) FROM commerce_webhooks)`).Scan(&checkouts, &webhooks); err != nil || checkouts != 0 || webhooks != 0 || calls != 0 {
		t.Fatal("disabled gateway persisted or dispatched work", checkouts, webhooks, calls, err)
	}
}
