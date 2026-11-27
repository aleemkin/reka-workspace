package vault_test

import (
	"context"
	"errors"
	"testing"

	"github.com/aleemkin/reka/internal/auth/identity"
	"github.com/aleemkin/reka/internal/knowledge/vault"
	vaultdb "github.com/aleemkin/reka/internal/knowledge/vault/postgres"
	"github.com/aleemkin/reka/internal/model"
	store "github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/testkit"
	testdb "github.com/aleemkin/reka/internal/testkit/storetest"
)

func TestOwnerlessAndForeignVaultsStayHidden(t *testing.T) {
	database := testdb.Open(t)
	repo := vaultdb.NewVaultRepo(database)
	for _, id := range []string{"owner", "other"} {
		fixture := testkit.NewLearning(t, database)
		fixture.User.ID = id
		fixture.BuildUser()
	}
	svc := vault.NewService(store.New(repo.DB()), model.RealClock{})
	owner := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "owner"})
	other := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "other"})
	testkit.RequireNoError(t, svc.UpsertVaultWithUser(owner, "owned", "owner", "Original"))
	testkit.RequireNoError(t, repo.UpsertVault(context.Background(), "unowned", "Unowned", 1))
	for _, id := range []string{"owned", "unowned", "missing"} {
		if _, err := svc.GetVault(other, id); !errors.Is(err, identity.ErrNotFound) {
			t.Fatalf("foreign/ownerless/missing %s: %v", id, err)
		}
	}
	if _, err := svc.GetVault(context.Background(), "owned"); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("missing principal: %v", err)
	}
	if err := svc.UpsertVaultWithUser(other, "unowned", "other", "Claimed"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("implicit claim of an unowned vault accepted: %v", err)
	}
	testkit.RequireNoError(t, database.Close())
	if _, err := svc.GetVault(owner, "owned"); err == nil || errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("database failure disguised as a hidden resource: %v", err)
	}
}
