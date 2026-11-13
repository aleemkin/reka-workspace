package cognitive

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/aleemkin/reka/internal/core/store/base"
	"github.com/aleemkin/reka/internal/core/store/db"
)

// ConceptRepo provides data access for concepts, versions, and schedules.
type ConceptRepo struct {
	base.DBTXBase
}

// NewConceptRepo creates a new ConceptRepo.
func NewConceptRepo(db db.Database) *ConceptRepo {
	return &ConceptRepo{DBTXBase: base.NewDBTXBase(db)}
}

// WithTx returns a ConceptRepo operating within an active transaction.
func (r *ConceptRepo) WithTx(tx db.DBTX) *ConceptRepo {
	return &ConceptRepo{DBTXBase: base.NewTxDBTXBase(r.DB(), tx)}
}

// GetConceptsByNoteID returns all concepts for a note with their current versions.
func (r *ConceptRepo) GetConceptsByNoteID(ctx context.Context, noteID string) ([]ConceptWithVersion, error) {
	query := `
		SELECT c.id, c.note_id, c.key, c.status, COALESCE(c.current_version_id, ''), c.position, c.created_at, c.updated_at,
		       cv.id, cv.concept_id, cv.version, cv.title, cv.statement, cv.kind, cv.importance,
		       cv.key_terms, cv.anchors, cv.change_kind, COALESCE(cv.source_revision_id, ''), cv.created_at,cv.missing_prerequisites,cv.generation_metadata
		FROM concepts c
		LEFT JOIN concept_versions cv ON c.current_version_id = cv.id
		WHERE c.note_id = ?
		ORDER BY c.position ASC, c.created_at ASC, c.id ASC
	`
	rows, err := r.Reader().QueryContext(ctx, query, noteID)
	if err != nil {
		return nil, fmt.Errorf("failed to query concepts: %w", err)
	}
	defer rows.Close()

	var result []ConceptWithVersion
	for rows.Next() {
		var item ConceptWithVersion
		var cvID, cvConceptID, cvTitle, cvStatement, cvKind, cvImportance, cvKeyTerms, cvAnchors, cvChangeKind, cvSrc, cvPrerequisites, cvGeneration sql.NullString
		var cvVersion, cvCreatedAt sql.NullInt64

		err := rows.Scan(
			&item.Concept.ID, &item.Concept.NoteID, &item.Concept.Key, &item.Concept.Status,
			&item.Concept.CurrentVersionID, &item.Concept.Position, &item.Concept.CreatedAt, &item.Concept.UpdatedAt,
			&cvID, &cvConceptID, &cvVersion, &cvTitle, &cvStatement, &cvKind, &cvImportance,
			&cvKeyTerms, &cvAnchors, &cvChangeKind, &cvSrc, &cvCreatedAt, &cvPrerequisites, &cvGeneration,
		)
		if err != nil {
			return nil, fmt.Errorf("failed to scan concept: %w", err)
		}
		if cvID.Valid {
			item.Version = &ConceptVersion{
				ID:                   cvID.String,
				MissingPrerequisites: cvPrerequisites.String,
				GenerationMetadata:   cvGeneration.String,
				ConceptID:            cvConceptID.String,
				Version:              int(cvVersion.Int64),
				Title:                cvTitle.String,
				Statement:            cvStatement.String,
				Kind:                 cvKind.String,
				Importance:           cvImportance.String,
				KeyTerms:             cvKeyTerms.String,
				Anchors:              cvAnchors.String,
				ChangeKind:           cvChangeKind.String,
				SourceRevisionID:     cvSrc.String,
				CreatedAt:            cvCreatedAt.Int64,
			}
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

// GetConceptByID retrieves a concept by its primary ID.
func (r *ConceptRepo) GetConceptByID(ctx context.Context, id string) (*Concept, error) {
	query := `SELECT id, note_id, key, status, COALESCE(current_version_id, ''), position, created_at, updated_at FROM concepts WHERE id = ?`
	row := r.Reader().QueryRowContext(ctx, query, id)
	var c Concept
	if err := row.Scan(&c.ID, &c.NoteID, &c.Key, &c.Status, &c.CurrentVersionID, &c.Position, &c.CreatedAt, &c.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get concept: %w", err)
	}
	return &c, nil
}

// UpsertConcept inserts or updates a concept.
func (r *ConceptRepo) UpsertConcept(ctx context.Context, c *Concept) error {
	query := `
		INSERT INTO concepts (id, note_id, key, status, current_version_id, position, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(note_id, key) DO UPDATE SET
			status = excluded.status,
			current_version_id = excluded.current_version_id,
			position = excluded.position,
			updated_at = excluded.updated_at
	`
	var curVer *string
	if c.CurrentVersionID != "" {
		curVer = &c.CurrentVersionID
	}
	_, err := r.Writer().ExecContext(ctx, query,
		c.ID, c.NoteID, c.Key, c.Status, curVer, c.Position, c.CreatedAt, c.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to upsert concept: %w", err)
	}
	return nil
}

// InsertConcept inserts a new concept record.
func (r *ConceptRepo) InsertConcept(ctx context.Context, c *Concept) error {
	query := `
		INSERT INTO concepts (id, note_id, key, status, current_version_id, position, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
	`
	var curVer *string
	if c.CurrentVersionID != "" {
		curVer = &c.CurrentVersionID
	}
	_, err := r.Writer().ExecContext(ctx, query,
		c.ID, c.NoteID, c.Key, c.Status, curVer, c.Position, c.CreatedAt, c.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to insert concept: %w", err)
	}
	return nil
}

// InsertConceptVersion inserts an immutable concept version snapshot.
func (r *ConceptRepo) InsertConceptVersion(ctx context.Context, cv *ConceptVersion) error {
	query := `
		INSERT INTO concept_versions (
			id, concept_id, version, title, statement, kind, importance,
			key_terms, anchors, change_kind, source_revision_id, created_at, missing_prerequisites, generation_metadata
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	if cv.GenerationMetadata == "" {
		cv.GenerationMetadata = "{}"
	}
	if cv.MissingPrerequisites == "" {
		cv.MissingPrerequisites = "[]"
	}
	var srcRev *string
	if cv.SourceRevisionID != "" {
		srcRev = &cv.SourceRevisionID
	}
	_, err := r.Writer().ExecContext(ctx, query,
		cv.ID, cv.ConceptID, cv.Version, cv.Title, cv.Statement, cv.Kind, cv.Importance,
		cv.KeyTerms, cv.Anchors, cv.ChangeKind, srcRev, cv.CreatedAt, cv.MissingPrerequisites, cv.GenerationMetadata,
	)
	if err != nil {
		return fmt.Errorf("failed to insert concept version: %w", err)
	}
	return nil
}

// GetLatestConceptVersion returns the latest version for a concept.
func (r *ConceptRepo) GetLatestConceptVersion(ctx context.Context, conceptID string) (*ConceptVersion, error) {
	query := `
		SELECT id, concept_id, version, title, statement, kind, importance,
		       key_terms, anchors, change_kind, COALESCE(source_revision_id, ''), created_at, missing_prerequisites, generation_metadata
		FROM concept_versions
		WHERE concept_id = ?
		ORDER BY version DESC
		LIMIT 1
	`
	row := r.Reader().QueryRowContext(ctx, query, conceptID)
	var cv ConceptVersion
	err := row.Scan(
		&cv.ID, &cv.ConceptID, &cv.Version, &cv.Title, &cv.Statement, &cv.Kind, &cv.Importance,
		&cv.KeyTerms, &cv.Anchors, &cv.ChangeKind, &cv.SourceRevisionID, &cv.CreatedAt, &cv.MissingPrerequisites, &cv.GenerationMetadata,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get latest concept version: %w", err)
	}
	return &cv, nil
}

// UpdateConcept updates a concept's status, current version reference, and modification timestamp.
func (r *ConceptRepo) UpdateConcept(ctx context.Context, c *Concept) error {
	query := `UPDATE concepts SET current_version_id = ?, status = ?, updated_at = ? WHERE id = ?`
	var curVer *string
	if c.CurrentVersionID != "" {
		curVer = &c.CurrentVersionID
	}
	_, err := r.Writer().ExecContext(ctx, query, curVer, c.Status, c.UpdatedAt, c.ID)
	if err != nil {
		return fmt.Errorf("failed to update concept: %w", err)
	}
	return nil
}
