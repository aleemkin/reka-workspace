package accounting

import (
	"context"
	"errors"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestShadowAndImmutableJournal(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	e.cfg.Mode = ModeShadow
	i := invocation("shadow")
	if err := reserve(e, i); err != nil {
		t.Fatal(err)
	}
	if err := settle(e, i.ID, "success", measured()); err != nil {
		t.Fatal(err)
	}
	b, _ := e.Balance(ctx, "owner")
	if b.BalanceUnits != 0 || b.ReservedUnits != 0 {
		t.Fatal(b)
	}
	usage, _ := e.ListUsage(ctx, "owner", Page{})
	if usage[0].ChargeUnits != 8125 || usage[0].Disposition != "shadow" {
		t.Fatal(usage)
	}
	fund(t, e, "owner", "fund", 10000)
	r := testRate()
	r.OutputPaisePerMillion++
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
	i.InputTokens = 1
	i.MaxOutputTokens = 1
	if err := reserve(e, i); err != nil {
		t.Fatal(err)
	}
	if err := settle(e, i.ID, "success", measured()); err != nil {
		t.Fatal(err)
	}
	b, _ := e.Balance(ctx, "owner")
	if b.BalanceUnits != 10000*UnitsPerPaise-600 {
		t.Fatal(b)
	}
	invariants(t, e)
}
