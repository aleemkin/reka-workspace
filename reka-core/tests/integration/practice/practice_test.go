package practice_test

import (
	"testing"

	"github.com/aleemkin/reka-core/internal/service/practice"
	"github.com/aleemkin/reka-core/internal/service/vault"
	"github.com/aleemkin/reka-core/internal/store/testdb"
	"github.com/aleemkin/reka-core/internal/testkit"
)

func TestPracticeService(t *testing.T) {

	fixture := testkit.NewLearning(t, testdb.Open(t)).BuildVault()
	ctx, vaultID, repositories := fixture.Context, fixture.Vault.ID, fixture.Store
	practiceSvc := practice.NewService(repositories.Practice(), repositories.Questions(), repositories.Attempts(), repositories.Vaults(), repositories.ReviewLogs(), vault.NewLockManager())

	// Summary on empty vault
	summary, err := practiceSvc.GetSummary(ctx, vaultID)
	if err != nil {
		t.Fatalf("GetSummary: %v", err)
	}
	if summary.TotalAvailable != 0 {
		t.Errorf("TotalAvailable = %d, want 0", summary.TotalAvailable)
	}

	// Start session
	resp, err := practiceSvc.StartSession(ctx, practice.StartPracticeRequest{
		VaultID: vaultID,
	})
	if err != nil {
		t.Fatalf("StartSession: %v", err)
	}
	if resp.SessionID == "" {
		t.Error("expected non-empty SessionID")
	}

	// Get next item on empty queue
	nextResp, err := practiceSvc.GetNextItem(ctx, vaultID)
	if err != nil {
		t.Fatalf("GetNextItem: %v", err)
	}
	if !nextResp.Done {
		t.Error("expected Done = true on empty queue")
	}
}
