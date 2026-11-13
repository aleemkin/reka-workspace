package system

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/core/store/base"
	"github.com/aleemkin/reka/internal/core/store/db"
)

var ErrLeaseLost = errors.New("job lease lost")

type ClaimOptions struct {
	WorkerID string
	Now      time.Time
	Lease    time.Duration
	Priority int
}

// JobsChannel is the PostgreSQL notification channel signalled on enqueue.
const JobsChannel = "reka_jobs"

type JobRepo struct{ base.DBTXBase }

func NewJobRepo(database db.Database) *JobRepo { return &JobRepo{DBTXBase: base.NewDBTXBase(database)} }
func (r *JobRepo) WithTx(tx db.DBTX) *JobRepo {
	return &JobRepo{DBTXBase: base.NewTxDBTXBase(r.DB(), tx)}
}

func (r *JobRepo) Enqueue(ctx context.Context, j *Job) error {
	_, err := r.Writer().ExecContext(ctx, `INSERT INTO jobs
 (id,kind,priority,payload,dedupe_key,status,attempts,max_attempts,run_after,lease_until,last_error,created_at,updated_at,lease_owner,claim_token,trace_parent,trace_state,task_version,tariff_version,hold_id,blocked_reason,tenant_id,billing_exempt,neuron_ceiling,max_revivals,ai_configuration)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?) ON CONFLICT DO NOTHING`, j.ID, j.Kind, j.Priority, string(j.Payload), j.DedupeKey, j.Status, j.Attempts, j.MaxAttempts, j.RunAfter, j.LeaseUntil, j.LastError, j.CreatedAt, j.UpdatedAt, j.LeaseOwner, j.ClaimToken, j.TraceParent, j.TraceState, defaultTaskVersion(j.TaskVersion), j.TariffVersion, j.HoldID, j.BlockedReason, j.TenantID, boolFlag(j.BillingExempt), j.NeuronCeiling, j.MaxRevivals, j.AIConfiguration)
	if err != nil {
		return err
	}
	// Inside a transaction the notification is delivered only on commit, so
	// workers in other processes never wake for uncommitted work.
	_, err = r.Writer().ExecContext(ctx, "SELECT pg_notify('"+JobsChannel+"','')")
	return err
}
func (r *JobRepo) Claim(ctx context.Context, o ClaimOptions) (*Job, error) {
	return r.claim(ctx, o, false)
}
func (r *JobRepo) claim(ctx context.Context, o ClaimOptions, fair bool) (*Job, error) {
	if o.WorkerID == "" || o.Lease <= 0 || o.Now.IsZero() || o.Priority < 0 || o.Priority > 2 {
		return nil, errors.New("invalid claim options")
	}
	var tokenBytes [24]byte
	if _, err := rand.Read(tokenBytes[:]); err != nil {
		return nil, err
	}
	token := hex.EncodeToString(tokenBytes[:])
	now := o.Now.UnixMilli()
	until := o.Now.Add(o.Lease).UnixMilli()
	selection := `SELECT id FROM jobs WHERE status='queued' AND run_after<=? AND priority=? AND attempts<max_attempts ORDER BY run_after,id LIMIT 1 FOR UPDATE SKIP LOCKED`
	if fair {
		selection = `SELECT j.id FROM jobs j LEFT JOIN job_tenant_turns t ON t.tenant_id=j.tenant_id AND t.priority=j.priority WHERE j.status='queued' AND j.run_after<=? AND j.priority=? AND j.attempts<j.max_attempts ORDER BY COALESCE(t.last_sequence,0),j.run_after,j.id LIMIT 1`
		selection += ` FOR UPDATE OF j SKIP LOCKED`
	}
	query := `UPDATE jobs SET status='running',blocked_reason='',lease_until=?,attempts=attempts+1,updated_at=?,lease_owner=?,claim_token=? WHERE id=(` + selection + `) AND status='queued'
 RETURNING id,kind,priority,payload,dedupe_key,status,attempts,max_attempts,run_after,lease_until,last_error,created_at,updated_at,COALESCE(lease_owner,''),COALESCE(claim_token,''),COALESCE(trace_parent,''),COALESCE(trace_state,''),task_version,tariff_version,hold_id,blocked_reason,tenant_id,billing_exempt,neuron_ceiling,ai_configuration`
	var j Job
	var payload string
	err := r.Writer().QueryRowContext(ctx, query, until, now, o.WorkerID, token, now, o.Priority).Scan(&j.ID, &j.Kind, &j.Priority, &payload, &j.DedupeKey, &j.Status, &j.Attempts, &j.MaxAttempts, &j.RunAfter, &j.LeaseUntil, &j.LastError, &j.CreatedAt, &j.UpdatedAt, &j.LeaseOwner, &j.ClaimToken, &j.TraceParent, &j.TraceState, &j.TaskVersion, &j.TariffVersion, &j.HoldID, &j.BlockedReason, &j.TenantID, &j.BillingExempt, &j.NeuronCeiling, &j.AIConfiguration)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("claim job: %w", err)
	}
	j.Payload = []byte(payload)
	return &j, nil
}
func fenced(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrLeaseLost
	}
	return nil
}
func (r *JobRepo) Complete(ctx context.Context, id, token string, now int64) error {
	return fenced(r.Writer().ExecContext(ctx, `UPDATE jobs SET status='done',lease_until=0,lease_owner=NULL,claim_token=NULL,updated_at=? WHERE id=? AND claim_token=? AND status='running' AND lease_until>?`, now, id, token, now))
}

// Fail records a failed attempt and returns the job's new status. A job whose
// attempts are used up is revived at reviveAt with a fresh attempt budget while
// it has revivals left; otherwise, or when dead is set, it becomes 'dead'.
func (r *JobRepo) Fail(ctx context.Context, id, token, description string, retryAt, reviveAt, now int64, dead bool) (string, error) {
	flag := 0
	if dead {
		flag = 1
	}
	var status string
	err := r.Writer().QueryRowContext(ctx, `UPDATE jobs SET `+exhaustedTransition+`,last_error=?,lease_until=0,lease_owner=NULL,claim_token=NULL,updated_at=? WHERE id=? AND claim_token=? AND status='running' AND lease_until>? RETURNING status`,
		flag, flag, flag, reviveAt, retryAt, description, now, id, token, now).Scan(&status)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrLeaseLost
	}
	return status, err
}

// exhaustedTransition sets status, run_after, attempts and revivals from the
// pre-update row. Its placeholders are the dead flag (three times), reviveAt
// and retryAt. Expired leases use it with dead=0 and retryAt=now.
const exhaustedTransition = `status=CASE WHEN ?=1 THEN 'dead' WHEN attempts<max_attempts OR revivals<max_revivals THEN 'queued' ELSE 'dead' END,` +
	`attempts=CASE WHEN ?=0 AND attempts>=max_attempts AND revivals<max_revivals THEN 0 ELSE attempts END,` +
	`revivals=CASE WHEN ?=0 AND attempts>=max_attempts AND revivals<max_revivals THEN revivals+1 ELSE revivals END,` +
	`run_after=CASE WHEN attempts>=max_attempts AND revivals<max_revivals THEN ?::BIGINT ELSE ?::BIGINT END`

func (r *JobRepo) Defer(ctx context.Context, id, token string, retryAt, now int64) error {
	return fenced(r.Writer().ExecContext(ctx, `UPDATE jobs SET status='queued',attempts=CASE WHEN attempts>0 THEN attempts-1 ELSE 0 END,run_after=?,lease_until=0,lease_owner=NULL,claim_token=NULL,updated_at=? WHERE id=? AND claim_token=? AND status='running' AND lease_until>?`, retryAt, now, id, token, now))
}

// ReclaimExpiredLeases requeues jobs whose workers stopped renewing their
// lease, reviving or killing those with no attempts left, and returns the jobs
// that became dead.
func (r *JobRepo) ReclaimExpiredLeases(ctx context.Context, now, reviveAt int64) ([]Job, error) {
	rows, err := r.Writer().QueryContext(ctx, `UPDATE jobs SET `+exhaustedTransition+`,lease_until=0,lease_owner=NULL,claim_token=NULL,updated_at=? WHERE status='running' AND lease_until<=? RETURNING id,kind,payload,status`,
		0, 0, 0, reviveAt, now, now, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var dead []Job
	for rows.Next() {
		var j Job
		var payload string
		if err := rows.Scan(&j.ID, &j.Kind, &payload, &j.Status); err != nil {
			return nil, err
		}
		if j.Status == "dead" {
			j.Payload = []byte(payload)
			dead = append(dead, j)
		}
	}
	return dead, rows.Err()
}
func (r *JobRepo) ExtendLease(ctx context.Context, id, token string, until, now int64) error {
	return fenced(r.Writer().ExecContext(ctx, `UPDATE jobs SET lease_until=?,updated_at=? WHERE id=? AND claim_token=? AND status='running' AND lease_until>?`, until, now, id, token, now))
}

// AssertLease must run in the same short transaction as the protected domain writes.
func (r *JobRepo) AssertLease(ctx context.Context, id, token string, now int64) error {
	query := `SELECT claim_token,status,lease_until FROM jobs WHERE id=? FOR UPDATE`
	var current, status string
	var until int64
	if err := r.Writer().QueryRowContext(ctx, query, id).Scan(&current, &status, &until); err != nil {
		return ErrLeaseLost
	}
	if current != token || status != "running" || until <= now {
		return ErrLeaseLost
	}
	return nil
}

// BlockForBilling preserves the retry budget while exposing a durable reason.
func (r *JobRepo) BlockForBilling(ctx context.Context, id, token, reason string, retryAt, now int64) error {
	return fenced(r.Writer().ExecContext(ctx, `UPDATE jobs SET status='queued',blocked_reason=?,attempts=CASE WHEN attempts>0 THEN attempts-1 ELSE 0 END,run_after=?,lease_until=0,lease_owner=NULL,claim_token=NULL,updated_at=? WHERE id=? AND claim_token=? AND status='running' AND lease_until>?`, reason, retryAt, now, id, token, now))
}

// ClaimFair applies a persistent 3:1 pool schedule and round-robin tenant turns.
// Exact-priority Claim remains available for maintenance and repository callers.
func (r *JobRepo) ClaimFair(ctx context.Context, o ClaimOptions) (*Job, error) {
	if o.Priority == 2 {
		return r.Claim(ctx, o)
	}
	var result *Job
	err := r.DB().WriteTx(ctx, func(tx *sql.Tx) error {
		bound := db.Bind(tx)
		{
			if _, err := bound.ExecContext(ctx, `SELECT pg_advisory_xact_lock(?)`, int64(1380272963)); err != nil {
				return err
			}
		}
		var sequence int64
		if err := bound.QueryRowContext(ctx, `SELECT sequence FROM job_dispatch_state WHERE id=1`).Scan(&sequence); err != nil {
			return err
		}
		priority := 0
		if sequence%4 == 3 {
			priority = 1
		}
		repo := r.WithTx(tx)
		options := o
		options.Priority = priority
		var err error
		result, err = repo.claim(ctx, options, true)
		if err != nil {
			return err
		}
		if result == nil {
			options.Priority = 1 - priority
			result, err = repo.claim(ctx, options, true)
			if err != nil {
				return err
			}
		}
		if result == nil {
			return nil
		}
		sequence++
		if _, err = bound.ExecContext(ctx, `UPDATE job_dispatch_state SET sequence=? WHERE id=1`, sequence); err != nil {
			return err
		}
		_, err = bound.ExecContext(ctx, `INSERT INTO job_tenant_turns(tenant_id,priority,last_sequence) VALUES(?,?,?) ON CONFLICT(tenant_id,priority) DO UPDATE SET last_sequence=excluded.last_sequence`, result.TenantID, result.Priority, sequence)
		return err
	})
	return result, err
}

func boolFlag(value bool) int {
	if value {
		return 1
	}
	return 0
}

func defaultTaskVersion(v string) string {
	if v == "" {
		return learning.TaskVersion
	}
	return v
}
