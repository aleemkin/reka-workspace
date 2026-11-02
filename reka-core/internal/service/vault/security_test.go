package vault_test

import (
	"context"
	"errors"

	"testing"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/service/vault"
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"

	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func TestVaultPrincipalOwnershipAndUpsertIsolation(t *testing.T) {
	database := testdb.Open(t)
	repo := knowledge.NewVaultRepo(database)
	authRepo := storeAuth.NewAuthRepo(database)
	for _, id := range []string{"owner", "other"} {
		if err := authRepo.CreateUser(context.Background(), &storeAuth.User{ID: id, GoogleID: id, Email: id + "@local"}); err != nil {
			t.Fatal(err)
		}
	}
	svc := vault.NewService(repo, model.RealClock{})
	owner := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "owner"})
	other := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "other"})
	if err := svc.UpsertVault(owner, "owned", "Original"); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpsertVault(context.Background(), "legacy", "Legacy", 1); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"owned", "legacy", "missing"} {
		if _, err := svc.GetVault(other, id); !errors.Is(err, identity.ErrNotFound) {
			t.Fatalf("foreign/ownerless/missing %s: %v", id, err)
		}
	}
	if _, err := svc.GetVault(context.Background(), "owned"); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("missing principal: %v", err)
	}
	if err := svc.UpsertVaultWithUser(other, "owned", "other", "Overwritten"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("foreign upsert accepted: %v", err)
	}
	if err := svc.UpsertVaultWithUser(other, "legacy", "other", "Claimed"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("implicit legacy claim accepted: %v", err)
	}
	v, err := repo.GetVault(context.Background(), "owned")
	if err != nil || v.Name != "Original" || v.UserID != "owner" {
		t.Fatalf("foreign upsert changed vault: %+v %v", v, err)
	}
	if err := repo.AssignLegacyVaults(context.Background(), "other", []string{"legacy", "owned"}); err == nil {
		t.Fatal("operator assignment changed existing owner")
	}
	legacy, err := repo.GetVault(context.Background(), "legacy")
	if err != nil || legacy.UserID != "" {
		t.Fatal("failed operator assignment did not roll back")
	}
	if err := repo.AssignLegacyVaults(context.Background(), "other", []string{"legacy"}); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetVault(other, "legacy"); err != nil {
		t.Fatalf("explicit operator assignment failed: %v", err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetVault(owner, "owned"); err == nil || errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("database failure disguised as a hidden resource: %v", err)
	}
}
