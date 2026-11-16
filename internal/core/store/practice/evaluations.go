package practice

import (
	"context"

	"github.com/aleemkin/reka/internal/core/store/db"
)

// EvaluationRepo provides data access for evaluation and concept result entities.
type EvaluationRepo struct {
	db.Handle
}

// NewEvaluationRepo creates a new EvaluationRepo.
func NewEvaluationRepo(database db.Database) *EvaluationRepo {
	return &EvaluationRepo{Handle: db.NewHandle(database)}
}

// WithTx returns an EvaluationRepo operating within an active transaction.
func (r *EvaluationRepo) WithTx(tx db.DBTX) *EvaluationRepo {
	return &EvaluationRepo{Handle: r.Handle.WithTx(tx)}
}

func (r *EvaluationRepo) InsertEvaluation(ctx context.Context, evaluation *Evaluation) error {
	if evaluation.GenerationMetadata == "" {
		evaluation.GenerationMetadata = "{}"
	}
	if err := r.Query(ctx).Table("evaluations").Create(evaluation).Error; err != nil {
		return err
	}
	return r.Query(ctx).Exec("SELECT pg_notify('reka_attempts', ?)", evaluation.AttemptID).Error
}
func (r *EvaluationRepo) GetCurrentEvaluationByAttemptID(ctx context.Context, id string) (*Evaluation, error) {
	return db.Optional[Evaluation](r.Query(ctx).Table("evaluations").Where("attempt_id = ? AND is_current=1", id))
}
func (r *EvaluationRepo) InsertConceptResult(ctx context.Context, result *ConceptResult) error {
	return r.Query(ctx).Table("concept_results").Create(result).Error
}
func (r *EvaluationRepo) GetEvaluationAttemptID(ctx context.Context, id string) (string, error) {
	var ids []string
	err := r.Query(ctx).Table("evaluations").Where("id = ?", id).Limit(1).Pluck("attempt_id", &ids).Error
	if len(ids) == 0 {
		return "", err
	}
	return ids[0], err
}
