// Package billing constructs Core's local billing operations.
package billing

import (
	"context"
	"errors"
	api "github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/core/billing/accounting"
	"github.com/aleemkin/reka/internal/core/billing/payment/razorpay"
	payments "github.com/aleemkin/reka/internal/core/billing/payments"
	"os"
	"strings"
)

type Local struct {
	*accounting.Engine
	Payments *payments.Service
}

var _ api.Backend = (*Local)(nil)

func (s *Local) Config() api.Config {
	c := s.Engine.PublicConfig()
	c.PaymentsEnabled = s.Payments != nil && s.Payments.PaymentsEnabled()
	if c.PaymentsEnabled {
		c.GatewayKeyID = s.Payments.Gateway.KeyID()
	}
	return c
}
func (s *Local) Checkout(ctx context.Context, user, key string, amount int64) (api.Checkout, error) {
	return s.Payments.Checkout(ctx, user, key, amount)
}
func (s *Local) VerifyCheckout(ctx context.Context, user, key, id, payment, signature string) (api.Checkout, error) {
	return s.Payments.VerifyIdempotent(ctx, user, key, id, payment, signature)
}
func (s *Local) ReceiveWebhook(ctx context.Context, id string, body []byte, signature string) error {
	return s.Payments.Webhook(ctx, id, body, signature)
}
func PaymentGateway(cfg accounting.Config) (*razorpay.Client, error) {
	key, secret, webhook := os.Getenv("RAZORPAY_KEY_ID"), os.Getenv("RAZORPAY_KEY_SECRET"), os.Getenv("RAZORPAY_WEBHOOK_SECRET")
	if key == "" && secret == "" && webhook == "" {
		if cfg.Mode == api.ModeEnforced {
			return nil, errors.New("enforced billing requires Razorpay configuration")
		}
		return nil, nil
	}
	if key == "" || secret == "" || webhook == "" || cfg.Mode == api.ModeOff || strings.TrimSpace(cfg.MerchantName) == "" {
		return nil, errors.New("payments require complete credentials, merchant name and enabled billing")
	}
	return razorpay.New(razorpay.Config{KeyID: key, KeySecret: secret, WebhookSecret: webhook, Environment: cfg.Environment})
}
