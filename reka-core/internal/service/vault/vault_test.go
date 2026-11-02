package vault_test

import (
	"context"

	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/service/vault"
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"

	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func TestVaultService(t *testing.T) {

	db := testdb.Open(t)

	clock := model.NewFakeClock(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	vaultRepo := knowledge.NewVaultRepo(db)
	svc := vault.NewService(vaultRepo, clock)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "initial-owner"})
	if err := storeAuth.NewAuthRepo(db).CreateUser(ctx, &storeAuth.User{ID: "initial-owner", GoogleID: "initial-owner", Email: "initial@local"}); err != nil {
		t.Fatal(err)
	}

	vaultID := "v1"
	if err := svc.UpsertVault(ctx, vaultID, "Main Vault"); err != nil {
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
	authRepo := storeAuth.NewAuthRepo(db)
	userID := "user_alex"
	if err := authRepo.CreateUser(ctx, &storeAuth.User{
		ID:        userID,
		GoogleID:  "sub_alex",
		Email:     "alex@reka.local",
		CreatedAt: clock.Now().UnixMilli(),
		UpdatedAt: clock.Now().UnixMilli(),
	}); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	ctx = identity.WithPrincipal(context.Background(), identity.Principal{UserID: userID})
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
