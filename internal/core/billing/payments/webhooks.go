package payments

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	commerce "github.com/aleemkin/reka/internal/core/billing/accounting"
	"github.com/aleemkin/reka/internal/core/billing/payment/razorpay"
)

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
