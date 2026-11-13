package practice

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/aleemkin/reka/internal/core/store/base"
	"github.com/aleemkin/reka/internal/core/store/db"
)

// EvaluationRepo provides data access for evaluation and concept result entities.
type EvaluationRepo struct {
	base.DBTXBase
}

// NewEvaluationRepo creates a new EvaluationRepo.
func NewEvaluationRepo(db db.Database) *EvaluationRepo {
	return &EvaluationRepo{DBTXBase: base.NewDBTXBase(db)}
}

// WithTx returns an EvaluationRepo operating within an active transaction.
func (r *EvaluationRepo) WithTx(tx db.DBTX) *EvaluationRepo {
	return &EvaluationRepo{DBTXBase: base.NewTxDBTXBase(r.DB(), tx)}
}

// InsertEvaluation inserts a new evaluation record.
func (r *EvaluationRepo) InsertEvaluation(ctx context.Context, ev *Evaluation) error {
	if ev.GenerationMetadata == "" {
		ev.GenerationMetadata = "{}"
	}
	query := `
		INSERT INTO evaluations (
			id, attempt_id, version, is_current, overall,
			coverage, rating, rating_source, contradiction_kind,
			misconception_tags, explanation, feedback_spoken, detail,
			needs_review, needs_review_reason, model, prompt_version,
			usage, created_at, generation_metadata
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	isCur := 0
	if ev.IsCurrent {
		isCur = 1
	}
	needsRev := 0
	if ev.NeedsReview {
		needsRev = 1
	}
	_, err := r.Writer().ExecContext(ctx, query,
		ev.ID, ev.AttemptID, ev.Version, isCur, ev.Overall,
		ev.Coverage, ev.Rating, ev.RatingSource, ev.ContradictionKind,
		ev.MisconceptionTags, ev.Explanation, ev.FeedbackSpoken, ev.Detail,
		needsRev, ev.NeedsReviewReason, ev.Model, ev.PromptVersion,
		ev.Usage, ev.CreatedAt, ev.GenerationMetadata,
	)
	if err != nil {
		return fmt.Errorf("inserting evaluation: %w", err)
	}
	_, err = r.Writer().ExecContext(ctx, "SELECT pg_notify('reka_attempts', ?)", ev.AttemptID)
	return err
}

// GetCurrentEvaluationByAttemptID retrieves the active evaluation for an attempt.
func (r *EvaluationRepo) GetCurrentEvaluationByAttemptID(ctx context.Context, attemptID string) (*Evaluation, error) {
	query := `
		SELECT id, attempt_id, version, is_current, overall,
		       coverage, rating, rating_source, contradiction_kind,
		       misconception_tags, explanation, feedback_spoken, detail,
		       needs_review, needs_review_reason, model, prompt_version,
		       usage, created_at, generation_metadata
		FROM evaluations
		WHERE attempt_id = ? AND is_current = 1
		LIMIT 1
	`
	row := r.Reader().QueryRowContext(ctx, query, attemptID)
	var ev Evaluation
	var isCur, needsRev int
	var feedbackSpoken, reason, modelStr, promptVer, usageStr sql.NullString

	err := row.Scan(
		&ev.ID, &ev.AttemptID, &ev.Version, &isCur, &ev.Overall,
		&ev.Coverage, &ev.Rating, &ev.RatingSource, &ev.ContradictionKind,
		&ev.MisconceptionTags, &ev.Explanation, &feedbackSpoken, &ev.Detail,
		&needsRev, &reason, &modelStr, &promptVer,
		&usageStr, &ev.CreatedAt, &ev.GenerationMetadata,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("getting evaluation: %w", err)
	}
	ev.IsCurrent = (isCur == 1)
	ev.NeedsReview = (needsRev == 1)
	if feedbackSpoken.Valid {
		ev.FeedbackSpoken = &feedbackSpoken.String
	}
	if reason.Valid {
		ev.NeedsReviewReason = &reason.String
	}
	if modelStr.Valid {
		ev.Model = &modelStr.String
	}
	if promptVer.Valid {
		ev.PromptVersion = &promptVer.String
	}
	if usageStr.Valid {
		ev.Usage = &usageStr.String
	}
	return &ev, nil
}

// InsertConceptResult inserts a result record for an individual concept in an evaluation.
func (r *EvaluationRepo) InsertConceptResult(ctx context.Context, cr *ConceptResult) error {
	query := `
		INSERT INTO concept_results (
			id, evaluation_id, attempt_id, concept_id, concept_version_id,
			overall, coverage, rating, points_hit, points_missed,
			contradiction_kind, review_log_id
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err := r.Writer().ExecContext(ctx, query,
		cr.ID, cr.EvaluationID, cr.AttemptID, cr.ConceptID, cr.ConceptVersionID,
		cr.Overall, cr.Coverage, cr.Rating, cr.PointsHit, cr.PointsMissed,
		cr.ContradictionKind, cr.ReviewLogID,
	)
	if err != nil {
		return fmt.Errorf("inserting concept result: %w", err)
	}
	return nil
}

func (r *EvaluationRepo) GetEvaluationAttemptID(ctx context.Context, id string) (string, error) {
	var attemptID string
	err := r.Reader().QueryRowContext(ctx, `SELECT attempt_id FROM evaluations WHERE id=?`, id).Scan(&attemptID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return attemptID, err
}
