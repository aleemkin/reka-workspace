package cognitive

import (
	"context"

	"github.com/aleemkin/reka/internal/core/store/db"
	"gorm.io/gorm/clause"
)

// ConceptRepo provides data access for concepts, versions, and schedules.
type ConceptRepo struct {
	db.Handle
}

// NewConceptRepo creates a new ConceptRepo.
func NewConceptRepo(database db.Database) *ConceptRepo {
	return &ConceptRepo{Handle: db.NewHandle(database)}
}

// WithTx returns a ConceptRepo operating within an active transaction.
func (r *ConceptRepo) WithTx(tx db.DBTX) *ConceptRepo {
	return &ConceptRepo{Handle: r.Handle.WithTx(tx)}
}

func (r *ConceptRepo) GetConceptsByNoteID(ctx context.Context, note string) ([]ConceptWithVersion, error) {
	var rows []ConceptWithVersion
	err := r.Query(ctx).Table("concepts c").Select(`c.*,
v.id AS version_id,
v.concept_id AS version_concept_id,
v.version AS version_version,
v.title AS version_title,
v.statement AS version_statement,
v.kind AS version_kind,
v.importance AS version_importance,
v.key_terms AS version_key_terms,
v.anchors AS version_anchors,
v.missing_prerequisites AS version_missing_prerequisites,
v.generation_metadata AS version_generation_metadata,
v.change_kind AS version_change_kind,
v.source_revision_id AS version_source_revision_id,
v.created_at AS version_created_at`).Joins("LEFT JOIN concept_versions v ON v.id=c.current_version_id").Where("c.note_id = ?", note).Order("c.position ASC,c.created_at ASC,c.id ASC").Scan(&rows).Error
	for i := range rows {
		if rows[i].Version != nil && rows[i].Version.ID == "" {
			rows[i].Version = nil
		}
	}
	return rows, err
}
func (r *ConceptRepo) GetConceptByID(ctx context.Context, id string) (*Concept, error) {
	return db.Optional[Concept](r.Query(ctx).Table("concepts").Where("id = ?", id))
}
func (r *ConceptRepo) UpsertConcept(ctx context.Context, concept *Concept) error {
	return r.Query(ctx).Table("concepts").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "note_id"}, {Name: "key"}}, DoUpdates: clause.AssignmentColumns([]string{"status", "current_version_id", "position", "updated_at"})}).Create(concept).Error
}
func (r *ConceptRepo) InsertConcept(ctx context.Context, concept *Concept) error {
	return r.Query(ctx).Table("concepts").Create(concept).Error
}
func (r *ConceptRepo) InsertConceptVersion(ctx context.Context, version *ConceptVersion) error {
	if version.GenerationMetadata == "" {
		version.GenerationMetadata = "{}"
	}
	if version.MissingPrerequisites == "" {
		version.MissingPrerequisites = "[]"
	}
	return r.Query(ctx).Table("concept_versions").Create(version).Error
}
func (r *ConceptRepo) GetLatestConceptVersion(ctx context.Context, concept string) (*ConceptVersion, error) {
	return db.Optional[ConceptVersion](r.Query(ctx).Table("concept_versions").Where("concept_id = ?", concept).Order("version DESC"))
}
func (r *ConceptRepo) UpdateConcept(ctx context.Context, concept *Concept) error {
	var version any
	if concept.CurrentVersionID != "" {
		version = concept.CurrentVersionID
	}
	return r.Query(ctx).Table("concepts").Where("id = ?", concept.ID).Updates(map[string]any{"current_version_id": version, "status": concept.Status, "updated_at": concept.UpdatedAt}).Error
}
