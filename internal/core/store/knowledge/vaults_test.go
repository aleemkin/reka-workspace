package knowledge_test

import (
	"context"
	"errors"
	"testing"

	"github.com/aleemkin/reka/internal/core/store/knowledge"
	"github.com/aleemkin/reka/internal/core/store/postgres"
	"github.com/aleemkin/reka/internal/core/testkit"
	"github.com/aleemkin/reka/internal/platform/testdb"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestVaultLockSerializesIndependentInstances(t *testing.T) {
	for _, commit := range []bool{false, true} {
		t.Run(map[bool]string{false: "rollback", true: "commit"}[commit], func(t *testing.T) {
			_, dsn := testdb.Open(t)
			first, err := postgres.Open(dsn, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer first.Close()
			if err = first.Migrate(); err != nil {
				t.Fatal(err)
			}
			second, err := postgres.Open(dsn, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer second.Close()
			fixture := testkit.NewLearning(t, first)
			fixture.BuildVault()
			ctx := context.Background()
			tx1, err := first.Writer().BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx1.Rollback()
			r1 := knowledge.NewVaultRepo(first).WithTx(tx1)
			if err = r1.LockVault(ctx, fixture.Vault.ID); err != nil {
				t.Fatal(err)
			}
			if _, err = tx1.ExecContext(ctx, "UPDATE vault_settings SET language='fr' WHERE vault_id=$1", fixture.Vault.ID); err != nil {
				t.Fatal(err)
			}
			blocked, err := second.Writer().BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = blocked.ExecContext(ctx, "SET LOCAL lock_timeout='50ms'"); err != nil {
				t.Fatal(err)
			}
			err = knowledge.NewVaultRepo(second).WithTx(blocked).LockVault(ctx, fixture.Vault.ID)
			var pg *pgconn.PgError
			if !errors.As(err, &pg) || pg.Code != "55P03" {
				t.Fatalf("write was not serialized: %v", err)
			}
			blocked.Rollback()
			if commit {
				err = tx1.Commit()
			} else {
				err = tx1.Rollback()
			}
			if err != nil {
				t.Fatal(err)
			}
			tx2, err := second.Writer().BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx2.Rollback()
			r2 := knowledge.NewVaultRepo(second).WithTx(tx2)
			if err = r2.LockVault(ctx, fixture.Vault.ID); err != nil {
				t.Fatal(err)
			}
			settings, err := r2.GetSettings(ctx, fixture.Vault.ID)
			if err != nil {
				t.Fatal(err)
			}
			want := "en"
			if commit {
				want = "fr"
			}
			if settings.Language != want {
				t.Fatalf("language=%s, want %s", settings.Language, want)
			}
		})
	}
}
