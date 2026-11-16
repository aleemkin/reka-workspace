package workersai

import (
	"context"
	"testing"
	"time"

	api "github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/core/billing/accounting"
	pool "github.com/aleemkin/reka/internal/platform/workersai"
)

// An attempt interrupted mid-call is settled as failed after the timeout, so
// its checkpoint no longer blocks the job, the customer's funds are released,
// and the account's reservation is freed.
func TestInterruptedCallsExpireAsFailed(t *testing.T) {
	ctx := context.Background()
	ledger, engine := newLedger(t, accounting.ModeEnforced, pool.Account{Name: "a"})
	if err := engine.Adjust(ctx, "owner", "fund", 100_000_000, "test funds"); err != nil {
		t.Fatal(err)
	}
	call := Reservation{ID: callID(1), Task: "extract", Model: "m", EstimatedNeurons: 400, Identity: api.Invocation{TenantID: "owner", LogicalCallID: "job/extract/upstream/0", Fingerprint: "d", TariffVersion: "v1"}}
	if _, err := ledger.Reserve(ctx, call); err != nil {
		t.Fatal(err)
	}
	if n, err := ledger.ExpireUnknown(ctx); err != nil || n != 0 {
		t.Fatalf("fresh call expired: %d %v", n, err)
	}
	reserved := ledger.now
	ledger.now = func() time.Time { return reserved().Add(UnknownCallTimeout + time.Second) }
	if n, err := ledger.ExpireUnknown(ctx); err != nil || n != 1 {
		t.Fatalf("expired = %d %v", n, err)
	}
	checkpoint, err := engine.LookupCall(ctx, "owner", call.Identity.LogicalCallID, "d")
	if err != nil || checkpoint == nil || checkpoint.State != "failed" {
		t.Fatalf("checkpoint = %+v %v", checkpoint, err)
	}
	balance, err := engine.Balance(ctx, "owner")
	if err != nil || balance.ReservedUnits != 0 || balance.BalanceUnits != 100_000_000 {
		t.Fatalf("balance = %+v %v", balance, err)
	}
	var reservedNeurons int64
	if err := ledger.db.QueryRow("SELECT reserved_neurons FROM workers_ai_usage WHERE account='a'").Scan(&reservedNeurons); err != nil || reservedNeurons != 0 {
		t.Fatalf("reserved neurons = %d %v", reservedNeurons, err)
	}
	if n, err := ledger.ExpireUnknown(ctx); err != nil || n != 0 {
		t.Fatalf("second sweep = %d %v", n, err)
	}
}
