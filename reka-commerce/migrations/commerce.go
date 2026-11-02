package migrations

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Apply runs schema changes on the caller's pool in one transaction.
func Apply(ctx context.Context, database *sql.DB) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err = apply(ctx, tx); err != nil {
		return err
	}
	return tx.Commit()
}

func apply(ctx context.Context, tx *sql.Tx) error {
	{
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(724135823)"); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS commerce_schema_migrations(version INTEGER PRIMARY KEY)"); err != nil {
		return err
	}
	var version int
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM commerce_schema_migrations").Scan(&version); err != nil {
		return err
	}
	if version > 3 {
		return errors.New("unsupported future commerce schema")
	}
	if version == 3 {
		return nil
	}
	if version == 2 {
		return migrateCallSequences(ctx, tx)
	}
	if version == 1 {
		return migrateReconciliation(ctx, tx)
	}
	schema := `CREATE TABLE commerce_accounts(tenant_id TEXT PRIMARY KEY,balance_units BIGINT NOT NULL DEFAULT 0 CHECK(balance_units>=0),reserved_units BIGINT NOT NULL DEFAULT 0 CHECK(reserved_units>=0 AND reserved_units<=balance_units),suspended INTEGER NOT NULL DEFAULT 0 CHECK(suspended IN(0,1)));
CREATE TABLE commerce_control(id INTEGER PRIMARY KEY CHECK(id=1),recovery_ok INTEGER NOT NULL DEFAULT 0,reconciliation_ok INTEGER NOT NULL DEFAULT 0,updated_at BIGINT NOT NULL DEFAULT 0);
INSERT INTO commerce_control(id) VALUES(1);
CREATE TABLE commerce_rates(version TEXT PRIMARY KEY,model TEXT NOT NULL,input_rate BIGINT NOT NULL CHECK(input_rate>=0),cached_rate BIGINT NOT NULL CHECK(cached_rate>=0),output_rate BIGINT NOT NULL CHECK(output_rate>=0),created_at BIGINT NOT NULL);
CREATE INDEX commerce_rates_model ON commerce_rates(model,created_at,version);
CREATE TABLE commerce_journal(id TEXT PRIMARY KEY,event_key TEXT NOT NULL UNIQUE,tenant_id TEXT NOT NULL,kind TEXT NOT NULL,amount_units BIGINT NOT NULL CHECK(amount_units>0),reference TEXT NOT NULL,reason TEXT NOT NULL,created_at BIGINT NOT NULL);
CREATE TABLE commerce_entries(journal_id TEXT NOT NULL REFERENCES commerce_journal(id),account TEXT NOT NULL,amount_units BIGINT NOT NULL CHECK(amount_units<>0),PRIMARY KEY(journal_id,account));
CREATE TABLE commerce_funding_lots(id TEXT PRIMARY KEY,tenant_id TEXT NOT NULL,payment_id TEXT NOT NULL,remaining_units BIGINT NOT NULL CHECK(remaining_units>=0),reserved_units BIGINT NOT NULL DEFAULT 0 CHECK(reserved_units>=0 AND reserved_units<=remaining_units),created_at BIGINT NOT NULL);
CREATE INDEX commerce_lots_tenant ON commerce_funding_lots(tenant_id,created_at,id);
CREATE TABLE commerce_holds(id TEXT PRIMARY KEY,tenant_id TEXT NOT NULL,logical_id TEXT NOT NULL,kind TEXT NOT NULL,amount_units BIGINT NOT NULL CHECK(amount_units>=0),state TEXT NOT NULL,job_id TEXT NOT NULL DEFAULT '',created_at BIGINT NOT NULL,expires_at BIGINT NOT NULL,UNIQUE(tenant_id,logical_id));
CREATE TABLE commerce_hold_lots(hold_id TEXT NOT NULL REFERENCES commerce_holds(id),lot_id TEXT NOT NULL REFERENCES commerce_funding_lots(id),amount_units BIGINT NOT NULL CHECK(amount_units>0),PRIMARY KEY(hold_id,lot_id));
CREATE TABLE commerce_invocations(id TEXT PRIMARY KEY,tenant_id TEXT NOT NULL,logical_call_id TEXT NOT NULL,fingerprint TEXT NOT NULL,operation_id TEXT NOT NULL,job_id TEXT NOT NULL,model TEXT NOT NULL,actual_model TEXT NOT NULL DEFAULT '',tariff_version TEXT NOT NULL,hold_id TEXT NOT NULL DEFAULT '',outcome TEXT NOT NULL DEFAULT 'unknown',usage_known INTEGER NOT NULL DEFAULT 0,billing_disposition TEXT NOT NULL,billing_exempt INTEGER NOT NULL DEFAULT 0,billing_mode TEXT NOT NULL,input_tokens BIGINT NOT NULL DEFAULT 0,cached_tokens BIGINT NOT NULL DEFAULT 0,output_tokens BIGINT NOT NULL DEFAULT 0,thinking_tokens BIGINT NOT NULL DEFAULT 0,total_tokens BIGINT NOT NULL DEFAULT 0,charge_units BIGINT NOT NULL DEFAULT 0,created_at BIGINT NOT NULL,settled_at BIGINT);
CREATE INDEX commerce_invocations_tenant ON commerce_invocations(tenant_id,created_at,id);
CREATE TABLE commerce_calls(tenant_id TEXT NOT NULL,logical_id TEXT NOT NULL,fingerprint TEXT NOT NULL,invocation_id TEXT NOT NULL,state TEXT NOT NULL,response BYTEA,job_id TEXT NOT NULL,created_at BIGINT NOT NULL,terminal_at BIGINT,PRIMARY KEY(tenant_id,logical_id));
CREATE TABLE commerce_checkouts(id TEXT PRIMARY KEY,tenant_id TEXT NOT NULL,idempotency_key TEXT NOT NULL,amount_paise BIGINT NOT NULL,currency TEXT NOT NULL,environment TEXT NOT NULL,order_id TEXT UNIQUE,payment_id TEXT UNIQUE,state TEXT NOT NULL,created_at BIGINT NOT NULL,UNIQUE(tenant_id,idempotency_key));
CREATE INDEX commerce_checkouts_tenant ON commerce_checkouts(tenant_id,created_at,id);
CREATE TABLE commerce_receipts(id TEXT PRIMARY KEY,tenant_id TEXT NOT NULL,payment_id TEXT NOT NULL UNIQUE,amount_paise BIGINT NOT NULL,currency TEXT NOT NULL,merchant_name TEXT NOT NULL,merchant_status TEXT NOT NULL,created_at BIGINT NOT NULL);
CREATE TABLE commerce_refunds(id TEXT PRIMARY KEY,tenant_id TEXT NOT NULL,idempotency_key TEXT NOT NULL,payment_id TEXT NOT NULL,amount_paise BIGINT NOT NULL,hold_id TEXT NOT NULL,gateway_refund_id TEXT UNIQUE,state TEXT NOT NULL,created_at BIGINT NOT NULL,UNIQUE(tenant_id,idempotency_key));
CREATE TABLE commerce_disputes(id TEXT PRIMARY KEY,tenant_id TEXT NOT NULL,payment_id TEXT NOT NULL,amount_paise BIGINT NOT NULL,state TEXT NOT NULL,reversed_units BIGINT NOT NULL DEFAULT 0,created_at BIGINT NOT NULL);
CREATE TABLE commerce_webhooks(id TEXT PRIMARY KEY,kind TEXT NOT NULL,body BYTEA NOT NULL,state TEXT NOT NULL,created_at BIGINT NOT NULL,completed_at BIGINT);
CREATE TABLE commerce_audit(id TEXT PRIMARY KEY,tenant_id TEXT NOT NULL,action TEXT NOT NULL,reason TEXT NOT NULL,created_at BIGINT NOT NULL);`
	for _, q := range strings.Split(schema, ";") {
		if strings.TrimSpace(q) != "" {
			if _, err := tx.ExecContext(ctx, q); err != nil {
				return err
			}
		}
	}
	// The journal and tariff are append-only even for accidental application updates.
	{
		if _, err := tx.ExecContext(ctx, `CREATE FUNCTION commerce_immutable() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'immutable commerce record'; END $$`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `CREATE FUNCTION commerce_balanced() RETURNS trigger LANGUAGE plpgsql AS $$ DECLARE n BIGINT; total NUMERIC; BEGIN SELECT COUNT(*),COALESCE(SUM(amount_units),0) INTO n,total FROM commerce_entries WHERE journal_id=NEW.id; IF n<2 OR total<>0 THEN RAISE EXCEPTION 'unbalanced commerce journal'; END IF; RETURN NEW; END $$`); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "CREATE CONSTRAINT TRIGGER balanced_commerce_journal AFTER INSERT ON commerce_journal DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION commerce_balanced()"); err != nil {
			return err
		}
		for _, table := range []string{"commerce_journal", "commerce_entries", "commerce_rates", "commerce_receipts", "commerce_audit"} {
			if _, err := tx.ExecContext(ctx, "CREATE TRIGGER immutable_"+table+" BEFORE UPDATE OR DELETE ON "+table+" FOR EACH ROW EXECUTE FUNCTION commerce_immutable()"); err != nil {
				return err
			}
		}
	}

	if _, err := tx.ExecContext(ctx, "INSERT INTO commerce_schema_migrations(version) VALUES(1)"); err != nil {
		return err
	}
	return migrateReconciliation(ctx, tx)
}

func migrateReconciliation(ctx context.Context, tx *sql.Tx) error {
	for _, table := range []string{"commerce_checkouts", "commerce_refunds", "commerce_webhooks"} {
		if _, err := tx.ExecContext(ctx, "ALTER TABLE "+table+" ADD COLUMN next_attempt BIGINT NOT NULL DEFAULT 0"); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "CREATE INDEX "+table+"_reconcile ON "+table+"(next_attempt,created_at,id)"); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "CREATE TABLE commerce_verifications(tenant_id TEXT NOT NULL,idempotency_key TEXT NOT NULL,checkout_id TEXT NOT NULL,payment_id TEXT NOT NULL,created_at BIGINT NOT NULL,PRIMARY KEY(tenant_id,idempotency_key))"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO commerce_schema_migrations(version) VALUES(2)"); err != nil {
		return err
	}
	return migrateCallSequences(ctx, tx)
}

func migrateCallSequences(ctx context.Context, tx *sql.Tx) error {
	for _, q := range []string{
		"ALTER TABLE commerce_calls ADD COLUMN call_group TEXT NOT NULL DEFAULT ''",
		"ALTER TABLE commerce_calls ADD COLUMN call_attempt BIGINT NOT NULL DEFAULT 0 CHECK(call_attempt>=0)",
		"CREATE UNIQUE INDEX commerce_call_sequences ON commerce_calls(tenant_id,call_group,call_attempt) WHERE call_group<>''",
		"INSERT INTO commerce_schema_migrations(version) VALUES(3)",
	} {
		if _, err := tx.ExecContext(ctx, q); err != nil {
			return err
		}
	}
	return nil
}

const Version = 3
