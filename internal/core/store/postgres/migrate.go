package postgres

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"sort"
	"strconv"
	"strings"

	"github.com/aleemkin/reka/internal/platform/schema"
	"github.com/aleemkin/reka/internal/platform/telemetry"
)

//go:embed migrations/*.sql
var migrations embed.FS

const migrationLock int64 = 0x52454b414442

func (d *DB) Migrate() error {
	ctx := context.Background()
	conn, err := d.pool.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	return d.MigrateConn(ctx, conn)
}

// MigrateConn retains the caller's session lock and works with a one-connection
// pool. Never acquire another pooled connection while a bootstrap lock is held.
func (d *DB) MigrateConn(ctx context.Context, conn *sql.Conn) (resultErr error) {
	ctx, finish := telemetry.Start(ctx, "db.transaction.write")
	defer func() { finish(resultErr) }()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := migrateTx(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func migrateTx(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock($1)", migrationLock); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS reka_schema_migrations(version BIGINT PRIMARY KEY, applied_at BIGINT NOT NULL)"); err != nil {
		return err
	}
	var current int
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM reka_schema_migrations").Scan(&current); err != nil {
		return err
	}
	adoptedChatGPT, err := adoptOriginChatGPT(ctx, tx, current)
	if err != nil {
		return err
	}
	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	latest := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		version, err := strconv.Atoi(strings.SplitN(entry.Name(), "_", 2)[0])
		if err != nil {
			return err
		}
		if version > latest {
			latest = version
		}
		if version <= current {
			continue
		}
		script, err := migrations.ReadFile("migrations/" + entry.Name())
		if err != nil {
			return err
		}
		if version != 4 || !adoptedChatGPT {
			if _, err = tx.ExecContext(ctx, string(script)); err != nil {
				return fmt.Errorf("PostgreSQL migration %s: %w", entry.Name(), err)
			}
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO reka_schema_migrations(version,applied_at) VALUES($1,(EXTRACT(EPOCH FROM clock_timestamp())*1000)::BIGINT)", version); err != nil {
			return err
		}
	}
	if current > latest {
		return fmt.Errorf("database schema version %d is newer than supported version %d", current, latest)
	}
	return nil
}

// origin/main shipped the identical ChatGPT migration as version 3, while the
// refactor used 3 for pending practice and 4 for ChatGPT. Merge the two schemas
// under the migration lock, preserving origin's records and existing ledger.
func adoptOriginChatGPT(ctx context.Context, tx *sql.Tx, current int) (bool, error) {
	if current != 3 {
		return false, nil
	}
	var installed, pendingPractice bool
	err := tx.QueryRowContext(ctx, `SELECT to_regclass('ai_connections') IS NOT NULL AND to_regclass('ai_model_checks') IS NOT NULL,
EXISTS(SELECT 1 FROM information_schema.columns WHERE table_schema=current_schema() AND table_name='attempts' AND column_name='resolved_at')`).Scan(&installed, &pendingPractice)
	if err != nil || !installed {
		return false, err
	}
	if !pendingPractice {
		script, err := migrations.ReadFile("migrations/0003_practice_pending.sql")
		if err != nil {
			return false, err
		}
		if _, err := tx.ExecContext(ctx, string(script)); err != nil {
			return false, fmt.Errorf("origin pending-practice migration: %w", err)
		}
	}
	return true, nil
}

// CheckSchema only reads migration metadata; runtime startup never applies DDL.
func CheckSchema(ctx context.Context, q schema.Querier) error {
	entries, err := fs.ReadDir(migrations, "migrations")
	if err != nil {
		return err
	}
	latest := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		version, err := strconv.Atoi(strings.SplitN(entry.Name(), "_", 2)[0])
		if err != nil {
			return err
		}
		if version > latest {
			latest = version
		}
	}
	return schema.Require(ctx, q, "reka_schema_migrations", latest)
}
