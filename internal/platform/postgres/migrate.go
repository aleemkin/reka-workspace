package postgres

import (
	"context"
	"database/sql"
	"database/sql/driver"
	_ "embed"
	"fmt"
	"time"

	"github.com/aleemkin/reka/internal/platform/postgres/schema"
	"github.com/aleemkin/reka/internal/platform/telemetry"
	"github.com/riverqueue/river/riverdriver/riverdatabasesql"
	"github.com/riverqueue/river/rivermigrate"
)

//go:embed migrations/0001_schema.sql
var schemaSQL string

//go:embed migrations/0002_speech_voice.sql
var speechVoiceSQL string

//go:embed migrations/0003_recordings.sql
var recordingsSQL string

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

func (d *DB) MigrateConn(ctx context.Context, conn *sql.Conn) (resultErr error) {
	ctx, finish := telemetry.Start(ctx, "db.transaction.write")
	defer func() { finish(resultErr) }()
	if _, err := conn.ExecContext(ctx, "SELECT pg_advisory_lock($1)", migrationLock); err != nil {
		return err
	}
	defer func() {
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, err := conn.ExecContext(cleanup, "SELECT pg_advisory_unlock($1)", migrationLock); err != nil {
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := migrateTx(ctx, tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	migrationPool, err := sql.Open("pgx", d.migrationDSN)
	if err != nil {
		return err
	}
	defer migrationPool.Close()
	migrationPool.SetMaxOpenConns(1)
	migrator, err := rivermigrate.New(riverdatabasesql.New(migrationPool), nil)
	if err != nil {
		return err
	}
	_, err = migrator.Migrate(ctx, rivermigrate.DirectionUp, nil)
	return err
}

const SchemaVersion = 3

func recordMigration(ctx context.Context, tx *sql.Tx, version int) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO reka_schema_migrations(version,applied_at) VALUES($1,(EXTRACT(EPOCH FROM clock_timestamp())*1000)::BIGINT)`, version)
	return err
}

const schemaGeneration = "reka-couchdb-v1"

func migrateTx(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS reka_schema_migrations(version BIGINT PRIMARY KEY, applied_at BIGINT NOT NULL, generation TEXT NOT NULL DEFAULT 'reka-couchdb-v1')`); err != nil {
		return err
	}
	var current int
	var generation string
	err := tx.QueryRowContext(ctx, `SELECT version,generation FROM reka_schema_migrations ORDER BY version DESC LIMIT 1`).Scan(&current, &generation)
	if err == sql.ErrNoRows {
		if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
			return fmt.Errorf("initialize application schema: %w", err)
		}
		if err := recordMigration(ctx, tx, 1); err != nil {
			return err
		}
		current = 1
	} else if err != nil || generation != schemaGeneration || current < 1 || current > SchemaVersion {
		return fmt.Errorf("incompatible development schema; use a fresh PostgreSQL database")
	}
	if current == 1 {
		if _, err := tx.ExecContext(ctx, speechVoiceSQL); err != nil {
			return fmt.Errorf("add speech voice preference: %w", err)
		}
		if err := recordMigration(ctx, tx, 2); err != nil {
			return err
		}
		current = 2
	}
	if current == 2 {
		if _, err := tx.ExecContext(ctx, recordingsSQL); err != nil {
			return fmt.Errorf("add recording workflow: %w", err)
		}
		return recordMigration(ctx, tx, 3)
	}
	return nil
}

func CheckSchema(ctx context.Context, q schema.Querier) error {
	var generation string
	if err := q.QueryRowContext(ctx, `SELECT generation FROM reka_schema_migrations ORDER BY version DESC LIMIT 1`).Scan(&generation); err != nil || generation != schemaGeneration {
		return fmt.Errorf("incompatible development schema; use a fresh PostgreSQL database")
	}
	return schema.Require(ctx, q, "reka_schema_migrations", SchemaVersion)
}
