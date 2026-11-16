// Package workersai balances Workers AI calls across Cloudflare accounts by
// neuron usage. Language model and speech calls share one pool, so every
// replica of every caller sees the same per-account totals.
package workersai

import (
	"context"
	"database/sql"
	"errors"
	"regexp"
	"time"

	api "github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/core/billing/accounting"
	"github.com/aleemkin/reka/internal/core/billing/migrations"
	"github.com/aleemkin/reka/internal/platform/schema"
	"github.com/aleemkin/reka/internal/platform/transport"
	pool "github.com/aleemkin/reka/internal/platform/workersai"
)

// TaskSpeech marks a transcription call. Speech counts toward account
// balancing but carries no customer charge.
const TaskSpeech = "speech"

const maxCooldown = 24 * time.Hour

var callIDPattern = regexp.MustCompile(`^[a-f0-9]{32,64}$`)

// Ledger selects accounts and records every upstream attempt.
type Ledger struct {
	db     *sql.DB
	engine *accounting.Engine
	now    func() time.Time
}

// New synchronizes the configured account pool and returns a ledger. Accounts
// removed from configuration stay in history but are no longer selected.
func New(ctx context.Context, db *sql.DB, engine *accounting.Engine, accounts []pool.Account) (*Ledger, error) {
	if db == nil || engine == nil || len(accounts) == 0 {
		return nil, errors.New("the Workers AI ledger requires a database, billing engine and accounts")
	}
	if err := schema.Require(ctx, db, "commerce_schema_migrations", migrations.Version); err != nil {
		return nil, err
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "UPDATE workers_ai_accounts SET active=0"); err != nil {
		return nil, err
	}
	for _, a := range accounts {
		a.Weight = max(a.Weight, 1)
		if _, err = tx.ExecContext(ctx, `INSERT INTO workers_ai_accounts(name,weight,daily_neuron_limit,active) VALUES($1,$2,$3,1)
ON CONFLICT(name) DO UPDATE SET weight=excluded.weight,daily_neuron_limit=excluded.daily_neuron_limit,active=1`, a.Name, a.Weight, a.DailyNeuronLimit); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return &Ledger{db: db, engine: engine, now: time.Now}, nil
}

// Reservation describes one upstream attempt before dispatch.
type Reservation struct {
	ID               string
	Task             string
	Model            string
	EstimatedNeurons int64
	Exclude          []string
	Identity         api.Invocation
}

type candidate struct {
	name                string
	weight, limit, used int64
	cooldownUntil       int64
}

// Reserve picks the eligible account with the lowest weighted neuron usage for
// the current UTC day and records the attempt. Billable attempts also reserve
// the customer's funds in the same transaction.
func (l *Ledger) Reserve(ctx context.Context, r Reservation) (account string, err error) {
	ctx, finish := transport.Start(ctx, "workers_ai.reserve")
	defer func() { finish(err) }()
	if !callIDPattern.MatchString(r.ID) || r.Task == "" || len(r.Task) > 32 || r.Model == "" || len(r.Model) > 200 || r.EstimatedNeurons < 1 || r.Identity.TenantID == "" {
		return "", api.ErrInvalidRequest
	}
	billable := r.Task != TaskSpeech
	now := l.now()
	day := utcDay(now)
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	// Lock the pool first, then read usage in a new statement so every
	// replica chooses on totals committed by the previous lock holder.
	rows, err := tx.QueryContext(ctx, "SELECT name,weight,daily_neuron_limit,cooldown_until FROM workers_ai_accounts WHERE active=1 ORDER BY name FOR UPDATE")
	if err != nil {
		return "", err
	}
	var candidates []candidate
	for rows.Next() {
		var c candidate
		if err = rows.Scan(&c.name, &c.weight, &c.limit, &c.cooldownUntil); err != nil {
			rows.Close()
			return "", err
		}
		candidates = append(candidates, c)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return "", err
	}
	usage := map[string]int64{}
	rows, err = tx.QueryContext(ctx, "SELECT account,reserved_neurons+used_neurons FROM workers_ai_usage WHERE day=$1", day)
	if err != nil {
		return "", err
	}
	for rows.Next() {
		var account string
		var total int64
		if err = rows.Scan(&account, &total); err != nil {
			rows.Close()
			return "", err
		}
		usage[account] = total
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return "", err
	}
	for i := range candidates {
		candidates[i].used = usage[candidates[i].name]
	}
	var existing, task, model, tenant, operation string
	var estimated int64
	err = tx.QueryRowContext(ctx, "SELECT account,task,model,tenant_id,operation_id,estimated_neurons FROM workers_ai_calls WHERE id=$1", r.ID).Scan(&existing, &task, &model, &tenant, &operation, &estimated)
	if err == nil {
		if task != r.Task || model != r.Model || tenant != r.Identity.TenantID || operation != r.Identity.OperationID || estimated != r.EstimatedNeurons {
			return "", api.ErrConflict
		}
		// A repeated reservation must never dispatch a second billable call.
		if billable && r.Identity.LogicalCallID != "" && l.engine.HasCheckpoints() {
			return "", api.ErrUnknownCall
		}
		return existing, tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	chosen, retryAt := choose(candidates, r.Exclude, r.EstimatedNeurons, now)
	if chosen == "" {
		return "", &api.RetryError{At: retryAt}
	}
	if billable {
		invocation := r.Identity
		invocation.Task = r.Task
		invocation.ID, invocation.Model, invocation.EstimatedNeurons, invocation.Now = r.ID, r.Model, r.EstimatedNeurons, now
		if err = l.engine.ReserveInvocationTx(ctx, tx, invocation); err != nil {
			return "", err
		}
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO workers_ai_usage(account,day,reserved_neurons) VALUES($1,$2,$3)
ON CONFLICT(account,day) DO UPDATE SET reserved_neurons=workers_ai_usage.reserved_neurons+excluded.reserved_neurons`, chosen, day, r.EstimatedNeurons); err != nil {
		return "", err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO workers_ai_calls(id,account,day,task,model,tenant_id,operation_id,billable,estimated_neurons,reserved_at)
VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, r.ID, chosen, day, r.Task, r.Model, r.Identity.TenantID, r.Identity.OperationID, boolInt(billable), r.EstimatedNeurons, now.UnixMilli()); err != nil {
		return "", err
	}
	return chosen, tx.Commit()
}

// choose returns the eligible account with the lowest usage per unit weight,
// breaking ties by name. With no eligible account it returns when to retry.
func choose(candidates []candidate, exclude []string, estimate int64, now time.Time) (string, time.Time) {
	excluded := map[string]bool{}
	for _, name := range exclude {
		excluded[name] = true
	}
	retryAt := time.Time{}
	later := func(t time.Time) {
		if retryAt.IsZero() || t.Before(retryAt) {
			retryAt = t
		}
	}
	best := -1
	for i, c := range candidates {
		switch {
		case excluded[c.name]:
			later(now.Add(time.Minute))
		case c.cooldownUntil > now.UnixMilli():
			later(time.UnixMilli(c.cooldownUntil))
		case c.limit > 0 && c.used+estimate > c.limit:
			later(nextUTCDay(now))
		case best < 0 || c.used*candidates[best].weight < candidates[best].used*c.weight:
			best = i
		}
	}
	if best < 0 {
		if retryAt.IsZero() {
			retryAt = now.Add(time.Minute)
		}
		return "", retryAt
	}
	return candidates[best].name, time.Time{}
}

// Settle records the outcome of a reserved attempt. Successful usage replaces
// the reservation with measured neurons; a definite failure releases it; an
// attempt that is never settled keeps its conservative reservation.
func (l *Ledger) Settle(ctx context.Context, id, outcome string, usage api.UsageReport) (err error) {
	ctx, finish := transport.Start(ctx, "workers_ai.settle")
	defer func() { finish(err) }()
	if outcome != "success" && outcome != "failed" {
		return api.ErrInvalidRequest
	}
	if usage.Neurons < 0 || usage.InputTokens < 0 || usage.OutputTokens < 0 {
		return api.ErrInvalidUsage
	}
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var account, existing string
	var day, estimated, billable, previousNeurons int64
	err = tx.QueryRowContext(ctx, "SELECT account,day,outcome,estimated_neurons,billable,neurons FROM workers_ai_calls WHERE id=$1 FOR UPDATE", id).Scan(&account, &day, &existing, &estimated, &billable, &previousNeurons)
	if errors.Is(err, sql.ErrNoRows) {
		return api.ErrNotFound
	}
	if err != nil {
		return err
	}
	if existing == "unknown" {
		used := int64(0)
		if outcome == "success" {
			used = usage.Neurons
			if !usage.Known {
				used = estimated
			}
		}
		if _, err = tx.ExecContext(ctx, "UPDATE workers_ai_usage SET reserved_neurons=GREATEST(reserved_neurons-$1,0),used_neurons=used_neurons+$2 WHERE account=$3 AND day=$4", estimated, used, account, day); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE workers_ai_calls SET outcome=$1,neurons=$2,settled_at=$3 WHERE id=$4", outcome, used, l.now().UnixMilli(), id); err != nil {
			return err
		}
	} else if existing != outcome || (billable == 0 && outcome == "success" && usage.Known && previousNeurons != usage.Neurons) {
		return api.ErrConflict
	}
	if billable == 1 {
		if err = l.engine.SettleInvocationTx(ctx, tx, id, outcome, usage); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ReportFailure removes an account from selection until the given time, for
// example after an authentication error or an upstream rate limit.
func (l *Ledger) ReportFailure(ctx context.Context, account, reason string, until time.Time) error {
	now := l.now()
	if account == "" || len(reason) > 200 || !until.After(now) {
		return api.ErrInvalidRequest
	}
	if until.After(now.Add(maxCooldown)) {
		until = now.Add(maxCooldown)
	}
	result, err := l.db.ExecContext(ctx, "UPDATE workers_ai_accounts SET cooldown_until=GREATEST(cooldown_until,$1),cooldown_reason=$2 WHERE name=$3", until.UnixMilli(), reason, account)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return api.ErrNotFound
	}
	return nil
}

func utcDay(t time.Time) int64 { return t.UTC().Unix() / 86400 }

func nextUTCDay(t time.Time) time.Time {
	return time.Unix((utcDay(t)+1)*86400, 0)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
