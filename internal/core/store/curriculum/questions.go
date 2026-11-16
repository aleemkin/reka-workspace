package curriculum

import (
	"context"

	"github.com/aleemkin/reka/internal/core/store/db"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// QuestionRepo provides data access for questions and their versions.
type QuestionRepo struct {
	db.Handle
}

// NewQuestionRepo creates a new QuestionRepo.
func NewQuestionRepo(database db.Database) *QuestionRepo {
	return &QuestionRepo{Handle: db.NewHandle(database)}
}

// WithTx returns a QuestionRepo operating within an active transaction.
func (repository *QuestionRepo) WithTx(tx db.DBTX) *QuestionRepo {
	return &QuestionRepo{Handle: repository.Handle.WithTx(tx)}
}

func (r *QuestionRepo) InsertQuestion(ctx context.Context, question *Question) error {
	return r.Query(ctx).Table("questions").Create(question).Error
}
func (r *QuestionRepo) GetQuestionByID(ctx context.Context, id string) (*Question, error) {
	return db.Optional[Question](r.Query(ctx).Table("questions").Where("id = ?", id))
}
func (r *QuestionRepo) InsertQuestionVersion(ctx context.Context, version *QuestionVersion) error {
	if version.GenerationMetadata == "" {
		version.GenerationMetadata = "{}"
	}
	return r.Query(ctx).Table("question_versions").Create(version).Error
}
func (r *QuestionRepo) GetQuestionVersionByID(ctx context.Context, id string) (*QuestionVersion, error) {
	return db.Optional[QuestionVersion](r.Query(ctx).Table("question_versions").Where("id = ?", id))
}
func (r *QuestionRepo) LinkQuestionVersionConcept(ctx context.Context, link *QuestionVersionConcept) error {
	return r.Query(ctx).Table("question_version_concepts").Clauses(clause.OnConflict{DoNothing: true}).Create(link).Error
}
func (r *QuestionRepo) LinkQuestionConcept(ctx context.Context, questionVersionID, conceptID, versionID string) error {
	return r.LinkQuestionVersionConcept(ctx, &QuestionVersionConcept{
		QuestionVersionID: questionVersionID,
		ConceptID:         conceptID,
		ConceptVersionID:  versionID,
	})
}
func (r *QuestionRepo) GetActiveQuestionVersionByConceptID(ctx context.Context, concept string) (*QuestionVersion, error) {
	return db.Optional[QuestionVersion](r.Query(ctx).Table("question_versions qv").Select("qv.*").Joins("JOIN questions q ON q.id=qv.question_id").Where(`q.primary_concept_id=? AND q.status='active' AND EXISTS(SELECT 1 FROM question_version_concepts link JOIN concepts co ON co.id=link.concept_id WHERE link.question_version_id=qv.id AND link.concept_id=q.primary_concept_id AND link.concept_version_id=co.current_version_id)`, concept).Order("(qv.times_asked=0) DESC, qv.created_at DESC, qv.id DESC"))
}
func (r *QuestionRepo) IncrementTimesAsked(ctx context.Context, id string, now int64) error {
	return r.Query(ctx).Table("question_versions").Where("id = ?", id).Updates(map[string]any{"times_asked": gorm.Expr("times_asked+1"), "last_asked_at": now}).Error
}
