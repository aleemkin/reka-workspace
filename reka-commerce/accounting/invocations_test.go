package accounting

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestChargeOnceCheckpointEncryptionAndFailure(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	fund(t, e, "owner", "fund", 10000)
	i := invocation("first")
	if err := reserve(e, i); err != nil {
		t.Fatal(err)
	}
	b, _ := e.Balance(ctx, "owner")
	if b.ReservedUnits != 9500 {
		t.Fatal(b)
	}
	for range 2 {
		if err := settle(e, i.ID, "success", measured()); err != nil {
			t.Fatal(err)
		}
	}
	b, _ = e.Balance(ctx, "owner")
	if b.BalanceUnits != 10000*UnitsPerPaise-8125 || b.ReservedUnits != 0 {
		t.Fatal(b)
	}
	c, err := e.LookupCall(ctx, "owner", i.LogicalCallID, "digest")
	if err != nil || !bytes.Equal(c.Response, measured().Response) {
		t.Fatal(c, err)
	}
	var sealed []byte
	if err = e.db.QueryRow("SELECT response FROM commerce_calls").Scan(&sealed); err != nil || bytes.Contains(sealed, []byte("private")) {
		t.Fatal("plaintext checkpoint", err)
	}
	if _, err = e.LookupCall(ctx, "owner", i.LogicalCallID, "other"); !errors.Is(err, ErrConflict) {
		t.Fatal(err)
	}
	if foreign, _ := e.LookupCall(ctx, "foreign", i.LogicalCallID, "digest"); foreign != nil {
		t.Fatal("foreign checkpoint")
	}
	i = invocation("failed")
	if err = reserve(e, i); err != nil {
		t.Fatal(err)
	}
	if err = settle(e, i.ID, "failed", UsageReport{}); err != nil {
		t.Fatal(err)
	}
	invariants(t, e)
}

func TestUnknownExpiryMissingUsageAndLateEvidence(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	fund(t, e, "owner", "fund", 10000)
	i := invocation("unknown")
	if err := reserve(e, i); err != nil {
		t.Fatal(err)
	}
	if err := settle(e, i.ID, "success", UsageReport{Response: []byte("content")}); err != nil {
		t.Fatal(err)
	}
	b, _ := e.Balance(ctx, "owner")
	if b.ReservedUnits != 9500 {
		t.Fatal(b)
	}
	if err := e.Maintain(ctx, time.Now().Add(25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := settle(e, i.ID, "success", measured()); err != nil {
		t.Fatal(err)
	}
	b, _ = e.Balance(ctx, "owner")
	if b.ReservedUnits != 0 || b.BalanceUnits != 10000*UnitsPerPaise {
		t.Fatal(b)
	}
	usage, _ := e.ListUsage(ctx, "owner", Page{})
	if usage[0].Disposition != "platform_expense" || !usage[0].UsageKnown {
		t.Fatal(usage)
	}
	invariants(t, e)
}

func TestInvocationSettlementUsesAdmissionModeSnapshot(t *testing.T) {
	ctx := context.Background()
	e := testEngine(t)
	fund(t, e, "owner", "fund", 10000)
	if err := reserve(e, invocation("enforced")); err != nil {
		t.Fatal(err)
	}
	e.cfg.Mode = ModeShadow
	if err := settle(e, "enforced", "success", measured()); err != nil {
		t.Fatal(err)
	}
	if err := reserve(e, invocation("shadow")); err != nil {
		t.Fatal(err)
	}
	e.cfg.Mode = ModeEnforced
	if err := settle(e, "shadow", "success", measured()); err != nil {
		t.Fatal(err)
	}
	b, _ := e.Balance(ctx, "owner")
	if b.BalanceUnits != 10000*UnitsPerPaise-8125 || b.ReservedUnits != 0 {
		t.Fatal(b)
	}
	invariants(t, e)
}
