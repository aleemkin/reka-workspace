// Package razorpay implements the bounded server-to-server Razorpay boundary.
package razorpay

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Config struct {
	KeyID, KeySecret, WebhookSecret, Environment, BaseURL string
	HTTPClient                                            *http.Client
}
type Client struct {
	cfg  Config
	http *http.Client
}
type Order struct {
	ID       string `json:"id"`
	Receipt  string `json:"receipt"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Status   string `json:"status"`
}
type Payment struct {
	ID             string `json:"id"`
	OrderID        string `json:"order_id"`
	Amount         int64  `json:"amount"`
	Currency       string `json:"currency"`
	Status         string `json:"status"`
	Captured       bool   `json:"captured"`
	AmountRefunded int64  `json:"amount_refunded"`
}
type Refund struct {
	ID        string `json:"id"`
	PaymentID string `json:"payment_id"`
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
	Status    string `json:"status"`
}

func New(cfg Config) (*Client, error) {
	if cfg.Environment != "test" && cfg.Environment != "live" {
		return nil, errors.New("razorpay environment must be test or live")
	}
	if cfg.KeyID == "" || cfg.KeySecret == "" || !strings.HasPrefix(cfg.KeyID, "rzp_"+cfg.Environment+"_") {
		return nil, errors.New("razorpay key does not match environment")
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://api.razorpay.com/v1"
	}
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || u.User != nil || u.Host == "" || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && (u.Scheme != "http" || cfg.HTTPClient == nil)) {
		return nil, errors.New("invalid Razorpay API URL")
	}
	h := cfg.HTTPClient
	if h == nil {
		h = &http.Client{Timeout: 15 * time.Second}
	}
	// Never forward merchant credentials to a redirected endpoint, including with
	// an explicitly injected client. Preserve ownership of the caller's client.
	client := *h
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	h = &client
	return &Client{cfg, h}, nil
}
func (c *Client) KeyID() string       { return c.cfg.KeyID }
func (c *Client) Environment() string { return c.cfg.Environment }
func (c *Client) request(ctx context.Context, method, path string, body any, idempotency string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	var input io.Reader
	if body != nil {
		b, e := json.Marshal(body)
		if e != nil {
			return e
		}
		input = bytes.NewReader(b)
	}
	req, e := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.cfg.BaseURL, "/")+path, input)
	if e != nil {
		return e
	}
	req.SetBasicAuth(c.cfg.KeyID, c.cfg.KeySecret)
	req.Header.Set("Content-Type", "application/json")
	if idempotency != "" {
		req.Header.Set("X-Refund-Idempotency", idempotency)
	}
	resp, e := c.http.Do(req)
	if e != nil {
		return errors.New("razorpay request outcome unknown")
	}
	defer resp.Body.Close()
	b, e := io.ReadAll(io.LimitReader(resp.Body, (1<<20)+1))
	if e != nil || len(b) > 1<<20 {
		return errors.New("invalid Razorpay response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("razorpay status %d", resp.StatusCode)
	}
	if e = json.Unmarshal(b, out); e != nil {
		return errors.New("invalid Razorpay response")
	}
	return nil
}
func (c *Client) CreateOrder(ctx context.Context, receipt string, amount int64) (Order, error) {
	var o Order
	e := c.request(ctx, "POST", "/orders", map[string]any{"amount": amount, "currency": "INR", "receipt": receipt}, "", &o)
	return o, e
}
func (c *Client) GetOrder(ctx context.Context, id string) (Order, error) {
	var o Order
	e := c.request(ctx, "GET", "/orders/"+url.PathEscape(id), nil, "", &o)
	if e == nil && (id == "" || o.ID != id) {
		e = errors.New("razorpay order identity mismatch")
	}
	return o, e
}
func (c *Client) ListOrdersByReceipt(ctx context.Context, receipt string) ([]Order, error) {
	var v struct {
		Items []Order `json:"items"`
	}
	e := c.request(ctx, "GET", "/orders?receipt="+url.QueryEscape(receipt)+"&count=100", nil, "", &v)
	return v.Items, e
}
func (c *Client) GetPayment(ctx context.Context, id string) (Payment, error) {
	var p Payment
	e := c.request(ctx, "GET", "/payments/"+url.PathEscape(id), nil, "", &p)
	if e == nil && (id == "" || p.ID != id) {
		e = errors.New("razorpay payment identity mismatch")
	}
	return p, e
}
func (c *Client) ListOrderPayments(ctx context.Context, id string) ([]Payment, error) {
	var v struct {
		Items []Payment `json:"items"`
	}
	e := c.request(ctx, "GET", "/orders/"+url.PathEscape(id)+"/payments", nil, "", &v)
	if e == nil {
		for _, p := range v.Items {
			if id == "" || p.OrderID != id || p.ID == "" {
				return nil, errors.New("razorpay payment order mismatch")
			}
		}
	}
	return v.Items, e
}
func (c *Client) Refund(ctx context.Context, paymentID string, amount int64, key string) (Refund, error) {
	var r Refund
	if paymentID == "" || amount <= 0 || !validRefundKey(key) {
		return r, errors.New("invalid Razorpay refund")
	}
	e := c.request(ctx, "POST", "/payments/"+url.PathEscape(paymentID)+"/refund", map[string]any{"amount": amount}, key, &r)
	return r, e
}
func (c *Client) GetRefund(ctx context.Context, id string) (Refund, error) {
	var r Refund
	e := c.request(ctx, "GET", "/refunds/"+url.PathEscape(id), nil, "", &r)
	if e == nil && (id == "" || r.ID != id) {
		e = errors.New("razorpay refund identity mismatch")
	}
	return r, e
}
func validRefundKey(key string) bool {
	if len(key) < 10 || len(key) > 128 {
		return false
	}
	for _, r := range key {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}
func verify(secret string, body []byte, signature string) bool {
	sig, e := hex.DecodeString(signature)
	if e != nil || len(sig) != 32 || secret == "" {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(mac.Sum(nil), sig)
}
func (c *Client) VerifyCheckout(orderID, paymentID, signature string) bool {
	return verify(c.cfg.KeySecret, []byte(orderID+"|"+paymentID), signature)
}
func (c *Client) VerifyWebhook(body []byte, signature string) bool {
	return len(body) <= 1<<20 && verify(c.cfg.WebhookSecret, body, signature)
}
func VerifyCapture(o Order, p Payment, receipt string, amount int64) error {
	if o.ID == "" || o.Receipt != receipt || o.Amount != amount || o.Currency != "INR" || p.ID == "" || p.OrderID != o.ID || p.Amount != amount || p.Currency != "INR" || p.Status != "captured" || !p.Captured {
		return errors.New("payment capture does not match checkout")
	}
	return nil
}
