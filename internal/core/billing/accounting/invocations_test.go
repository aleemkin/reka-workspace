package accounting

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func TestChargeOnceAndEncryptedCheckpointIsolation(t *testing.T) {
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

func TestInvocationSettlement(t *testing.T) {
	for _, scenario := range []struct {
		name, admitted, settled, outcome, disposition string
		funded                                        bool
		charge, reserved                              int64
	}{
		{"enforced", ModeEnforced, ModeEnforced, "success", "charged", true, 8125, 0},
		{"mode disabled after admission", ModeEnforced, ModeShadow, "success", "charged", true, 8125, 0},
		{"mode enabled after admission", ModeShadow, ModeEnforced, "success", "shadow", true, 0, 0},
		{"shadow without funding", ModeShadow, ModeShadow, "success", "shadow", false, 0, 0},
		{"provider failure", ModeEnforced, ModeEnforced, "failed", "failed", true, 0, 0},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			ctx := context.Background()
			engine := testEngine(t)
			var initial int64
			if scenario.funded {
				fund(t, engine, "owner", "fund", 10000)
				initial = 10000 * UnitsPerPaise
			}
			engine.cfg.Mode = scenario.admitted
			if err := reserve(engine, invocation("snapshot")); err != nil {
				t.Fatal(err)
			}
			engine.cfg.Mode = scenario.settled
			usage := measured()
			if scenario.outcome == "failed" {
				usage = UsageReport{}
			}
			for range 2 {
				if err := settle(engine, "snapshot", scenario.outcome, usage); err != nil {
					t.Fatal(err)
				}
			}
			balance, err := engine.Balance(ctx, "owner")
			if err != nil || balance.BalanceUnits != initial-scenario.charge || balance.ReservedUnits != scenario.reserved {
				t.Fatalf("balance=%+v charge=%d error=%v", balance, scenario.charge, err)
			}
			records, err := engine.ListUsage(ctx, "owner", Page{})
			if err != nil || len(records) != 1 || records[0].Disposition != scenario.disposition {
				t.Fatalf("usage=%+v error=%v", records, err)
			}
			if scenario.disposition == "shadow" && records[0].ChargeUnits != 8125 {
				t.Fatalf("shadow price=%d", records[0].ChargeUnits)
			}
			invariants(t, engine)
		})
	}
}
