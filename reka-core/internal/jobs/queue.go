package jobs

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/aleemkin/reka-contracts/commerce"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	"math"
	"sync"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/store/system"
)

// JobQueue manages the transactional enqueuing of durable background jobs into PostgreSQL
// and coordinates instant wakeups for worker loops via an in-memory notification channel.
type JobQueue struct {
	Commerce interface {
		Mode() string
		ResolveRate(context.Context, string) (commerce.RateCard, error)
	}
	Repo       *system.JobRepo // Underlying PostgreSQL repository for job mutations
	idGen      model.IDGen     // ULID generator
	profilesMu sync.RWMutex
	profiles   map[string]string
	notify     chan struct{} // Buffered channel (cap 1) signaled whenever a new job is enqueued
}

// NewJobQueue initializes a JobQueue using the provided repository.
func NewJobQueue(r *system.JobRepo) *JobQueue {
	return &JobQueue{
		Repo:   r,
		idGen:  model.NewULIDGen(),
		notify: make(chan struct{}, 1),
	}
}

// Enqueue persists a new job to the database and signals the runner for immediate execution.
//
// Parameters:
//   - ctx: Context for the database operation.
//   - kind: Unique job kind string (e.g. "extract_card", "transcribe_attempt", "evaluate_attempt", "generate_questions").
//   - priority: Scheduling priority pool:
//     0 = Interactive (user waiting: speech transcription, answer evaluation)
//     1 = Background (note concept extraction, question pool generation)
//     2 = Maintenance (database backups, audio purges, lease sweeps)
//   - payload: Arbitrary JSON-serializable struct or raw byte slice.
//   - dedupeKey: Optional key ensuring only one job of this kind runs concurrently (e.g. "extract:card_123").
//   - delay: Optional duration to wait before this job becomes eligible to run (run_after = now + delay).
func (q *JobQueue) Enqueue(ctx context.Context, kind string, priority int, payload any, dedupeKey string, delay time.Duration) error {
	if err := q.EnqueueTx(ctx, q.Repo, kind, priority, payload, dedupeKey, delay); err != nil {
		return err
	}
	q.Notify()
	return nil
}

// EnqueueTx persists through the provided transactional repository; notify only after commit.
func (q *JobQueue) EnqueueTx(ctx context.Context, repo *system.JobRepo, kind string, priority int, payload any, dedupeKey string, delay time.Duration) error {
	var payloadBytes []byte
	if payload != nil {
		if b, ok := payload.([]byte); ok {
			payloadBytes = b
		} else {
			var err error
			payloadBytes, err = json.Marshal(payload)
			if err != nil {
				return fmt.Errorf("marshal payload: %w", err)
			}
		}
	}

	now := time.Now().UnixMilli()
	runAfter := now
	if delay > 0 {
		runAfter += delay.Milliseconds()
	}

	var dedupeKeyPtr *string
	if dedupeKey != "" {
		dedupeKeyPtr = &dedupeKey
	}

	job := &system.Job{
		ID:          q.idGen.NewID(),
		TaskVersion: "learning-v1",
		Kind:        kind,
		Priority:    priority,
		Payload:     payloadBytes,
		DedupeKey:   dedupeKeyPtr,
		Status:      "queued",
		Attempts:    0,
		MaxAttempts: 8,
		RunAfter:    runAfter,
		LeaseUntil:  0,
		CreatedAt:   now,
		UpdatedAt:   now,
	}

	carrier := propagation.MapCarrier{}
	otel.GetTextMapPropagator().Inject(ctx, carrier)
	job.TraceParent = carrier.Get("traceparent")
	job.TraceState = carrier.Get("tracestate")
	if err := q.snapshot(ctx, repo, job); err != nil {
		return err
	}
	job.BillingExempt = q.Commerce == nil || q.Commerce.Mode() != commerce.ModeEnforced
	if parent := CurrentJob(ctx); parent != nil {
		job.BillingExempt = parent.BillingExempt
		job.TaskVersion = parent.TaskVersion
	}
	if job.TenantID == "" && (kind == "extract_card" || kind == "ingest_note" || kind == "evaluate_attempt" || kind == "generate_questions" || kind == "synthesize_prompts") {
		job.BlockedReason = "ownerless_data"
		job.RunAfter = math.MaxInt64
	}
	if err := repo.Enqueue(ctx, job); err != nil {
		return err
	}

	return nil
}

// Notify delivers a non-blocking signal to idle worker goroutines indicating that a new job is available.
func (q *JobQueue) Notify() {
	select {
	case q.notify <- struct{}{}:
	default:
	}
}

// NotifyChannel exposes the receive-only notification channel for worker goroutines to select on.
func (q *JobQueue) NotifyChannel() <-chan struct{} {
	return q.notify
}

// SetModelProfiles installs immutable startup routing for future enqueues.
func (q *JobQueue) SetModelProfiles(profiles map[string]string) {
	q.profilesMu.Lock()
	defer q.profilesMu.Unlock()
	q.profiles = make(map[string]string, len(profiles))
	for k, v := range profiles {
		q.profiles[k] = v
	}
}
func (q *JobQueue) snapshot(ctx context.Context, repo *system.JobRepo, j *system.Job) error {
	var payload map[string]any
	if err := json.Unmarshal(j.Payload, &payload); err != nil {
		return nil
	}
	var query string
	var id any
	switch j.Kind {
	case "extract_card", "ingest_note":
		query = `SELECT COALESCE(s.model_mode,'balanced'),COALESCE(v.user_id,'') FROM cards c JOIN vaults v ON v.id=c.vault_id LEFT JOIN vault_settings s ON c.vault_id=s.vault_id WHERE c.id=?`
		id = payload["card_id"]
	case "generate_questions", "synthesize_prompts":
		query = `SELECT COALESCE(s.model_mode,'balanced'),COALESCE(v.user_id,'') FROM concepts co JOIN cards c ON co.card_id=c.id JOIN vaults v ON v.id=c.vault_id LEFT JOIN vault_settings s ON c.vault_id=s.vault_id WHERE co.id=?`
		id = payload["concept_id"]
	case "evaluate_attempt":
		query = `SELECT COALESCE(s.model_mode,'balanced'),COALESCE(v.user_id,'') FROM attempts a JOIN vaults v ON v.id=a.vault_id LEFT JOIN vault_settings s ON a.vault_id=s.vault_id WHERE a.id=?`
		id = payload["attempt_id"]
	default:
		return nil
	}
	j.Mode = "balanced"
	if err := repo.Writer().QueryRowContext(ctx, query, id).Scan(&j.Mode, &j.TenantID); err != nil {
		return fmt.Errorf("snapshot job routing: %w", err)
	}
	q.profilesMu.RLock()
	j.Model = q.profiles[j.Mode]
	all, _ := json.Marshal(q.profiles)
	q.profilesMu.RUnlock()
	digest := sha256.Sum256(all)
	j.ModelConfigRevision = hex.EncodeToString(digest[:])
	if parent := CurrentJob(ctx); parent != nil && parent.Model != "" {
		j.Mode, j.Model, j.ModelConfigRevision, j.TariffVersion = parent.Mode, parent.Model, parent.ModelConfigRevision, parent.TariffVersion
	} else if q.Commerce != nil && q.Commerce.Mode() != "off" {
		rate, err := q.Commerce.ResolveRate(ctx, j.Model)
		if err != nil {
			if q.Commerce.Mode() == commerce.ModeEnforced {
				return err
			}
		} else {
			j.TariffVersion = rate.Version
		}
	}
	if admission, ok := ctx.Value(audioHoldContextKey{}).(audioReservation); ok {
		j.HoldID, j.Model, j.TariffVersion, j.Mode = admission.Hold, admission.Model, admission.Tariff, admission.Mode
	}
	return nil
}

// BackfillRouting fixes legacy queued work once without remapping existing snapshots.
func (q *JobQueue) BackfillRouting(ctx context.Context) error {
	q.profilesMu.RLock()
	defer q.profilesMu.RUnlock()
	data, _ := json.Marshal(q.profiles)
	sum := sha256.Sum256(data)
	for mode, model := range q.profiles {
		if _, err := q.Repo.Writer().ExecContext(ctx, `UPDATE jobs SET model=?,model_config_revision=? WHERE model='' AND mode=? AND status IN ('queued','running')`, model, hex.EncodeToString(sum[:]), mode); err != nil {
			return err
		}
	}
	return q.backfillTenants(ctx)
}

type audioHoldContextKey struct{}

type audioReservation struct{ Hold, Model, Tariff, Mode string }

func WithAudioReservation(ctx context.Context, hold, model, tariff, mode string) context.Context {
	return context.WithValue(ctx, audioHoldContextKey{}, audioReservation{hold, model, tariff, mode})
}
func AudioHold(ctx context.Context) string {
	admission, _ := ctx.Value(audioHoldContextKey{}).(audioReservation)
	return admission.Hold
}
func (q *JobQueue) ModelForMode(mode string) string {
	q.profilesMu.RLock()
	defer q.profilesMu.RUnlock()
	return q.profiles[mode]
}

func (q *JobQueue) backfillTenants(ctx context.Context) error {
	cursor := ""
	for {
		rows, err := q.Repo.Reader().QueryContext(ctx, `SELECT id,kind,payload FROM jobs WHERE tenant_id='' AND id>? ORDER BY id LIMIT 500`, cursor)
		if err != nil {
			return err
		}
		type pending struct{ id, kind, payload string }
		batch := []pending{}
		for rows.Next() {
			var item pending
			if err = rows.Scan(&item.id, &item.kind, &item.payload); err != nil {
				rows.Close()
				return err
			}
			batch = append(batch, item)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return nil
		}
		for _, item := range batch {
			cursor = item.id
			var payload map[string]any
			if json.Unmarshal([]byte(item.payload), &payload) != nil {
				continue
			}
			query := ""
			var id any
			switch item.kind {
			case "extract_card", "ingest_note":
				query = `SELECT COALESCE(v.user_id,'') FROM cards c JOIN vaults v ON v.id=c.vault_id WHERE c.id=?`
				id = payload["card_id"]
			case "generate_questions", "synthesize_prompts":
				query = `SELECT COALESCE(v.user_id,'') FROM concepts co JOIN cards c ON c.id=co.card_id JOIN vaults v ON v.id=c.vault_id WHERE co.id=?`
				id = payload["concept_id"]
			case "evaluate_attempt":
				query = `SELECT COALESCE(v.user_id,'') FROM attempts a JOIN vaults v ON v.id=a.vault_id WHERE a.id=?`
				id = payload["attempt_id"]
			default:
				continue
			}
			var owner string
			if err = q.Repo.Reader().QueryRowContext(ctx, query, id).Scan(&owner); err != nil {
				if err == sql.ErrNoRows {
					continue
				}
				return err
			}
			if owner == "" {
				if _, err = q.Repo.Writer().ExecContext(ctx, `UPDATE jobs SET blocked_reason='ownerless_data',run_after=? WHERE id=? AND status='queued'`, int64(math.MaxInt64), item.id); err != nil {
					return err
				}
			}
			if owner != "" {
				if _, err = q.Repo.Writer().ExecContext(ctx, `UPDATE jobs SET tenant_id=?,run_after=CASE WHEN blocked_reason='ownerless_data' THEN ? ELSE run_after END,blocked_reason=CASE WHEN blocked_reason='ownerless_data' THEN '' ELSE blocked_reason END WHERE id=? AND tenant_id=''`, owner, time.Now().UnixMilli(), item.id); err != nil {
					return err
				}
			}
		}
	}
}

// BackfillOwnership resumes explicitly assigned legacy work without changing its model or tariff snapshots.
func (q *JobQueue) BackfillOwnership(ctx context.Context) error { return q.backfillTenants(ctx) }
