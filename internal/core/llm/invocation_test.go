package llm_test

import (
	"context"
	"testing"

	"github.com/aleemkin/reka/internal/contracts/invocation"
	"github.com/aleemkin/reka/internal/core/llm"
)

func TestTaskIdentityPreservesJobAccounting(t *testing.T) {
	ctx := invocation.WithIdentity(context.Background(), invocation.Identity{
		TenantID: "tenant", OperationID: "operation", JobID: "job",
		TariffVersion: "tariff", ClaimToken: "claim", HoldID: "hold", Pool: "interactive",
	})
	ctx = llm.WithTaskVersion(ctx, "learning-v3")
	want := invocation.Identity{
		Purpose: "generate_questions", TenantID: "tenant",
		OperationID: "operation", JobID: "job", TariffVersion: "tariff",
		ClaimToken: "claim", HoldID: "hold", Pool: "interactive",
	}
	if got := llm.TaskIdentity(ctx, want.Purpose); got != want {
		t.Fatalf("task identity = %+v, want %+v", got, want)
	}
	// Unattributed contexts must not inherit another task's accounting identity.
	want = invocation.Identity{Purpose: "extract_note"}
	if got := llm.TaskIdentity(context.Background(), want.Purpose); got != want {
		t.Fatalf("unattributed task identity = %+v, want %+v", got, want)
	}
}
