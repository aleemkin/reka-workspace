// Package migrations owns the Commerce database schema.
package migrations

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

// Version is the schema version this build reads and writes.
const Version = 1

// Apply creates or verifies the Commerce schema in one transaction.
func Apply(ctx context.Context, database *sql.DB) error {
	tx, err := database.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(724135823)"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "CREATE TABLE IF NOT EXISTS commerce_schema_migrations(version INTEGER PRIMARY KEY)"); err != nil {
		return err
	}
	var version int
	if err := tx.QueryRowContext(ctx, "SELECT COALESCE(MAX(version),0) FROM commerce_schema_migrations").Scan(&version); err != nil {
		return err
	}
	switch {
	case version == Version:
		return nil
	case version != 0:
		return errors.New("unsupported commerce schema version")
	}
	for _, statement := range strings.Split(schema, ";\n") {
		if strings.TrimSpace(statement) == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, statement); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO commerce_schema_migrations(version) VALUES($1)", Version); err != nil {
		return err
	}
	return tx.Commit()
}

const schema = `CREATE TABLE commerce_accounts(
  tenant_id TEXT PRIMARY KEY,
  balance_units BIGINT NOT NULL DEFAULT 0 CHECK(balance_units>=0),
  reserved_units BIGINT NOT NULL DEFAULT 0 CHECK(reserved_units>=0 AND reserved_units<=balance_units),
  suspended INTEGER NOT NULL DEFAULT 0 CHECK(suspended IN(0,1)));
CREATE TABLE commerce_control(
  id INTEGER PRIMARY KEY CHECK(id=1),
  recovery_ok INTEGER NOT NULL DEFAULT 0,
  reconciliation_ok INTEGER NOT NULL DEFAULT 0,
  updated_at BIGINT NOT NULL DEFAULT 0);
INSERT INTO commerce_control(id) VALUES(1);
CREATE TABLE commerce_rates(
  version TEXT PRIMARY KEY,
  paise_per_million_neurons BIGINT NOT NULL CHECK(paise_per_million_neurons>0),
  created_at BIGINT NOT NULL);
CREATE INDEX commerce_rates_latest ON commerce_rates(created_at,version);
CREATE TABLE commerce_journal(
  id TEXT PRIMARY KEY,
  event_key TEXT NOT NULL UNIQUE,
  tenant_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  amount_units BIGINT NOT NULL CHECK(amount_units>0),
  reference TEXT NOT NULL,
  reason TEXT NOT NULL,
  created_at BIGINT NOT NULL);
CREATE TABLE commerce_entries(
  journal_id TEXT NOT NULL REFERENCES commerce_journal(id),
  account TEXT NOT NULL,
  amount_units BIGINT NOT NULL CHECK(amount_units<>0),
  PRIMARY KEY(journal_id,account));
CREATE TABLE commerce_funding_lots(
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  payment_id TEXT NOT NULL,
  remaining_units BIGINT NOT NULL CHECK(remaining_units>=0),
  reserved_units BIGINT NOT NULL DEFAULT 0 CHECK(reserved_units>=0 AND reserved_units<=remaining_units),
  created_at BIGINT NOT NULL);
CREATE INDEX commerce_lots_tenant ON commerce_funding_lots(tenant_id,created_at,id);
CREATE TABLE commerce_holds(
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  logical_id TEXT NOT NULL,
  kind TEXT NOT NULL,
  amount_units BIGINT NOT NULL CHECK(amount_units>=0),
  state TEXT NOT NULL,
  job_id TEXT NOT NULL DEFAULT '',
  created_at BIGINT NOT NULL,
  expires_at BIGINT NOT NULL,
  UNIQUE(tenant_id,logical_id));
CREATE TABLE commerce_hold_lots(
  hold_id TEXT NOT NULL REFERENCES commerce_holds(id),
  lot_id TEXT NOT NULL REFERENCES commerce_funding_lots(id),
  amount_units BIGINT NOT NULL CHECK(amount_units>0),
  PRIMARY KEY(hold_id,lot_id));
CREATE TABLE commerce_invocations(
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  logical_call_id TEXT NOT NULL,
  fingerprint TEXT NOT NULL,
  operation_id TEXT NOT NULL,
  job_id TEXT NOT NULL,
  model TEXT NOT NULL,
  tariff_version TEXT NOT NULL,
  hold_id TEXT NOT NULL DEFAULT '',
  outcome TEXT NOT NULL DEFAULT 'unknown',
  usage_known INTEGER NOT NULL DEFAULT 0,
  billing_disposition TEXT NOT NULL,
  billing_exempt INTEGER NOT NULL DEFAULT 0,
  billing_mode TEXT NOT NULL,
  estimated_neurons BIGINT NOT NULL DEFAULT 0,
  input_tokens BIGINT NOT NULL DEFAULT 0,
  output_tokens BIGINT NOT NULL DEFAULT 0,
  neurons BIGINT NOT NULL DEFAULT 0,
  charge_units BIGINT NOT NULL DEFAULT 0,
  created_at BIGINT NOT NULL,
  settled_at BIGINT);
CREATE INDEX commerce_invocations_tenant ON commerce_invocations(tenant_id,created_at,id);
CREATE TABLE commerce_calls(
  tenant_id TEXT NOT NULL,
  logical_id TEXT NOT NULL,
  fingerprint TEXT NOT NULL,
  invocation_id TEXT NOT NULL,
  state TEXT NOT NULL,
  response BYTEA,
  job_id TEXT NOT NULL,
  created_at BIGINT NOT NULL,
  terminal_at BIGINT,
  call_group TEXT NOT NULL DEFAULT '',
  call_attempt BIGINT NOT NULL DEFAULT 0 CHECK(call_attempt>=0),
  PRIMARY KEY(tenant_id,logical_id));
CREATE UNIQUE INDEX commerce_call_sequences ON commerce_calls(tenant_id,call_group,call_attempt) WHERE call_group<>'';
CREATE TABLE commerce_checkouts(
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  idempotency_key TEXT NOT NULL,
  amount_paise BIGINT NOT NULL,
  currency TEXT NOT NULL,
  environment TEXT NOT NULL,
  order_id TEXT UNIQUE,
  payment_id TEXT UNIQUE,
  state TEXT NOT NULL,
  created_at BIGINT NOT NULL,
  next_attempt BIGINT NOT NULL DEFAULT 0,
  UNIQUE(tenant_id,idempotency_key));
CREATE INDEX commerce_checkouts_tenant ON commerce_checkouts(tenant_id,created_at,id);
CREATE INDEX commerce_checkouts_reconcile ON commerce_checkouts(next_attempt,created_at,id);
CREATE TABLE commerce_verifications(
  tenant_id TEXT NOT NULL,
  idempotency_key TEXT NOT NULL,
  checkout_id TEXT NOT NULL,
  payment_id TEXT NOT NULL,
  created_at BIGINT NOT NULL,
  PRIMARY KEY(tenant_id,idempotency_key));
CREATE TABLE commerce_receipts(
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  payment_id TEXT NOT NULL UNIQUE,
  amount_paise BIGINT NOT NULL,
  currency TEXT NOT NULL,
  merchant_name TEXT NOT NULL,
  merchant_status TEXT NOT NULL,
  created_at BIGINT NOT NULL);
CREATE TABLE commerce_refunds(
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  idempotency_key TEXT NOT NULL,
  payment_id TEXT NOT NULL,
  amount_paise BIGINT NOT NULL,
  hold_id TEXT NOT NULL,
  gateway_refund_id TEXT UNIQUE,
  state TEXT NOT NULL,
  created_at BIGINT NOT NULL,
  next_attempt BIGINT NOT NULL DEFAULT 0,
  UNIQUE(tenant_id,idempotency_key));
CREATE INDEX commerce_refunds_reconcile ON commerce_refunds(next_attempt,created_at,id);
CREATE TABLE commerce_disputes(
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  payment_id TEXT NOT NULL,
  amount_paise BIGINT NOT NULL,
  state TEXT NOT NULL,
  reversed_units BIGINT NOT NULL DEFAULT 0,
  created_at BIGINT NOT NULL);
CREATE TABLE commerce_webhooks(
  id TEXT PRIMARY KEY,
  kind TEXT NOT NULL,
  body BYTEA NOT NULL,
  state TEXT NOT NULL,
  created_at BIGINT NOT NULL,
  completed_at BIGINT,
  next_attempt BIGINT NOT NULL DEFAULT 0);
CREATE INDEX commerce_webhooks_reconcile ON commerce_webhooks(next_attempt,created_at,id);
CREATE TABLE commerce_audit(
  id TEXT PRIMARY KEY,
  tenant_id TEXT NOT NULL,
  action TEXT NOT NULL,
  reason TEXT NOT NULL,
  created_at BIGINT NOT NULL);
CREATE TABLE workers_ai_accounts(
  name TEXT PRIMARY KEY,
  weight BIGINT NOT NULL CHECK(weight>0),
  daily_neuron_limit BIGINT NOT NULL DEFAULT 0 CHECK(daily_neuron_limit>=0),
  active INTEGER NOT NULL DEFAULT 1 CHECK(active IN(0,1)),
  cooldown_until BIGINT NOT NULL DEFAULT 0,
  cooldown_reason TEXT NOT NULL DEFAULT '');
CREATE TABLE workers_ai_usage(
  account TEXT NOT NULL REFERENCES workers_ai_accounts(name),
  day BIGINT NOT NULL,
  reserved_neurons BIGINT NOT NULL DEFAULT 0 CHECK(reserved_neurons>=0),
  used_neurons BIGINT NOT NULL DEFAULT 0 CHECK(used_neurons>=0),
  PRIMARY KEY(account,day));
CREATE TABLE workers_ai_calls(
  id TEXT PRIMARY KEY,
  account TEXT NOT NULL REFERENCES workers_ai_accounts(name),
  day BIGINT NOT NULL,
  task TEXT NOT NULL,
  model TEXT NOT NULL,
  tenant_id TEXT NOT NULL,
  operation_id TEXT NOT NULL,
  billable INTEGER NOT NULL CHECK(billable IN(0,1)),
  estimated_neurons BIGINT NOT NULL CHECK(estimated_neurons>0),
  neurons BIGINT NOT NULL DEFAULT 0,
  outcome TEXT NOT NULL DEFAULT 'unknown' CHECK(outcome IN('unknown','success','failed')),
  reserved_at BIGINT NOT NULL,
  settled_at BIGINT);
CREATE INDEX workers_ai_calls_tenant ON workers_ai_calls(tenant_id,reserved_at);
CREATE FUNCTION commerce_immutable() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'immutable commerce record'; END $$;
CREATE FUNCTION commerce_balanced() RETURNS trigger LANGUAGE plpgsql AS $$ DECLARE n BIGINT; total NUMERIC; BEGIN SELECT COUNT(*),COALESCE(SUM(amount_units),0) INTO n,total FROM commerce_entries WHERE journal_id=NEW.id; IF n<2 OR total<>0 THEN RAISE EXCEPTION 'unbalanced commerce journal'; END IF; RETURN NEW; END $$;
CREATE CONSTRAINT TRIGGER balanced_commerce_journal AFTER INSERT ON commerce_journal DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION commerce_balanced();
CREATE TRIGGER immutable_commerce_journal BEFORE UPDATE OR DELETE ON commerce_journal FOR EACH ROW EXECUTE FUNCTION commerce_immutable();
CREATE TRIGGER immutable_commerce_entries BEFORE UPDATE OR DELETE ON commerce_entries FOR EACH ROW EXECUTE FUNCTION commerce_immutable();
CREATE TRIGGER immutable_commerce_rates BEFORE UPDATE OR DELETE ON commerce_rates FOR EACH ROW EXECUTE FUNCTION commerce_immutable();
CREATE TRIGGER immutable_commerce_receipts BEFORE UPDATE OR DELETE ON commerce_receipts FOR EACH ROW EXECUTE FUNCTION commerce_immutable();
CREATE TRIGGER immutable_commerce_audit BEFORE UPDATE OR DELETE ON commerce_audit FOR EACH ROW EXECUTE FUNCTION commerce_immutable();
`
