package quota

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	commerce "github.com/aleemkin/reka-commerce"
	"github.com/aleemkin/reka-platform/schema"
	"strings"
	"time"
	_ "time/tzdata"

	_ "github.com/jackc/pgx/v5/stdlib"

	provider "github.com/aleemkin/reka-contracts/invocation"
	telemetry "github.com/aleemkin/reka-platform/transport"
)

// Ledger owns durable project/model quota reservations and per-upstream attempts.
// An invocation starts as unknown and stays unknown when execution is interrupted.
// This is independent of sampled telemetry and never stores prompt or response text.
type Ledger struct {
	db       *sql.DB
	limits   Limits
	commerce *commerce.Engine
}
type Limits struct {
	RPM, TPM, RPD, TPD int
	Models             map[string]ModelLimits
	MaxConnections     int
}
type ModelLimits struct {
	RPM int `json:"rpm"`
	TPM int `json:"tpm"`
	RPD int `json:"rpd"`
	TPD int `json:"tpd"`
}
type QuotaError struct{ At time.Time }

func (e *QuotaError) Error() string      { return "provider project quota exhausted" }
func (e *QuotaError) RetryAt() time.Time { return e.At }

func OpenLedger(ctx context.Context, dsn string, limits Limits) (*Ledger, error) {
	if limits.RPM <= 0 || limits.RPM > 60000 || limits.TPM < 0 || limits.RPD < 0 || limits.TPD < 0 {
		return nil, errors.New("invalid project quota limits")
	}
	for _, x := range limits.Models {
		if x.RPM <= 0 || x.RPM > 60000 || x.TPM < 0 || x.RPD < 0 || x.TPD < 0 {
			return nil, errors.New("invalid per-model quota limits")
		}
	}
	pg := strings.HasPrefix(dsn, "postgres://") || strings.HasPrefix(dsn, "postgresql://")
	if !pg {
		return nil, errors.New("quota ledger requires PostgreSQL")
	}
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return nil, err
	}
	l := &Ledger{db: db, limits: limits}

	connections := limits.MaxConnections
	if connections == 0 {
		connections = 4
	}
	if connections < 1 || connections > 100 {
		db.Close()
		return nil, errors.New("LLM database connections must be 1..100")
	}
	db.SetMaxOpenConns(connections)
	db.SetMaxIdleConns(2)
	db.SetConnMaxIdleTime(5 * time.Minute)
	if err = schema.Require(ctx, db, "llm_sidecar_schema_migrations", SchemaVersion); err != nil {
		db.Close()
		return nil, err
	}
	return l, nil
}
func (l *Ledger) Close() error { return l.db.Close() }
func (l *Ledger) bind(q string) string {

	var b strings.Builder
	n := 0
	for _, r := range q {
		if r == '?' {
			n++
			fmt.Fprintf(&b, "$%d", n)
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
func (l *Ledger) migrate(ctx context.Context) error {
	tx, err := l.db.BeginTx(ctx, nil)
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

// ConfigureCommerce shares this pool and transactions with the monetary ledger.
func (l *Ledger) ConfigureCommerce(ctx context.Context, cfg commerce.Config) error {
	e, err := commerce.New(ctx, l.db, cfg)
	if err != nil {
		return err
	}
	l.commerce = e
	return nil
}
func (l *Ledger) Commerce() *commerce.Engine { return l.commerce }
func (l *Ledger) limitsFor(model string) Limits {
	if x, ok := l.limits.Models[model]; ok {
		return Limits{RPM: x.RPM, TPM: x.TPM, RPD: x.RPD, TPD: x.TPD}
	}
	return l.limits
}

// Reserve atomically accounts for exactly one upstream attempt. Reusing an ID
// does not consume quota again. Failed and unknown requests retain conservative
// token reservations because the provider may have executed them.
func (l *Ledger) Reserve(ctx context.Context, id, project string, req provider.GenerateRequest, attempt int, now time.Time) (wait time.Duration, err error) {
	ctx, finish := telemetry.Start(ctx, "llm.quota.reserve")
	defer func() { finish(err) }()
	if id == "" || project == "" || req.Model == "" || req.MaxTokens < 0 || req.MaxTokens > 65536 || (req.ExactInputKnown && req.ExactInputTokens < 0) {
		return 0, provider.ErrInvalidLimits
	}
	if l.commerce != nil && l.commerce.Mode() == commerce.ModeEnforced && !req.ExactInputKnown {
		return 0, errors.New("paid invocation requires exact input token counting")
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var existing string
	err = tx.QueryRowContext(ctx, l.bind("SELECT id FROM llm_upstream_invocations WHERE id=?"), id).Scan(&existing)
	if err == nil {
		if l.commerce != nil && l.commerce.HasCheckpoints() && req.LogicalCallID != "" {
			return 0, commerce.ErrUnknownCall
		}
		return 0, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	_, err = tx.ExecContext(ctx, l.bind("INSERT INTO llm_project_quota(project,model) VALUES(?,?) ON CONFLICT(project,model) DO NOTHING"), project, req.Model)
	if err != nil {
		return 0, err
	}
	q := "SELECT next_at,minute_at,minute_tokens,day_at,day_requests,day_tokens FROM llm_project_quota WHERE project=? AND model=? FOR UPDATE"
	var next, minute, minuteTokens, day, dayRequests, dayTokens int64
	if err = tx.QueryRowContext(ctx, l.bind(q), project, req.Model).Scan(&next, &minute, &minuteTokens, &day, &dayRequests, &dayTokens); err != nil {
		return 0, err
	}
	// Recheck after obtaining the quota row lock; concurrent retries with the
	// same invocation ID cannot consume a second reservation.
	err = tx.QueryRowContext(ctx, l.bind("SELECT id FROM llm_upstream_invocations WHERE id=?"), id).Scan(&existing)
	if err == nil {
		if l.commerce != nil && l.commerce.HasCheckpoints() && req.LogicalCallID != "" {
			return 0, commerce.ErrUnknownCall
		}
		return 0, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return 0, err
	}
	nowMs := now.UnixMilli()
	minuteNow := now.Truncate(time.Minute).UnixMilli()
	// Gemini daily request quota follows Pacific midnight, including DST.
	pacific, err := time.LoadLocation("America/Los_Angeles")
	if err != nil {
		return 0, err
	}
	local := now.In(pacific)
	dayNow := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, pacific)
	if minute != minuteNow {
		minute = minuteNow
		minuteTokens = 0
	}
	if day != dayNow.UnixMilli() {
		day = dayNow.UnixMilli()
		dayRequests = 0
		dayTokens = 0
	}
	estimatedInput := int64(len(req.Prompt)) + int64(len(req.SystemInstruction))
	if req.ExactInputKnown {
		estimatedInput = int64(req.ExactInputTokens)
	}
	limits, err := l.persistedLimits(ctx, tx, project, req.Model, now)
	if err != nil {
		return 0, err
	}
	estimated := estimatedInput + int64(max(req.MaxTokens, 1))
	turn, pool, streak, err := l.fairTurn(ctx, tx, project, req, now)
	if err != nil {
		return 0, err
	}
	if next > nowMs {
		if err = tx.Commit(); err != nil {
			return 0, err
		}
		return time.Duration(next-nowMs) * time.Millisecond, nil
	}
	if !turn {
		if err = tx.Commit(); err != nil {
			return 0, err
		}
		return 100 * time.Millisecond, nil
	}
	if limits.TPM > 0 && minuteTokens+estimatedInput > int64(limits.TPM) {
		return 0, &QuotaError{At: time.UnixMilli(minute).Add(time.Minute)}
	}
	if (limits.RPD > 0 && dayRequests >= int64(limits.RPD)) || (limits.TPD > 0 && dayTokens+estimated > int64(limits.TPD)) {
		return 0, &QuotaError{At: dayNow.AddDate(0, 0, 1)}
	}
	_, err = tx.ExecContext(ctx, l.bind("UPDATE llm_project_quota SET next_at=?,minute_at=?,minute_tokens=?,day_at=?,day_requests=?,day_tokens=? WHERE project=? AND model=?"), nowMs+max(int64(1), 60000/int64(limits.RPM)), minute, minuteTokens+estimatedInput, day, dayRequests+1, dayTokens+estimated, project, req.Model)
	if err != nil {
		return 0, err
	}
	if l.commerce != nil {
		if err = l.commerce.ReserveInvocationTx(ctx, tx, commerce.Invocation{ID: id, TenantID: req.TenantID, LogicalCallID: req.LogicalCallID, Fingerprint: req.InputFingerprint, OperationID: req.OperationID, JobID: req.JobID, ClaimToken: req.ClaimToken, Model: req.Model, TariffVersion: req.TariffVersion, HoldID: req.HoldID, Pool: req.Pool, CallGroup: req.CallGroup, CallAttempt: req.CallAttempt, InputTokens: estimatedInput, MaxOutputTokens: int64(max(req.MaxTokens, 1)), Now: now}); err != nil {
			return 0, err
		}
	}
	inserted, err := tx.ExecContext(ctx, l.bind("INSERT INTO llm_upstream_invocations(id,tenant_id,operation_id,job_id,purpose,project,model,attempt,reserved_at,outcome,reserved_tokens,reserved_input_tokens,logical_call_id,tariff_version,hold_id,input_fingerprint,billing_disposition) VALUES(?,?,?,?,?,?,?,?,?,'unknown',?,?,?,?,?,?,?) ON CONFLICT(id) DO NOTHING"), id, req.TenantID, req.OperationID, req.JobID, req.Purpose, project, req.Model, attempt, nowMs, estimated, estimatedInput, req.LogicalCallID, req.TariffVersion, req.HoldID, req.InputFingerprint, "unresolved")
	if err != nil {
		return 0, err
	}
	if affected, err := inserted.RowsAffected(); err != nil {
		return 0, err
	} else if affected != 1 {
		return 0, errors.New("invocation reservation conflict")
	}
	if err = l.finishTurn(ctx, tx, project, req, pool, streak); err != nil {
		return 0, err
	}
	return 0, tx.Commit()
}

// Cooldown applies provider 429 backpressure to all replicas and API keys.
func (l *Ledger) Cooldown(ctx context.Context, project, model string, until time.Time) (err error) {
	ctx, finish := telemetry.Start(ctx, "llm.quota.cooldown")
	defer func() { finish(err) }()
	_, err = l.db.ExecContext(ctx, l.bind("UPDATE llm_project_quota SET next_at=CASE WHEN next_at<? THEN ? ELSE next_at END WHERE project=? AND model=?"), until.UnixMilli(), until.UnixMilli(), project, model)
	return err
}

func (l *Ledger) Settle(ctx context.Context, id, outcome string, resp *provider.GenerateResponse) (err error) {
	ctx, finish := telemetry.Start(ctx, "llm.usage.settle")
	defer func() { finish(err) }()
	if outcome != "success" && outcome != "failed" {
		return errors.New("invalid settlement outcome")
	}
	if resp == nil {
		resp = &provider.GenerateResponse{}
	}
	validUsage := false
	if resp.UsageKnown {
		_, validationErr := commerce.Price(commerce.RateCard{}, commerce.UsageReport{Known: true, InputTokens: int64(resp.PromptTokens), CachedTokens: int64(resp.CachedTokens), OutputTokens: int64(resp.CandidateTokens), ThinkingTokens: int64(resp.ThinkingTokens), TotalTokens: int64(resp.TotalTokens)})
		validUsage = validationErr == nil
		if !validUsage {
			telemetry.Event(ctx, "llm.invalid_usage")
		}
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := "SELECT project,model,reserved_at,reserved_tokens,reserved_input_tokens,outcome,usage_known,input_tokens,output_tokens,cached_tokens,thinking_tokens,total_tokens FROM llm_upstream_invocations WHERE id=? FOR UPDATE"
	var project, model, existing string
	var at, reserved, reservedInput int64
	var known int
	var previous provider.GenerateResponse
	if err = tx.QueryRowContext(ctx, l.bind(q), id).Scan(&project, &model, &at, &reserved, &reservedInput, &existing, &known, &previous.PromptTokens, &previous.CandidateTokens, &previous.CachedTokens, &previous.ThinkingTokens, &previous.TotalTokens); err != nil {
		return err
	}
	if existing != "unknown" {
		if existing != outcome {
			return errors.New("invocation settlement conflict")
		}
		if known != 0 {
			if !resp.UsageKnown || previous.PromptTokens != resp.PromptTokens || previous.CandidateTokens != resp.CandidateTokens || previous.CachedTokens != resp.CachedTokens || previous.ThinkingTokens != resp.ThinkingTokens || previous.TotalTokens != resp.TotalTokens {
				return commerce.ErrConflict
			}
			return tx.Commit()
		}
		if !resp.UsageKnown {
			return tx.Commit()
		}
	}
	_, err = tx.ExecContext(ctx, l.bind("UPDATE llm_upstream_invocations SET settled_at=?,outcome=?,actual_model=?,input_tokens=?,output_tokens=?,cached_tokens=?,thinking_tokens=?,total_tokens=?,usage_known=? WHERE id=?"), time.Now().UnixMilli(), outcome, resp.ModelName, resp.PromptTokens, resp.CandidateTokens, resp.CachedTokens, resp.ThinkingTokens, resp.TotalTokens, boolInt(resp.UsageKnown), id)
	if err != nil {
		return err
	}
	// Only reconcile a known successful usage report. Unknown or failed calls
	// retain conservative reservations, and settlement never modifies new windows.
	if outcome == "success" && validUsage {
		actualTotal := resp.TotalTokens
		if actualTotal == 0 {
			actualTotal = resp.PromptTokens + resp.CandidateTokens + resp.ThinkingTokens
		}
		deltaInput := int64(resp.PromptTokens) - reservedInput
		deltaTotal := int64(actualTotal) - reserved
		pacific, err := time.LoadLocation("America/Los_Angeles")
		if err != nil {
			return err
		}
		started := time.UnixMilli(at)
		local := started.In(pacific)
		day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, pacific).UnixMilli()
		_, err = tx.ExecContext(ctx, l.bind("UPDATE llm_project_quota SET minute_tokens=CASE WHEN minute_at=? THEN CASE WHEN minute_tokens+?<0 THEN 0 ELSE minute_tokens+? END ELSE minute_tokens END,day_tokens=CASE WHEN day_at=? THEN CASE WHEN day_tokens+?<0 THEN 0 ELSE day_tokens+? END ELSE day_tokens END WHERE project=? AND model=?"), started.Truncate(time.Minute).UnixMilli(), deltaInput, deltaInput, day, deltaTotal, deltaTotal, project, model)
		if err != nil {
			return err
		}
	}
	if l.commerce != nil {
		checkpoint, err := json.Marshal(resp)
		if err != nil {
			return err
		}
		if err = l.commerce.SettleInvocationTx(ctx, tx, id, outcome, commerce.UsageReport{Known: resp.UsageKnown, InputTokens: int64(resp.PromptTokens), CachedTokens: int64(resp.CachedTokens), OutputTokens: int64(resp.CandidateTokens), ThinkingTokens: int64(resp.ThinkingTokens), TotalTokens: int64(resp.TotalTokens), ActualModel: resp.ModelName, Response: checkpoint}); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, l.bind("UPDATE llm_upstream_invocations SET billing_disposition=(SELECT billing_disposition FROM commerce_invocations WHERE id=?) WHERE id=?"), id, id); err != nil {
			return err
		}
	} else if outcome == "success" && resp.UsageKnown && !validUsage {
		if _, err = tx.ExecContext(ctx, l.bind("UPDATE llm_upstream_invocations SET billing_disposition='invalid_usage' WHERE id=?"), id); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
func invocationID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (l *Ledger) DB() *sql.DB { return l.db }

const SchemaVersion = 2

// Migrate applies provider admission tables independently of runtime construction.
func Migrate(ctx context.Context, db *sql.DB) error {
	return (&Ledger{db: db}).migrate(ctx)
}
