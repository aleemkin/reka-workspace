package jobs

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/store/db"
	"github.com/aleemkin/reka/internal/core/store/system"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
)

// JobQueue manages the transactional enqueuing of durable background jobs into PostgreSQL
// and coordinates instant wakeups for worker loops via an in-memory notification channel.
type JobQueue struct {
	PersonalAI     bool
	NeuronCeilings commerce.TaskNeuronCeilings
	Commerce       interface {
		Mode() string
		ResolveRate(context.Context) (commerce.RateCard, error)
	}
	Repo   *system.JobRepo // Underlying PostgreSQL repository for job mutations
	idGen  model.IDGen     // ULID generator
	notify chan struct{}   // Buffered channel (cap 1) signaled whenever a new job is enqueued
}

// NewJobQueue initializes a JobQueue using the provided repository.
func NewJobQueue(r *system.JobRepo) *JobQueue {
	return &JobQueue{
		Repo:   r,
		idGen:  model.NewULIDGen(),
		notify: make(chan struct{}, 1),
	}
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

	budget := budgetFor(kind)
	if userRequested(ctx) {
		budget.revivals = 0
	}
	job := &system.Job{
		ID:          q.idGen.NewID(),
		TaskVersion: learning.TaskVersion,
		Kind:        kind,
		Priority:    priority,
		Payload:     payloadBytes,
		DedupeKey:   dedupeKeyPtr,
		Status:      "queued",
		Attempts:    0,
		MaxAttempts: budget.attempts,
		MaxRevivals: budget.revivals,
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
	job.BillingExempt = q.PersonalAI || q.Commerce == nil || q.Commerce.Mode() != commerce.ModeEnforced
	if parent := CurrentJob(ctx); parent != nil {
		job.BillingExempt = q.PersonalAI || parent.BillingExempt
		job.TaskVersion = parent.TaskVersion
	}
	if job.TenantID == "" && (kind == "extract_note" || kind == "evaluate_attempt" || kind == "generate_questions") {
		return fmt.Errorf("%s job has no owner", kind)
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

// snapshot records the job's owner and billing snapshot at enqueue. Child
// jobs inherit the tariff of the job that created them.
func (q *JobQueue) snapshot(ctx context.Context, repo *system.JobRepo, j *system.Job) error {
	var payload map[string]any
	if err := json.Unmarshal(j.Payload, &payload); err != nil {
		return nil
	}
	var query string
	var id any
	switch j.Kind {
	case "extract_note":
		query = `SELECT COALESCE(v.user_id,'') FROM notes c JOIN vaults v ON v.id=c.vault_id WHERE c.id=?`
		id = payload["note_id"]
	case "generate_questions":
		query = `SELECT COALESCE(v.user_id,'') FROM concepts co JOIN notes c ON co.note_id=c.id JOIN vaults v ON v.id=c.vault_id WHERE co.id=?`
		id = payload["concept_id"]
	case "evaluate_attempt":
		query = `SELECT COALESCE(v.user_id,'') FROM attempts a JOIN vaults v ON v.id=a.vault_id WHERE a.id=?`
		id = payload["attempt_id"]
	default:
		return nil
	}
	if err := repo.SQL().QueryRowContext(ctx, query, id).Scan(&j.TenantID); err != nil {
		return fmt.Errorf("snapshot job owner: %w", err)
	}
	if q.PersonalAI {
		task := map[string]string{"extract_note": "study", "generate_questions": "question", "evaluate_attempt": "judge"}[j.Kind]
		model, reasoning := "gpt-6.1-sol", "low"
		err := db.Bind(repo.SQL()).QueryRowContext(ctx, `SELECT model,reasoning FROM ai_settings WHERE user_id=? AND task=?`, j.TenantID, task).Scan(&model, &reasoning)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		config, _ := json.Marshal(map[string]string{"model": model, "reasoning": reasoning})
		j.AIConfiguration = string(config)
		j.BillingExempt = true
		return nil
	}
	if parent := CurrentJob(ctx); parent != nil && parent.TariffVersion != "" {
		j.TariffVersion = parent.TariffVersion
	} else if q.Commerce != nil && q.Commerce.Mode() != commerce.ModeOff {
		rate, err := q.Commerce.ResolveRate(ctx)
		if err != nil {
			if q.Commerce.Mode() == commerce.ModeEnforced {
				return err
			}
		} else {
			j.TariffVersion = rate.Version
		}
	}
	j.NeuronCeiling = q.NeuronCeilings.For(j.Kind)
	if admission, ok := ctx.Value(audioHoldContextKey{}).(audioReservation); ok {
		j.HoldID, j.TariffVersion = admission.Hold, admission.Tariff
	}
	return nil
}

type audioHoldContextKey struct{}

type audioReservation struct{ Hold, Tariff string }

// WithAudioReservation attaches the funds reserved for an uploaded answer to
// the evaluation job it creates.
func WithAudioReservation(ctx context.Context, hold, tariff string) context.Context {
	return context.WithValue(ctx, audioHoldContextKey{}, audioReservation{hold, tariff})
}

// AudioHold returns the hold attached by WithAudioReservation.
func AudioHold(ctx context.Context) string {
	admission, _ := ctx.Value(audioHoldContextKey{}).(audioReservation)
	return admission.Hold
}

// retryBudget bounds paid work: each attempt of a learning job may make up to
// two Workers AI calls (one repair), and an exhausted job is revived on the
// next UTC day at most `revivals` times before it is marked dead.
type retryBudget struct{ attempts, revivals int }

func budgetFor(kind string) retryBudget {
	switch kind {
	case "extract_note", "generate_questions":
		return retryBudget{attempts: 3, revivals: 1}
	case "evaluate_attempt":
		return retryBudget{attempts: 3}
	}
	return retryBudget{attempts: 8}
}

type userRequestKey struct{}

// UserRequested marks jobs enqueued at a user's explicit request, such as a
// manual retry. The user is present to retry again, so these jobs are not
// revived on a later day.
func UserRequested(ctx context.Context) context.Context {
	return context.WithValue(ctx, userRequestKey{}, true)
}

func userRequested(ctx context.Context) bool {
	requested, _ := ctx.Value(userRequestKey{}).(bool)
	return requested
}
