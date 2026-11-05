package practice

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/aleemkin/reka-core/internal/store/base"
	"github.com/aleemkin/reka-core/internal/store/db"
)

// AttemptRepo provides data access for answer attempts, audio takes, and confidence records.
type AttemptRepo struct {
	base.DBTXBase
}

// NewAttemptRepo creates a new AttemptRepo.
func NewAttemptRepo(db db.Database) *AttemptRepo {
	return &AttemptRepo{DBTXBase: base.NewDBTXBase(db)}
}

// WithTx returns an AttemptRepo operating within an active transaction.
func (r *AttemptRepo) WithTx(tx db.DBTX) *AttemptRepo {
	return &AttemptRepo{DBTXBase: base.NewTxDBTXBase(r.DB(), tx)}
}

// InsertAttempt inserts a new attempt record.
func (r *AttemptRepo) InsertAttempt(ctx context.Context, a *Attempt) error {
	query := `
		INSERT INTO attempts (
			id, vault_id, concept_id, question_version_id, note_id,
			input_mode, feedback_mode, pipeline_state, rev,
			takes, final_take, transcript, asr_meta, speech_meta,
			error, idempotency_key, created_at, submitted_at, transcribed_at, evaluated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err := r.Writer().ExecContext(ctx, query,
		a.ID, a.VaultID, a.ConceptID, a.QuestionVersionID, a.NoteID,
		a.InputMode, a.FeedbackMode, a.PipelineState, a.Rev,
		a.Takes, a.FinalTake, a.Transcript, a.ASRMeta, a.SpeechMeta,
		a.Error, a.IdempotencyKey, a.CreatedAt, a.SubmittedAt, a.TranscribedAt, a.EvaluatedAt,
	)
	if err != nil {
		return fmt.Errorf("inserting attempt: %w", err)
	}
	return nil
}

// GetAttemptByID retrieves an attempt by its ID.
func (r *AttemptRepo) GetAttemptByID(ctx context.Context, id string) (*Attempt, error) {
	query := `
		SELECT id, vault_id, concept_id, question_version_id, note_id,
		       input_mode, feedback_mode, pipeline_state, rev,
		       takes, final_take, transcript, asr_meta, speech_meta,
		       error, idempotency_key, created_at, submitted_at, transcribed_at, evaluated_at
		FROM attempts WHERE id = ?
	`
	row := r.Reader().QueryRowContext(ctx, query, id)
	return scanAttempt(row)
}

// UpdateAttemptState updates pipeline_state, rev, and optional error.
func (r *AttemptRepo) UpdateAttemptState(ctx context.Context, id, state string, errorMsg *string) error {
	query := `UPDATE attempts SET pipeline_state = ?, rev = rev + 1, error = ? WHERE id = ?`
	_, err := r.Writer().ExecContext(ctx, query, state, errorMsg, id)
	if err != nil {
		return fmt.Errorf("updating attempt state: %w", err)
	}
	return nil
}

// UpdateAttemptTranscript sets the transcript, state='transcribed', bumps rev, and records timestamp.
func (r *AttemptRepo) UpdateAttemptTranscript(ctx context.Context, id, transcript, asrMeta, speechMeta string, nowMS int64) error {
	query := `
		UPDATE attempts
		SET transcript = ?, asr_meta = ?, speech_meta = ?, pipeline_state = 'transcribed',
		    transcribed_at = ?, rev = rev + 1
		WHERE id = ?
	`
	_, err := r.Writer().ExecContext(ctx, query, transcript, asrMeta, speechMeta, nowMS, id)
	if err != nil {
		return fmt.Errorf("updating attempt transcript: %w", err)
	}
	return nil
}

// AddTake records a new audio take for an attempt and increments attempt take count.
func (r *AttemptRepo) AddTake(ctx context.Context, take *AttemptTake) error {
	queryTake := `
		INSERT INTO attempt_takes (
			attempt_id, take_no, audio_path, audio_bytes, duration_ms, transcript, asr_meta, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`
	queryBump := `UPDATE attempts SET takes = takes + 1, final_take = ? WHERE id = ?`

	if r.Tx() != nil {
		_, err := r.Tx().ExecContext(ctx, queryTake,
			take.AttemptID, take.TakeNo, take.AudioPath, take.AudioBytes,
			take.DurationMS, take.Transcript, take.ASRMeta, take.CreatedAt,
		)
		if err != nil {
			return err
		}
		_, err = r.Tx().ExecContext(ctx, queryBump, take.TakeNo, take.AttemptID)
		return err
	}

	return r.DB().WriteTx(ctx, func(sqlTx *sql.Tx) error {
		tx := db.Bind(sqlTx)
		_, err := tx.ExecContext(ctx, queryTake,
			take.AttemptID, take.TakeNo, take.AudioPath, take.AudioBytes,
			take.DurationMS, take.Transcript, take.ASRMeta, take.CreatedAt,
		)
		if err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, queryBump, take.TakeNo, take.AttemptID)
		return err
	})
}

// GetTakesByAttemptID returns all recorded audio takes for an attempt ordered by take number.
func (r *AttemptRepo) GetTakesByAttemptID(ctx context.Context, attemptID string) ([]AttemptTake, error) {
	query := `
		SELECT attempt_id, take_no, audio_path, audio_bytes, duration_ms, transcript, asr_meta, created_at
		FROM attempt_takes WHERE attempt_id = ? ORDER BY take_no ASC
	`
	rows, err := r.Reader().QueryContext(ctx, query, attemptID)
	if err != nil {
		return nil, fmt.Errorf("querying attempt takes: %w", err)
	}
	defer rows.Close()

	var takes []AttemptTake
	for rows.Next() {
		var t AttemptTake
		var path, trans, asr sql.NullString
		var bytes, dur sql.NullInt64
		err := rows.Scan(
			&t.AttemptID, &t.TakeNo, &path, &bytes, &dur, &trans, &asr, &t.CreatedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scanning attempt take: %w", err)
		}
		if path.Valid {
			t.AudioPath = &path.String
		}
		if bytes.Valid {
			b := int(bytes.Int64)
			t.AudioBytes = &b
		}
		if dur.Valid {
			d := int(dur.Int64)
			t.DurationMS = &d
		}
		if trans.Valid {
			t.Transcript = &trans.String
		}
		if asr.Valid {
			t.ASRMeta = &asr.String
		}
		takes = append(takes, t)
	}
	return takes, rows.Err()
}

// SaveConfidenceRecord inserts or updates a confidence rating for an attempt.
func (r *AttemptRepo) SaveConfidenceRecord(ctx context.Context, cr *ConfidenceRecord) error {
	query := `
		INSERT INTO confidence_records (attempt_id, value, phase, recorded_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(attempt_id) DO UPDATE SET
			value = excluded.value,
			phase = excluded.phase,
			recorded_at = excluded.recorded_at
	`
	_, err := r.Writer().ExecContext(ctx, query, cr.AttemptID, cr.Value, cr.Phase, cr.RecordedAt)
	if err != nil {
		return fmt.Errorf("saving confidence record: %w", err)
	}
	return nil
}

// GetConfidenceRecord retrieves confidence information for an attempt.
func (r *AttemptRepo) GetConfidenceRecord(ctx context.Context, attemptID string) (*ConfidenceRecord, error) {
	query := `SELECT attempt_id, value, phase, recorded_at FROM confidence_records WHERE attempt_id = ?`
	row := r.Reader().QueryRowContext(ctx, query, attemptID)
	var cr ConfidenceRecord
	err := row.Scan(&cr.AttemptID, &cr.Value, &cr.Phase, &cr.RecordedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("getting confidence record: %w", err)
	}
	return &cr, nil
}

func scanAttempt(row *sql.Row) (*Attempt, error) {
	var a Attempt
	var finalTake sql.NullInt64
	var transcript, asrMeta, speechMeta, errStr, idemKey sql.NullString
	var submittedAt, transcribedAt, evaluatedAt sql.NullInt64

	err := row.Scan(
		&a.ID, &a.VaultID, &a.ConceptID, &a.QuestionVersionID, &a.NoteID,
		&a.InputMode, &a.FeedbackMode, &a.PipelineState, &a.Rev,
		&a.Takes, &finalTake, &transcript, &asrMeta, &speechMeta,
		&errStr, &idemKey, &a.CreatedAt, &submittedAt, &transcribedAt, &evaluatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("scanning attempt: %w", err)
	}
	if finalTake.Valid {
		ft := int(finalTake.Int64)
		a.FinalTake = &ft
	}
	if transcript.Valid {
		a.Transcript = &transcript.String
	}
	if asrMeta.Valid {
		a.ASRMeta = &asrMeta.String
	}
	if speechMeta.Valid {
		a.SpeechMeta = &speechMeta.String
	}
	if errStr.Valid {
		a.Error = &errStr.String
	}
	if idemKey.Valid {
		a.IdempotencyKey = &idemKey.String
	}
	if submittedAt.Valid {
		a.SubmittedAt = &submittedAt.Int64
	}
	if transcribedAt.Valid {
		a.TranscribedAt = &transcribedAt.Int64
	}
	if evaluatedAt.Valid {
		a.EvaluatedAt = &evaluatedAt.Int64
	}
	return &a, nil
}

// EvaluationJobState reads the job associated with the accepted audio revision.
// The exact deduplication key avoids scanning payloads or exposing another job.
func (r *AttemptRepo) EvaluationJobState(ctx context.Context, id string, submittedRev int) (state, blocked string, err error) {
	err = r.Reader().QueryRowContext(ctx, `SELECT status, blocked_reason FROM jobs WHERE kind='evaluate_attempt' AND dedupe_key=? ORDER BY created_at DESC, id DESC LIMIT 1`, fmt.Sprintf("eval:%s:%d", id, submittedRev)).Scan(&state, &blocked)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", nil
	}
	return
}
