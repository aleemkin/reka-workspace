package quota

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	_ "time/tzdata"

	_ "github.com/jackc/pgx/v5/stdlib"
)

func (ledger *Ledger) migrate(ctx context.Context) error {
	tx, err := ledger.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	{
		if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(724135821)"); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS llm_sidecar_schema_migrations(version INTEGER PRIMARY KEY)"); err != nil {
		return err
	}
	var version int
	if err = tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM llm_sidecar_schema_migrations").Scan(&version); err != nil {
		return err
	}
	if version > 2 {
		return errors.New("unsupported future LLM ledger schema")
	}
	const schema = `CREATE TABLE IF NOT EXISTS llm_project_quota (project TEXT NOT NULL, model TEXT NOT NULL, next_at BIGINT NOT NULL DEFAULT 0, minute_at BIGINT NOT NULL DEFAULT 0, minute_tokens BIGINT NOT NULL DEFAULT 0, day_at BIGINT NOT NULL DEFAULT 0, day_requests BIGINT NOT NULL DEFAULT 0, day_tokens BIGINT NOT NULL DEFAULT 0, PRIMARY KEY(project,model));
CREATE TABLE IF NOT EXISTS llm_upstream_invocations (id TEXT PRIMARY KEY, tenant_id TEXT NOT NULL, operation_id TEXT NOT NULL, job_id TEXT NOT NULL, purpose TEXT NOT NULL, project TEXT NOT NULL, model TEXT NOT NULL, actual_model TEXT NOT NULL DEFAULT '', attempt INTEGER NOT NULL, reserved_at BIGINT NOT NULL, settled_at BIGINT, outcome TEXT NOT NULL CHECK(outcome IN ('unknown','success','failed')), input_tokens BIGINT NOT NULL DEFAULT 0, output_tokens BIGINT NOT NULL DEFAULT 0, cached_tokens BIGINT NOT NULL DEFAULT 0, thinking_tokens BIGINT NOT NULL DEFAULT 0, total_tokens BIGINT NOT NULL DEFAULT 0, reserved_tokens BIGINT NOT NULL, reserved_input_tokens BIGINT NOT NULL);
CREATE INDEX IF NOT EXISTS llm_invocations_tenant ON llm_upstream_invocations(tenant_id,reserved_at);`
	for _, statement := range strings.Split(schema, ";") {
		if strings.TrimSpace(statement) != "" {
			if _, err = tx.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO llm_sidecar_schema_migrations(version) VALUES(1) ON CONFLICT(version) DO NOTHING"); err != nil {
		return err
	}
	if version < 2 {
		for _, statement := range []string{
			"ALTER TABLE llm_upstream_invocations ADD COLUMN usage_known INTEGER NOT NULL DEFAULT 0",
			"ALTER TABLE llm_upstream_invocations ADD COLUMN logical_call_id TEXT NOT NULL DEFAULT ''",
			"ALTER TABLE llm_upstream_invocations ADD COLUMN tariff_version TEXT NOT NULL DEFAULT ''",
			"ALTER TABLE llm_upstream_invocations ADD COLUMN hold_id TEXT NOT NULL DEFAULT ''",
			"ALTER TABLE llm_upstream_invocations ADD COLUMN input_fingerprint TEXT NOT NULL DEFAULT ''",
			"ALTER TABLE llm_upstream_invocations ADD COLUMN billing_disposition TEXT NOT NULL DEFAULT 'historical_nonbillable'",
			"CREATE TABLE llm_project_limits(project TEXT NOT NULL,model TEXT NOT NULL,rpm BIGINT NOT NULL,tpm BIGINT NOT NULL,rpd BIGINT NOT NULL,tpd BIGINT NOT NULL,updated_at BIGINT NOT NULL,PRIMARY KEY(project,model))",
			"CREATE TABLE llm_quota_waiters(project TEXT NOT NULL,model TEXT NOT NULL,tenant_id TEXT NOT NULL,pool TEXT NOT NULL,last_seen BIGINT NOT NULL,PRIMARY KEY(project,model,tenant_id,pool))",
			"CREATE TABLE llm_quota_fairness(project TEXT NOT NULL,model TEXT NOT NULL,last_tenant TEXT NOT NULL DEFAULT '',interactive_streak INTEGER NOT NULL DEFAULT 0,PRIMARY KEY(project,model))",
		} {
			if _, err = tx.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO llm_sidecar_schema_migrations(version) VALUES(2)"); err != nil {
			return err
		}
	}
	return tx.Commit()
}

const SchemaVersion = 2

// Migrate applies provider admission tables independently of runtime construction.
func Migrate(ctx context.Context, db *sql.DB) error {
	return (&Ledger{db: db}).migrate(ctx)
}
