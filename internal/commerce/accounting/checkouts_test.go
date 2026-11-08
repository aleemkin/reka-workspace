package accounting

import (
	"context"
	"errors"
	"fmt"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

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
