package vault_test

import (
	"context"
	"errors"
	"testing"

	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/store"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/core/testkit"
	"github.com/aleemkin/reka/internal/core/vault"
)

func TestVaultPrincipalOwnershipAndUpsertIsolation(t *testing.T) {
	database := testdb.Open(t)
	repo := knowledge.NewVaultRepo(database)
	for _, id := range []string{"owner", "other"} {
		fixture := testkit.NewLearning(t, database)
		fixture.User.ID = id
		fixture.BuildUser()
	}
	svc := vault.NewService(store.New(repo.DB()), model.RealClock{})
	owner := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "owner"})
	other := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "other"})
	if err := svc.UpsertVaultWithUser(owner, "owned", "owner", "Original"); err != nil {
		t.Fatal(err)
	}
	if err := repo.UpsertVault(context.Background(), "unowned", "Unowned", 1); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"owned", "unowned", "missing"} {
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
	if err := svc.UpsertVaultWithUser(other, "unowned", "other", "Claimed"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("implicit claim of an unowned vault accepted: %v", err)
	}
	v, err := repo.GetVault(context.Background(), "owned")
	if err != nil || v.Name != "Original" || v.UserID != "owner" {
		t.Fatalf("foreign upsert changed vault: %+v %v", v, err)
	}
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.GetVault(owner, "owned"); err == nil || errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("database failure disguised as a hidden resource: %v", err)
	}
}
