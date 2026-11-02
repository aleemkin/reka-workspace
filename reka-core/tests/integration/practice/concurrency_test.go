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

	// Fetch continuously without answering: every served concept enters cooldown.
	concepts, attempts := map[string]bool{}, map[string]bool{}
	for step, want := range []struct {
		available, cooldown int
		done                bool
	}{
		{3, 0, false}, {2, 1, false}, {1, 2, false}, {0, 3, true},
	} {
		item, err := svc.GetNextItem(ctx, vaultID)
		if err != nil {
			t.Fatalf("request %d: %v", step+1, err)
		}
		if item.Done != want.done || item.Limits.TotalAvailable != want.available || item.Limits.CooldownCount != want.cooldown {
			t.Fatalf("request %d: done=%t limits=%+v want=%+v", step+1, item.Done, item.Limits, want)
		}
		if !item.Done {
			if item.ConceptID == "" || item.AttemptID == "" || concepts[item.ConceptID] || attempts[item.AttemptID] {
				t.Fatalf("request %d repeated or empty identity: concept=%s attempt=%s", step+1, item.ConceptID, item.AttemptID)
			}
			concepts[item.ConceptID], attempts[item.AttemptID] = true, true
		}
	}
}
