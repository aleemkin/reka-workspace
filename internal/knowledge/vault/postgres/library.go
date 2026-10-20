package postgres

import (
	"context"
	"encoding/json"
	"fmt"

	practicedb "github.com/aleemkin/reka/internal/practice/postgres"
)

type LibraryConcept struct {
	ID                   string                     `json:"id"`
	NoteID               string                     `json:"note_id"`
	NoteTitle            string                     `json:"note_title"`
	NotePath             string                     `json:"note_path"`
	Title                string                     `json:"title"`
	Statement            string                     `json:"statement"`
	Kind                 string                     `json:"kind"`
	Importance           string                     `json:"importance"`
	VersionID            string                     `json:"version_id"`
	SourceRevisionID     string                     `json:"source_revision_id"`
	Position             int                        `json:"position"`
	KeyTerms             json.RawMessage            `json:"key_terms" gorm:"serializer:json"`
	Anchors              json.RawMessage            `json:"anchors" gorm:"serializer:json"`
	MissingPrerequisites json.RawMessage            `json:"missing_prerequisites" gorm:"serializer:json"`
	GenerationMetadata   json.RawMessage            `json:"generation_metadata,omitempty" gorm:"serializer:json"`
	Mastered             bool                       `json:"mastered"`
	Schedule             practicedb.ConceptSchedule `json:"schedule" gorm:"embedded;embeddedPrefix:schedule_"`
}

func (r *VaultRepo) ListLibraryConcepts(ctx context.Context, vaultID string, limit int, cursor string) ([]LibraryConcept, string, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}

	out := make([]LibraryConcept, 0, limit)
	err := r.Query(ctx).Table("concepts c").Select(`c.id,c.note_id,n.title AS note_title,n.path AS note_path,v.title,v.statement,v.kind,v.importance,v.id AS version_id,COALESCE(v.source_revision_id,'') AS source_revision_id,c.position,v.key_terms,v.anchors,v.missing_prerequisites,v.generation_metadata,
 COALESCE(s.stability,0) AS schedule_stability,COALESCE(s.difficulty,0) AS schedule_difficulty,COALESCE(s.due_at,0) AS schedule_due_at,s.last_reviewed_at AS schedule_last_reviewed_at,
 COALESCE(s.reps,0) AS schedule_reps,COALESCE(s.lapses,0) AS schedule_lapses,COALESCE(s.state,'new') AS schedule_state,COALESCE(s.active_misconception,0) AS schedule_active_misconception,
 COALESCE(s.misconception_clear_streak,0) AS schedule_misconception_clear_streak,COALESCE(s.updated_at,0) AS schedule_updated_at`).
		Joins("JOIN notes n ON n.id=c.note_id").Joins("JOIN concept_versions v ON v.id=c.current_version_id AND v.concept_id=c.id").Joins("LEFT JOIN concept_schedule s ON s.concept_id=c.id").
		Where("n.vault_id=? AND c.status='active' AND c.id>?", vaultID, cursor).Order("c.id ASC").Limit(limit + 1).Scan(&out).Error
	if err != nil {
		return nil, "", err
	}
	for i := range out {
		c := &out[i]
		if !json.Valid(c.KeyTerms) || !json.Valid(c.Anchors) {
			return nil, "", fmt.Errorf("invalid stored concept metadata for %s", c.ID)
		}
		c.Schedule.ConceptID = c.ID
		c.Mastered = c.Schedule.Reps > 0 && c.Schedule.Stability >= 60 && !c.Schedule.ActiveMisconception
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = out[len(out)-1].ID
	}
	return out, next, nil
}
