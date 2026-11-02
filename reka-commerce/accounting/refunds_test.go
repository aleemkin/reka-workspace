package accounting

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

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
