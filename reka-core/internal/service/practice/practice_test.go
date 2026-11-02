package practice_test

import (
	"context"

	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/service/practice"
	"github.com/aleemkin/reka-core/internal/service/vault"
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"
	"github.com/aleemkin/reka-core/internal/store/curriculum"

	"github.com/aleemkin/reka-core/internal/store/knowledge"
	storepractice "github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func TestPracticeService(t *testing.T) {

	db := testdb.Open(t)

	clock := model.NewFakeClock(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	vaultRepo := knowledge.NewVaultRepo(db)
	practiceRepo := storepractice.NewPracticeRepo(db)
	questionRepo := curriculum.NewQuestionRepo(db)
	attemptRepo := storepractice.NewAttemptRepo(db)
	reviewRepo := storepractice.NewReviewLogRepo(db)
	vaultLock := vault.NewLockManager()

	vaultSvc := vault.NewService(vaultRepo, clock)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "practice-owner"})
	if err := storeAuth.NewAuthRepo(db).CreateUser(ctx, &storeAuth.User{ID: "practice-owner", GoogleID: "practice-owner", Email: "practice@local"}); err != nil {
		t.Fatal(err)
	}

	vaultID := "v1"
	if err := vaultSvc.UpsertVault(ctx, vaultID, "Practice Vault"); err != nil {
		t.Fatal(err)
	}

	practiceSvc := practice.NewService(practiceRepo, questionRepo, attemptRepo, vaultRepo, reviewRepo, vaultLock)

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
