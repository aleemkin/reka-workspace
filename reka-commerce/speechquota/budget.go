// Package speechquota bounds platform-paid Workers AI audio across replicas.
// It records metadata only; speech remains included, with no customer charge.
package speechquota

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"strings"
	"time"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-platform/schema"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

const Model = "@cf/openai/whisper-large-v3-turbo"

type Budget struct {
	db      *sql.DB
	account string
}

func New(ctx context.Context, db *sql.DB, account string, dailyMinutes int64) (*Budget, error) {
	account = strings.ToLower(account)
	if !regexp.MustCompile(`^[a-fA-F0-9]{32}$`).MatchString(account) || dailyMinutes < 1 || dailyMinutes > 1000000 {
		return nil, errors.New("valid Workers AI account and bounded daily audio minutes required")
	}
	if err := schema.Require(ctx, db, "asr_schema_migrations", SchemaVersion); err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO asr_project_quota(account,daily_limit_ms) VALUES($1,$2) ON CONFLICT(account) DO UPDATE SET daily_limit_ms=excluded.daily_limit_ms`, account, dailyMinutes*60000); err != nil {
		return nil, err
	}
	return &Budget{db: db, account: account}, nil
}

const SchemaVersion = 1

// Migrate applies speech admission tables before the deployment is activated.
func Migrate(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(732456982)"); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS asr_schema_migrations(version INTEGER PRIMARY KEY)"); err != nil {
		return err
	}
	var version int
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM asr_schema_migrations").Scan(&version); err != nil {
		return err
	}
	if version > 1 {
		return errors.New("unsupported future speech quota schema")
	}
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS asr_project_quota(account TEXT PRIMARY KEY,day_at BIGINT NOT NULL DEFAULT 0,reserved_audio_ms BIGINT NOT NULL DEFAULT 0 CHECK(reserved_audio_ms>=0),daily_limit_ms BIGINT NOT NULL CHECK(daily_limit_ms>0))`,
		`CREATE TABLE IF NOT EXISTS asr_invocations(id TEXT PRIMARY KEY,account TEXT NOT NULL,tenant_id TEXT NOT NULL CHECK(length(tenant_id)>0),operation_id TEXT NOT NULL,model TEXT NOT NULL,audio_ms BIGINT NOT NULL CHECK(audio_ms>0 AND audio_ms<=300000),reserved_at BIGINT NOT NULL,outcome TEXT NOT NULL CHECK(outcome IN('unknown','success','failed')),settled_at BIGINT)`,
		`CREATE INDEX IF NOT EXISTS asr_invocations_tenant ON asr_invocations(tenant_id,reserved_at)`,
		`INSERT INTO asr_schema_migrations(version) VALUES(1) ON CONFLICT(version) DO NOTHING`,
	} {
		if _, err = tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}

	return tx.Commit()
}

func (b *Budget) Reserve(ctx context.Context, id, tenant, operation string, audioMS int64) error {
	if len(id) != 32 || !regexp.MustCompile(`^[a-f0-9]{32}$`).MatchString(id) || tenant == "" || len(tenant) > 128 || len(operation) > 256 || audioMS < 1 || audioMS > 300000 {
		return status.Error(codes.InvalidArgument, "invalid speech admission")
	}
	tx, err := b.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var day, total, limit int64
	if err = tx.QueryRowContext(ctx, "SELECT day_at,reserved_audio_ms,daily_limit_ms FROM asr_project_quota WHERE account=$1 FOR UPDATE", b.account).Scan(&day, &total, &limit); err != nil {
		return err
	}
	var exists bool
	if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM asr_invocations WHERE id=$1)", id).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return commerce.ErrUnknownCall
	}
	var now int64
	if err = tx.QueryRowContext(ctx, "SELECT FLOOR(EXTRACT(EPOCH FROM clock_timestamp())*1000)::BIGINT").Scan(&now); err != nil {
		return err
	}
	today := time.UnixMilli(now).UTC().Truncate(24 * time.Hour).UnixMilli()
	if day != today {
		day = today
		total = 0
	}
	if total > limit-audioMS {
		return &commerce.RetryError{At: time.UnixMilli(today).Add(24 * time.Hour)}
	}
	if _, err = tx.ExecContext(ctx, "UPDATE asr_project_quota SET day_at=$1,reserved_audio_ms=$2 WHERE account=$3", day, total+audioMS, b.account); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO asr_invocations(id,account,tenant_id,operation_id,model,audio_ms,reserved_at,outcome) VALUES($1,$2,$3,$4,$5,$6,$7,'unknown')", id, b.account, tenant, operation, Model, audioMS, now); err != nil {
		return err
	}
	return tx.Commit()
}
func (b *Budget) Settle(ctx context.Context, id, outcome string) error {
	if outcome != "success" && outcome != "failed" {
		return status.Error(codes.InvalidArgument, "invalid speech outcome")
	}
	r, err := b.db.ExecContext(ctx, "UPDATE asr_invocations SET outcome=$1,settled_at=FLOOR(EXTRACT(EPOCH FROM clock_timestamp())*1000)::BIGINT WHERE id=$2 AND account=$3 AND outcome='unknown'", outcome, id, b.account)
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err != nil || n == 1 {
		return err
	}
	var previous string
	if err = b.db.QueryRowContext(ctx, "SELECT outcome FROM asr_invocations WHERE id=$1 AND account=$2", id, b.account).Scan(&previous); errors.Is(err, sql.ErrNoRows) {
		return commerce.ErrNotFound
	} else if err != nil {
		return err
	}
	if previous != outcome {
		return commerce.ErrConflict
	}
	return nil
}
func (b *Budget) Account() string { return b.account }
