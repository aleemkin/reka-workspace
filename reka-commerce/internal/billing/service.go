// Package billing coordinates tenant billing and verified gateway outcomes.
package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	commerce "github.com/aleemkin/reka-commerce"

	"github.com/aleemkin/reka-commerce/internal/payment/razorpay"
	"github.com/aleemkin/reka-platform/telemetry"
	"log/slog"
	"strings"
	"time"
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

// Reconcile resolves uncertain creation by immutable receipt and verifies captures through the authenticated API.
func (s *Service) Reconcile(ctx context.Context) error {
	if err := s.requirePayments(); err != nil {
		return err
	}
	// Each durable inbox rotates due batches. A bad order or event must not stop
	// unrelated captures and refunds from being reconciled.
	var failures []error
	events, err := s.Engine.PendingWebhooks(ctx, 100)
	if err != nil {
		failures = append(failures, err)
	}
	for _, event := range events {
		if err = s.processWebhook(ctx, event); err == nil {
			err = s.Engine.CompleteWebhook(ctx, event.ID)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("reconcile webhook %s: %w", event.ID, err))
		}
	}
	refunds, err := s.Engine.PendingRefunds(ctx, 100)
	if err != nil {
		failures = append(failures, err)
	}
	for _, r := range refunds {
		if err = s.reconcileRefund(ctx, r); err != nil {
			failures = append(failures, fmt.Errorf("reconcile refund %s: %w", r.ID, err))
		}
	}
	checkouts, err := s.Engine.PendingCheckouts(ctx, 100)
	if err != nil {
		failures = append(failures, err)
	}
	for _, c := range checkouts {
		if err = s.reconcileCheckout(ctx, c); err != nil {
			failures = append(failures, fmt.Errorf("reconcile checkout %s: %w", c.ID, err))
		}
	}
	return errors.Join(failures...)
}

func (s *Service) reconcileCheckout(ctx context.Context, c commerce.Checkout) error {
	if c.OrderID == "" {
		orders, err := s.Gateway.ListOrdersByReceipt(ctx, c.ID)
		if err != nil {
			return err
		}
		var match *razorpay.Order
		for i := range orders {
			if orders[i].ID != "" && orders[i].Receipt == c.ID && orders[i].Amount == c.AmountPaise && orders[i].Currency == "INR" {
				if match != nil {
					return fmt.Errorf("ambiguous gateway receipt")
				}
				match = &orders[i]
			}
		}
		if match == nil {
			if time.Since(time.UnixMilli(c.CreatedAt)) > 10*time.Minute {
				return fmt.Errorf("checkout creation remains unresolved")
			}
			return nil
		}
		c, err = s.Engine.AttachOrder(ctx, c.TenantID, c.ID, match.ID)
		if err != nil {
			return err
		}
	}
	payments, err := s.Gateway.ListOrderPayments(ctx, c.OrderID)
	if err != nil {
		return err
	}
	for _, p := range payments {
		if p.Status == "captured" && p.Captured {
			if _, err = s.verifyCapture(ctx, c, p.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Service) reconcileRefund(ctx context.Context, r commerce.Refund) error {
	var upstream razorpay.Refund
	var err error
	if r.GatewayRefundID != "" {
		upstream, err = s.Gateway.GetRefund(ctx, r.GatewayRefundID)
	} else {
		upstream, err = s.Gateway.Refund(ctx, r.PaymentID, r.AmountPaise, r.ID)
	}
	if err != nil {
		return err
	}
	if upstream.ID == "" || upstream.PaymentID != r.PaymentID || upstream.Amount != r.AmountPaise || upstream.Currency != "INR" {
		return fmt.Errorf("refund outcome requires reconciliation")
	}
	_, err = s.Engine.CompleteRefund(ctx, r.ID, upstream.ID, upstream.Status)
	return err
}
func (s *Service) Webhook(ctx context.Context, id string, body []byte, signature string) error {
	if err := s.requirePayments(); err != nil {
		return err
	}
	if !s.Gateway.VerifyWebhook(body, signature) {
		return fmt.Errorf("invalid webhook signature")
	}
	var event struct {
		Event string `json:"event"`
	}
	if e := json.Unmarshal(body, &event); e != nil || event.Event == "" || len(event.Event) > 128 || id == "" || len(id) > 200 {
		return fmt.Errorf("invalid webhook event")
	}
	_, e := s.Engine.IngestWebhook(ctx, id, event.Event, body)
	return e
}
func (s *Service) processWebhook(ctx context.Context, event commerce.Webhook) error {
	var envelope struct {
		Payload struct {
			Payment struct {
				Entity razorpay.Payment `json:"entity"`
			} `json:"payment"`
			Refund struct {
				Entity razorpay.Refund `json:"entity"`
			} `json:"refund"`
			Dispute struct {
				Entity struct {
					ID        string `json:"id"`
					PaymentID string `json:"payment_id"`
					Amount    int64  `json:"amount"`
					Status    string `json:"status"`
				} `json:"entity"`
			} `json:"dispute"`
		} `json:"payload"`
	}
	if e := json.Unmarshal(event.Body, &envelope); e != nil {
		return e
	}
	switch event.Kind {
	case "payment.captured", "order.paid":
		p := envelope.Payload.Payment.Entity
		if p.OrderID == "" {
			return nil
		}
		c, e := s.Engine.CheckoutByOrder(ctx, p.OrderID)
		if errors.Is(e, commerce.ErrNotFound) {
			return nil
		}
		if e != nil {
			return e
		}
		_, e = s.verifyCapture(ctx, c, p.ID)
		return e
	case "refund.processed", "refund.failed":
		r := envelope.Payload.Refund.Entity
		err := s.Engine.ApplyGatewayRefund(ctx, r.ID, r.PaymentID, r.Amount, r.Status)
		if errors.Is(err, commerce.ErrNotFound) {
			return nil
		}
		return err
	case "payment.dispute.created", "payment.dispute.lost", "payment.dispute.won", "payment.dispute.closed":
		d := envelope.Payload.Dispute.Entity
		return s.Engine.ApplyDispute(ctx, d.ID, d.PaymentID, d.Amount, d.Status)
	}
	return nil
}
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		check, cancel := context.WithTimeout(ctx, 25*time.Second)
		if err := s.Engine.Maintain(check, time.Now()); err != nil && ctx.Err() == nil {
			telemetry.Event(check, "accounting.failure")
			slog.ErrorContext(check, "billing maintenance failed", "error", err)
		}
		if s.PaymentsEnabled() {
			if err := s.Reconcile(check); err != nil && ctx.Err() == nil {
				telemetry.Event(check, "billing.reconciliation_failure")
				slog.ErrorContext(check, "billing reconciliation failed", "error", err)
			}
		}
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) ReconciliationHealthy(ctx context.Context) error {
	if err := s.Reconcile(ctx); err != nil {
		return err
	}
	orders, refunds, events, err := s.Engine.ReconciliationOutstanding(ctx)
	if err != nil {
		return err
	}
	if orders != 0 {
		return fmt.Errorf("checkout creation unresolved")
	}
	if refunds != 0 {
		return fmt.Errorf("refund outcome unresolved")
	}
	if events != 0 {
		return fmt.Errorf("webhook inbox not reconciled")
	}
	return s.Engine.CheckInvariants(ctx)
}
