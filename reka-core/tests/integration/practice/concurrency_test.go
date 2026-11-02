package practice_test

import (
	"testing"

	"github.com/aleemkin/reka-core/internal/service/practice"
	"github.com/aleemkin/reka-core/internal/service/vault"
	"github.com/aleemkin/reka-core/internal/store/testdb"
	"github.com/aleemkin/reka-core/internal/testkit"
)

func TestContinuousQuestioningRespectsCooldown(t *testing.T) {
	database := testdb.Open(t)
	fixture := testkit.NewLearning(t, database).BuildQuestion()
	ctx, vaultID, repositories := fixture.Context, fixture.Vault.ID, fixture.Store
	for range 2 {
		testkit.NewLearning(t, database).InVault(vaultID).BuildQuestion()
	}
	vl := vault.NewLockManager()
	svc := practice.NewService(repositories.Practice(), repositories.Questions(), repositories.Attempts(), repositories.Vaults(), repositories.ReviewLogs(), vl)

	// 1. Client asks questions continuously without responding
	q1, err := svc.GetNextItem(ctx, vaultID)
	if err != nil || q1.Done {
		t.Fatalf("fetching q1 failed: %v", err)
	}
	if q1.Limits.TotalAvailable != 3 {
		t.Fatalf("expected 3 total available on q1, got %+v", q1.Limits)
	}

	q2, err := svc.GetNextItem(ctx, vaultID)
	if err != nil || q2.Done {
		t.Fatalf("fetching q2 failed: %v", err)
	}
	if q2.Limits.TotalAvailable != 2 || q2.Limits.CooldownCount != 1 {
		t.Fatalf("expected 2 total available and 1 in cooldown on q2, got %+v", q2.Limits)
	}

	q3, err := svc.GetNextItem(ctx, vaultID)
	if err != nil || q3.Done {
		t.Fatalf("fetching q3 failed: %v", err)
	}
	if q3.Limits.TotalAvailable != 1 || q3.Limits.CooldownCount != 2 {
		t.Fatalf("expected 1 total available and 2 in cooldown on q3, got %+v", q3.Limits)
	}

	// Verify all 3 questions are distinct concepts and distinct attempt IDs
	if q1.ConceptID == q2.ConceptID || q2.ConceptID == q3.ConceptID || q1.ConceptID == q3.ConceptID {
		t.Fatalf("expected 3 distinct concepts, got %s, %s, %s", q1.ConceptID, q2.ConceptID, q3.ConceptID)
	}
	if q1.AttemptID == q2.AttemptID || q2.AttemptID == q3.AttemptID {
		t.Fatalf("expected distinct attempt IDs, got %s, %s", q1.AttemptID, q2.AttemptID)
	}

	// 4th call should return Done because all 3 concepts are served and under cooldown
	q4, err := svc.GetNextItem(ctx, vaultID)
	if err != nil || !q4.Done {
		t.Fatalf("expected queue exhausted (done=true), got done=%v", q4.Done)
	}
	if q4.Limits.TotalAvailable != 0 || q4.Limits.CooldownCount != 3 {
		t.Fatalf("expected 0 total available and 3 in cooldown on q4, got %+v", q4.Limits)
	}

}
