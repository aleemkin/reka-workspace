// Package billing coordinates tenant billing and verified gateway outcomes.
package payments

import (
	"context"
	"fmt"
	"strings"

	commerce "github.com/aleemkin/reka/internal/core/billing/accounting"
	"github.com/aleemkin/reka/internal/core/billing/payment/razorpay"
)

type Service struct {
	ModelModes map[string]string
	Engine     *commerce.Engine
	Gateway    *razorpay.Client
}

var (
	ErrInvalidRequest      = commerce.ErrInvalidRequest
	ErrPaymentsUnavailable = commerce.ErrPaymentsUnavailable
)

func (s *Service) PaymentsEnabled() bool {
	return s != nil && s.Engine != nil && s.Gateway != nil && s.Engine.Mode() != commerce.ModeOff && strings.TrimSpace(s.Engine.Config().MerchantName) != ""
}

func (s *Service) requirePayments() error {
	if !s.PaymentsEnabled() {
		return ErrPaymentsUnavailable
	}
	return nil
}

func (s *Service) Checkout(ctx context.Context, user, key string, amount int64) (commerce.Checkout, error) {
	var e error
	if err := s.requirePayments(); err != nil {
		return commerce.Checkout{}, err
	}
	if amount < s.Engine.Config().MinTopupPaise || amount > s.Engine.Config().MaxTopupPaise || !validKey(key) {
		return commerce.Checkout{}, ErrInvalidRequest
	}
	c, e := s.Engine.CreateCheckout(ctx, user, key, amount)
	if e != nil || c.OrderID != "" || c.State != "created" {
		return c, e
	}
	// The persisted intent is the sole receipt. Unknown dispatch is reconciled; it is never blindly repeated.
	o, e := s.Gateway.CreateOrder(ctx, c.ID, c.AmountPaise)
	if e != nil {
		return c, e
	}
	if o.ID == "" || o.Receipt != c.ID || o.Currency != "INR" || o.Amount != c.AmountPaise {
		return c, fmt.Errorf("gateway order mismatch")
	}
	return s.Engine.AttachOrder(ctx, user, c.ID, o.ID)
}

func (s *Service) Verify(ctx context.Context, user, checkoutID, paymentID, signature string) (commerce.Checkout, error) {
	return s.VerifyIdempotent(ctx, user, "browser:"+checkoutID+":"+paymentID, checkoutID, paymentID, signature)
}

func (s *Service) VerifyIdempotent(ctx context.Context, user, key, checkoutID, paymentID, signature string) (commerce.Checkout, error) {
	var e error
	if e = s.requirePayments(); e != nil {
		return commerce.Checkout{}, e
	}
	c, e := s.Engine.GetCheckout(ctx, user, checkoutID)
	if e != nil {
		return c, e
	}
	if c.OrderID == "" || paymentID == "" || len(paymentID) > 128 || !s.Gateway.VerifyCheckout(c.OrderID, paymentID, signature) {
		return c, ErrInvalidRequest
	}
	if !validKey(key) {
		return c, ErrInvalidRequest
	}
	if e = s.Engine.BindVerification(ctx, user, key, checkoutID, paymentID); e != nil {
		return c, e
	}
	return s.verifyCapture(ctx, c, paymentID)
}

func (s *Service) verifyCapture(ctx context.Context, c commerce.Checkout, paymentID string) (commerce.Checkout, error) {
	if err := s.requirePayments(); err != nil {
		return c, err
	}
	o, e := s.Gateway.GetOrder(ctx, c.OrderID)
	if e != nil {
		return c, e
	}
	p, e := s.Gateway.GetPayment(ctx, paymentID)
	if e != nil {
		return c, e
	}
	if e = razorpay.VerifyCapture(o, p, c.ID, c.AmountPaise); e != nil {
		return c, e
	}
	if p.AmountRefunded != 0 && c.State != "captured" {
		return c, commerce.ErrConflict
	}
	capture, err := s.Engine.Capture(ctx, commerce.Capture{CheckoutID: c.ID, OrderID: o.ID, PaymentID: p.ID, Environment: s.Gateway.Environment(), AmountPaise: p.Amount, Currency: p.Currency})
	return capture, err
}

func validKey(key string) bool {
	if len(key) < 8 || len(key) > 128 {
		return false
	}
	for _, r := range key {
		if r < 33 || r > 126 {
			return false
		}
	}
	return true
}
