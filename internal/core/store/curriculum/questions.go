package curriculum

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/aleemkin/reka/internal/core/store/base"
	"github.com/aleemkin/reka/internal/core/store/db"
)

// QuestionRepo provides data access for questions and their versions.
type QuestionRepo struct {
	base.DBTXBase
}

// NewQuestionRepo creates a new QuestionRepo.
func NewQuestionRepo(db db.Database) *QuestionRepo {
	return &QuestionRepo{DBTXBase: base.NewDBTXBase(db)}
}

// WithTx returns a QuestionRepo operating within an active transaction.
func (repository *QuestionRepo) WithTx(tx db.DBTX) *QuestionRepo {
	return &QuestionRepo{DBTXBase: base.NewTxDBTXBase(repository.DB(), tx)}
}

// InsertQuestion inserts a new question entity.
func (repository *QuestionRepo) InsertQuestion(ctx context.Context, question *Question) error {
	query := `
		INSERT INTO questions (id, vault_id, primary_concept_id, qtype, status, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`
	_, err := repository.Writer().ExecContext(ctx, query,
		question.ID, question.VaultID, question.PrimaryConceptID, question.QType, question.Status, question.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to insert question: %w", err)
	}
	return nil
}

// GetQuestionByID retrieves a question by its primary ID.
func (repository *QuestionRepo) GetQuestionByID(ctx context.Context, id string) (*Question, error) {
	query := `SELECT id, vault_id, primary_concept_id, qtype, status, created_at FROM questions WHERE id = ?`
	row := repository.Reader().QueryRowContext(ctx, query, id)
	var question Question
	err := row.Scan(&question.ID, &question.VaultID, &question.PrimaryConceptID, &question.QType, &question.Status, &question.CreatedAt)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get question: %w", err)
	}
	return &question, nil
}

// InsertQuestionVersion inserts a version of a question.
func (repository *QuestionRepo) InsertQuestionVersion(ctx context.Context, qv *QuestionVersion) error {
	if qv.GenerationMetadata == "" {
		qv.GenerationMetadata = "{}"
	}
	query := `
		INSERT INTO question_versions (
			id, question_id, version, question_text, expected_answer,
			rubric, concept_version_ids, est_answer_seconds, gen_model, prompt_version,
			times_asked, last_asked_at, created_at, generation_metadata
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err := repository.Writer().ExecContext(ctx, query,
		qv.ID, qv.QuestionID, qv.Version, qv.QuestionText, qv.ExpectedAnswer,
		qv.Rubric, qv.ConceptVersionIDs, qv.EstAnswerSeconds, qv.GenModel, qv.PromptVersion,
		qv.TimesAsked, qv.LastAskedAt, qv.CreatedAt, qv.GenerationMetadata,
	)
	if err != nil {
		return fmt.Errorf("failed to insert question version: %w", err)
	}
	return nil
}

// GetQuestionVersionByID retrieves a question version by its ID.
func (repository *QuestionRepo) GetQuestionVersionByID(ctx context.Context, id string) (*QuestionVersion, error) {
	query := `
		SELECT id, question_id, version, question_text, expected_answer,
		       rubric, concept_version_ids, est_answer_seconds, gen_model, prompt_version,
		       times_asked, last_asked_at, created_at, generation_metadata
		FROM question_versions WHERE id = ?
	`
	row := repository.Reader().QueryRowContext(ctx, query, id)
	var qv QuestionVersion
	var estSeconds sql.NullInt64
	var genModel, promptVer, expAns, rubric, cvIDs sql.NullString
	var lastAsked sql.NullInt64

	err := row.Scan(
		&qv.ID, &qv.QuestionID, &qv.Version, &qv.QuestionText, &expAns,
		&rubric, &cvIDs, &estSeconds, &genModel, &promptVer,
		&qv.TimesAsked, &lastAsked, &qv.CreatedAt, &qv.GenerationMetadata,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get question version: %w", err)
	}
	if expAns.Valid {
		qv.ExpectedAnswer = expAns.String
	}
	if rubric.Valid {
		qv.Rubric = rubric.String
	}
	if cvIDs.Valid {
		qv.ConceptVersionIDs = cvIDs.String
	}
	if estSeconds.Valid {
		sec := int(estSeconds.Int64)
		qv.EstAnswerSeconds = &sec
	}
	if genModel.Valid {
		qv.GenModel = &genModel.String
	}
	if promptVer.Valid {
		qv.PromptVersion = &promptVer.String
	}
	if lastAsked.Valid {
		qv.LastAskedAt = &lastAsked.Int64
	}
	return &qv, nil
}

// LinkQuestionConcept links a question version to a tested concept version.
func (repository *QuestionRepo) LinkQuestionConcept(ctx context.Context, qvID, conceptID, cvID string) error {
	query := `
		INSERT INTO question_version_concepts (question_version_id, concept_id, concept_version_id)
		VALUES (?, ?, ?) ON CONFLICT DO NOTHING
	`
	_, err := repository.Writer().ExecContext(ctx, query, qvID, conceptID, cvID)
	if err != nil {
		return fmt.Errorf("failed to link question concept: %w", err)
	}
	return nil
}

// LinkQuestionVersionConcept links a question version to a tested concept via struct.
func (repository *QuestionRepo) LinkQuestionVersionConcept(ctx context.Context, qvc *QuestionVersionConcept) error {
	return repository.LinkQuestionConcept(ctx, qvc.QuestionVersionID, qvc.ConceptID, qvc.ConceptVersionID)
}

// GetActiveQuestionVersionByConceptID returns the best candidate question version for a concept.
func (repository *QuestionRepo) GetActiveQuestionVersionByConceptID(ctx context.Context, conceptID string) (*QuestionVersion, error) {
	query := `
		SELECT qv.id, qv.question_id, qv.version, qv.question_text, qv.expected_answer,
		       qv.rubric, qv.concept_version_ids, qv.est_answer_seconds, qv.gen_model, qv.prompt_version,
		       qv.times_asked, qv.last_asked_at, qv.created_at, qv.generation_metadata
		FROM question_versions qv
		JOIN questions q ON q.id = qv.question_id
		WHERE q.primary_concept_id = ? AND q.status = 'active' AND EXISTS (SELECT 1 FROM question_version_concepts link JOIN concepts co ON co.id=link.concept_id WHERE link.question_version_id=qv.id AND link.concept_id=q.primary_concept_id AND link.concept_version_id=co.current_version_id)
		ORDER BY (qv.times_asked=0) DESC, qv.created_at DESC, qv.id DESC
		LIMIT 1
	`
	row := repository.Reader().QueryRowContext(ctx, query, conceptID)
	var qv QuestionVersion
	var estSeconds sql.NullInt64
	var genModel, promptVer, expAns, rubric, cvIDs sql.NullString
	var lastAsked sql.NullInt64

	err := row.Scan(
		&qv.ID, &qv.QuestionID, &qv.Version, &qv.QuestionText, &expAns,
		&rubric, &cvIDs, &estSeconds, &genModel, &promptVer,
		&qv.TimesAsked, &lastAsked, &qv.CreatedAt, &qv.GenerationMetadata,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get active question version for concept: %w", err)
	}
	if expAns.Valid {
		qv.ExpectedAnswer = expAns.String
	}
	if rubric.Valid {
		qv.Rubric = rubric.String
	}
	if cvIDs.Valid {
		qv.ConceptVersionIDs = cvIDs.String
	}
	if estSeconds.Valid {
		sec := int(estSeconds.Int64)
		qv.EstAnswerSeconds = &sec
	}
	if genModel.Valid {
		qv.GenModel = &genModel.String
	}
	if promptVer.Valid {
		qv.PromptVersion = &promptVer.String
	}
	if lastAsked.Valid {
		qv.LastAskedAt = &lastAsked.Int64
	}
	return &qv, nil
}

// IncrementTimesAsked increments times_asked and updates last_asked_at for a question version.
func (repository *QuestionRepo) IncrementTimesAsked(ctx context.Context, id string, askedAt int64) error {
	query := `UPDATE question_versions SET times_asked = times_asked + 1, last_asked_at = ? WHERE id = ?`
	_, err := repository.Writer().ExecContext(ctx, query, askedAt, id)
	if err != nil {
		return fmt.Errorf("failed to increment times_asked: %w", err)
	}
	return nil
}
