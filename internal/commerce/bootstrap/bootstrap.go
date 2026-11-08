// Package bootstrap coordinates explicit PostgreSQL initialization and runtime readiness.
package bootstrap

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"time"

	"github.com/aleemkin/reka/internal/commerce/migrations"
	"github.com/aleemkin/reka/internal/platform/schema"
)

const LockID int64 = 0x52454b41494d

// CoreSchemaVersion is the Core schema version this release activates. Core
// asserts in its tests that it matches its own migration version.
const CoreSchemaVersion = 1

var ErrNotReady = errors.New("database is not activated; migrate Core and Commerce, then run commerce db activate")

func WithLock(ctx context.Context, pool *sql.DB, fn func(*sql.Conn) error) error {
	return withLock(ctx, pool, false, fn)
}
func WithReady(ctx context.Context, pool *sql.DB, fn func(*sql.Conn) error) error {
	return withLock(ctx, pool, true, func(conn *sql.Conn) error {
		var exists bool
		if err := conn.QueryRowContext(ctx, "SELECT to_regclass('reka_deployment') IS NOT NULL").Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return ErrNotReady
		}
		var ready bool
		if err := conn.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM reka_deployment WHERE id=1 AND state='ready')").Scan(&ready); err != nil {
			return err
		}
		if !ready {
			return ErrNotReady
		}
		if fn != nil {
			return fn(conn)
		}
		return nil
	})
}
func RequireReady(ctx context.Context, pool *sql.DB) error { return WithReady(ctx, pool, nil) }
func withLock(ctx context.Context, pool *sql.DB, shared bool, fn func(*sql.Conn) error) error {
	conn, err := pool.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	lock, unlock := "SELECT pg_advisory_lock($1)", "SELECT pg_advisory_unlock($1)"
	if shared {
		lock, unlock = "SELECT pg_advisory_lock_shared($1)", "SELECT pg_advisory_unlock_shared($1)"
	}
	if _, err = conn.ExecContext(ctx, lock, LockID); err != nil {
		_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		var ok bool
		if err := conn.QueryRowContext(cleanup, unlock, LockID).Scan(&ok); err != nil || !ok {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	return fn(conn)
}

// Activate verifies the shared schema contract before exposing a fresh deployment.
// Call inside WithLock after both services' migration commands have succeeded.
func Activate(ctx context.Context, conn *sql.Conn) error {
	for table, version := range map[string]int{"reka_schema_migrations": CoreSchemaVersion, "commerce_schema_migrations": migrations.Version} {
		if err := schema.Require(ctx, conn, table, version); err != nil {
			return err
		}
	}
	_, err := conn.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS reka_deployment(id INTEGER PRIMARY KEY CHECK(id=1),state TEXT NOT NULL CHECK(state='ready'),activated_at BIGINT NOT NULL)`)
	if err != nil {
		return err
	}
	_, err = conn.ExecContext(ctx, "INSERT INTO reka_deployment(id,state,activated_at) VALUES(1,'ready',$1) ON CONFLICT(id) DO NOTHING", time.Now().UnixMilli())
	return err
}
