package accounting

import (
	"context"
	"errors"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestImmutableJournalAndRates(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	fund(t, e, "owner", "fund", 10000)
	r := testRate()
	r.PaisePerMillionNeurons++
	if err := e.PublishRate(ctx, r); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	for _, table := range []string{"commerce_journal", "commerce_entries", "commerce_rates", "commerce_receipts"} {
		if _, err := e.db.Exec("DELETE FROM " + table); err == nil {
			t.Fatalf("mutable %s", table)
		}
	}
	invariants(t, e)
}

func TestGatesAndBoundedCharge(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	fund(t, e, "owner", "fund", 10000)
	e.cfg.RequireRecoveryGate = true
	i := invocation("call")
	if err := reserve(e, i); !errors.Is(err, ErrRecoveryPaused) {
		t.Fatal(err)
	}
	if err := e.SetRecoveryGate(ctx, true, true); err != nil {
		t.Fatal(err)
	}
	if err := e.Suspend(ctx, "owner", true, "dispute"); err != nil {
		t.Fatal(err)
	}
	if err := reserve(e, i); !errors.Is(err, ErrSuspended) {
		t.Fatal(err)
	}
	if err := e.Suspend(ctx, "owner", false, "resolved"); err != nil {
		t.Fatal(err)
	}
	i.EstimatedNeurons = 4
	if err := reserve(e, i); err != nil {
		t.Fatal(err)
	}
	if err := settle(e, i.ID, "success", measured()); err != nil {
		t.Fatal(err)
	}
	b, _ := e.Balance(ctx, "owner")
	if b.BalanceUnits != 10000*UnitsPerPaise-500 {
		t.Fatal(b)
	}
	invariants(t, e)
}
