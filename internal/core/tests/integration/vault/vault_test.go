package vault_test

import (
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/store"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/core/testkit"
	"github.com/aleemkin/reka/internal/core/testkit/fakes"
	"github.com/aleemkin/reka/internal/core/vault"
)

func TestVaultService(t *testing.T) {

	db := testdb.Open(t)

	clock := fakes.NewFakeClock(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	vaultRepo := knowledge.NewVaultRepo(db)
	svc := vault.NewService(store.New(vaultRepo.DB()), clock)
	owner := testkit.NewLearning(t, db).BuildUser()
	ctx := owner.Context

	vaultID := "v1"
	if err := svc.UpsertVaultWithUser(ctx, vaultID, owner.User.ID, "Main Vault"); err != nil {
		t.Fatalf("UpsertVault: %v", err)
	}

	v, err := svc.GetVault(ctx, vaultID)
	if err != nil {
		t.Fatalf("GetVault: %v", err)
	}
	if v.Name != "Main Vault" {
		t.Errorf("vault name = %q, want 'Main Vault'", v.Name)
	}

	settings, err := svc.GetSettings(ctx, vaultID)
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if settings.DesiredRetention != 0.90 {
		t.Errorf("DesiredRetention = %v, want 0.90", settings.DesiredRetention)
	}

	retention := 0.85
	updated, err := svc.UpdateSettings(ctx, vaultID, vault.SettingsPatch{
		DesiredRetention: &retention,
	})
	if err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}
	if updated.DesiredRetention != 0.85 {
		t.Errorf("updated DesiredRetention = %v, want 0.85", updated.DesiredRetention)
	}

	// Test user-scoped operations
	alex := testkit.NewLearning(t, db).BuildUser()
	userID := alex.User.ID
	ctx = alex.Context

	vaultID2 := "v2_alex"
	if err := svc.UpsertVaultWithUser(ctx, vaultID2, userID, "Alex's Vault"); err != nil {
		t.Fatalf("UpsertVaultWithUser: %v", err)
	}

	alexVaults, err := svc.ListVaults(ctx, userID)
	if err != nil || len(alexVaults) != 1 {
		t.Fatalf("ListVaults: len=%d, err=%v", len(alexVaults), err)
	}
	if alexVaults[0].ID != vaultID2 {
		t.Errorf("expected %s, got %s", vaultID2, alexVaults[0].ID)
	}

	// Authorize vault access
	if err := svc.AuthorizeVaultAccess(ctx, vaultID2, userID); err != nil {
		t.Fatalf("expected access allowed for owner: %v", err)
	}
	if err := svc.AuthorizeVaultAccess(ctx, vaultID2, "another_user"); err == nil {
		t.Fatalf("expected access denied for non-owner, got nil")
	}
}
