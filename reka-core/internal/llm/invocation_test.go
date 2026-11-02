package llm_test

import (
	"context"
	"testing"

	"github.com/aleemkin/reka-contracts/invocation"
	"github.com/aleemkin/reka-core/internal/llm"
)

func TestTaskIdentityPreservesJobAccounting(t *testing.T) {
	ctx := llm.WithInvocation(context.Background(), "tenant", "operation", "job")
	ctx = llm.WithCommercialInvocation(ctx, "tariff", "claim", "hold", "interactive")
	ctx = llm.WithTaskVersion(ctx, "learning-v3")
	want := invocation.Identity{
		Model: "snapshot-model", Purpose: "generate_questions", TenantID: "tenant",
		OperationID: "operation", JobID: "job", TariffVersion: "tariff",
		ClaimToken: "claim", HoldID: "hold", Pool: "interactive",
	}
	if got := llm.TaskIdentity(ctx, want.Model, want.Purpose); got != want {
		t.Fatalf("task identity = %+v, want %+v", got, want)
	}
	// Unattributed contexts must not inherit another task's accounting identity.
	want = invocation.Identity{Model: "model", Purpose: "extract_note"}
	if got := llm.TaskIdentity(context.Background(), want.Model, want.Purpose); got != want {
		t.Fatalf("unattributed task identity = %+v, want %+v", got, want)
	}
}
