package payments

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	commerce "github.com/aleemkin/reka/internal/core/billing/accounting"
	"github.com/aleemkin/reka/internal/core/billing/payment/razorpay"
	"github.com/aleemkin/reka/internal/platform/telemetry"
)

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
