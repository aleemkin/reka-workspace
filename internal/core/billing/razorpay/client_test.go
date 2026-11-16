package razorpay

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func sign(key string, b []byte) string {
	h := hmac.New(sha256.New, []byte(key))
	h.Write(b)
	return hex.EncodeToString(h.Sum(nil))
}
func TestSignaturesAndCaptureBinding(t *testing.T) {
	c, e := New(Config{KeyID: "rzp_test_id", KeySecret: "secret", WebhookSecret: "webhook", Environment: "test"})
	if e != nil {
		t.Fatal(e)
	}
	if !c.VerifyCheckout("order1", "pay1", sign("secret", []byte("order1|pay1"))) || c.VerifyCheckout("order2", "pay1", sign("secret", []byte("order1|pay1"))) {
		t.Fatal("checkout signature binding")
	}
	raw := []byte(`{"event":"payment.captured"}`)
	if !c.VerifyWebhook(raw, sign("webhook", raw)) || c.VerifyWebhook(append(raw, ' '), sign("webhook", raw)) {
		t.Fatal("webhook must sign exact raw bytes")
	}
	o := Order{ID: "order1", Receipt: "checkout", Amount: 10000, Currency: "INR"}
	p := Payment{ID: "pay1", OrderID: o.ID, Amount: o.Amount, Currency: "INR", Status: "captured", Captured: true}
	if e := VerifyCapture(o, p, "checkout", 10000); e != nil {
		t.Fatal(e)
	}
	p.Amount++
	if e := VerifyCapture(o, p, "checkout", 10000); e == nil {
		t.Fatal("amount substitution accepted")
	}
	p.Amount = o.Amount
	p.Status = "authorized"
	if e := VerifyCapture(o, p, "checkout", 10000); e == nil {
		t.Fatal("uncaptured payment accepted")
	}
	if _, e := New(Config{KeyID: "rzp_live_id", KeySecret: "secret", Environment: "test"}); e == nil {
		t.Fatal("environment mismatch accepted")
	}
}
func TestBoundedRequestsAndRefundIdempotency(t *testing.T) {
	calls := 0
	c, e := New(Config{KeyID: "rzp_test_id", KeySecret: "secret", Environment: "test", HTTPClient: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		id, secret, ok := r.BasicAuth()
		if !ok || id != "rzp_test_id" || secret != "secret" {
			t.Fatal("missing server auth")
		}
		if r.Header.Get("X-Refund-Idempotency") != "stable-refund" {
			t.Fatal("refund idempotency omitted")
		}
		b, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(b), `"amount":10000`) {
			t.Fatal(string(b))
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"rfnd_1","payment_id":"pay1","amount":10000,"currency":"INR","status":"pending"}`))}, nil
	})}})
	if e != nil {
		t.Fatal(e)
	}
	for range 2 {
		r, e := c.Refund(context.Background(), "pay1", 10000, "stable-refund")
		if e != nil || r.ID != "rfnd_1" {
			t.Fatalf("%+v %v", r, e)
		}
	}
	if calls != 2 {
		t.Fatal(calls)
	}
	c.http.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(strings.Repeat("x", (1<<20)+1)))}, nil
	})
	if _, e := c.GetPayment(context.Background(), "pay1"); e == nil {
		t.Fatal("oversized response accepted")
	}
	c.http.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 401, Body: io.NopCloser(strings.NewReader("sensitive upstream response"))}, nil
	})
	if _, e := c.GetPayment(context.Background(), "pay1"); e == nil || strings.Contains(e.Error(), "sensitive") {
		t.Fatal("upstream response leaked")
	}
}

func TestFetchedEntityIdentityMustMatchRequest(t *testing.T) {
	for _, path := range []string{"order", "payment", "refund", "order-payments"} {
		t.Run(path, func(t *testing.T) {
			c, err := New(Config{KeyID: "rzp_test_id", KeySecret: "secret", Environment: "test", HTTPClient: &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
				body := `{"id":"another-entity","order_id":"another-order"}`
				if path == "order-payments" {
					body = `{"items":[{"id":"payment","order_id":"another-order"}]}`
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
			})}})
			if err != nil {
				t.Fatal(err)
			}
			switch path {
			case "order":
				_, err = c.GetOrder(context.Background(), "requested")
			case "payment":
				_, err = c.GetPayment(context.Background(), "requested")
			case "refund":
				_, err = c.GetRefund(context.Background(), "requested")
			case "order-payments":
				_, err = c.ListOrderPayments(context.Background(), "requested")
			}
			if err == nil {
				t.Fatal("substituted identity accepted")
			}
		})
	}
}

func TestInjectedClientCannotForwardMerchantCredentialsOnRedirect(t *testing.T) {
	calls := 0
	c, err := New(Config{KeyID: "rzp_test_id", KeySecret: "merchant-secret", Environment: "test", HTTPClient: &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Host != "api.razorpay.com" {
			t.Error("merchant credentials followed redirect", r.URL.Host)
		}
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://untrusted.example/payment"}}, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = c.GetPayment(context.Background(), "pay1"); err == nil || calls != 1 {
		t.Fatalf("unexpected redirect behavior: requests=%d err=%v", calls, err)
	}
}
