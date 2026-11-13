package cognitive

import (
	"context"
	"encoding/json"
	"fmt"
)

// LibraryConcept is the current public definition and learning analysis of a concept.
// It deliberately excludes prompts, grading rubrics and historical versions.
type LibraryConcept struct {
	MissingPrerequisites json.RawMessage `json:"missing_prerequisites"`
	GenerationMetadata   json.RawMessage `json:"generation_metadata"`
	Mastered             bool            `json:"mastered"`
	ID                   string          `json:"id"`
	NoteID               string          `json:"note_id"`
	NoteTitle            string          `json:"note_title"`
	NotePath             string          `json:"note_path"`
	Title                string          `json:"title"`
	Statement            string          `json:"statement"`
	Kind                 string          `json:"kind"`
	Importance           string          `json:"importance"`
	VersionID            string          `json:"version_id"`
	SourceRevisionID     string          `json:"source_revision_id"`
	Position             int             `json:"position"`
	KeyTerms             json.RawMessage `json:"key_terms"`
	Anchors              json.RawMessage `json:"anchors"`
	Schedule             ConceptSchedule `json:"schedule"`
}

func (r *ConceptRepo) ListLibraryConcepts(ctx context.Context, vaultID string, limit int, cursor string) ([]LibraryConcept, string, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
	rows, err := r.Reader().QueryContext(ctx, `SELECT c.id,c.note_id,n.title,n.path,v.title,v.statement,v.kind,v.importance,v.id,COALESCE(v.source_revision_id,''),c.position,v.key_terms,v.anchors,v.missing_prerequisites,v.generation_metadata,
 COALESCE(s.stability,0),COALESCE(s.difficulty,0),COALESCE(s.due_at,0),s.last_reviewed_at,COALESCE(s.reps,0),COALESCE(s.lapses,0),COALESCE(s.state,'new'),COALESCE(s.active_misconception,0),COALESCE(s.misconception_clear_streak,0),COALESCE(s.updated_at,0)
 FROM concepts c JOIN notes n ON n.id=c.note_id JOIN concept_versions v ON v.id=c.current_version_id AND v.concept_id=c.id LEFT JOIN concept_schedule s ON s.concept_id=c.id
 WHERE n.vault_id=? AND c.status='active' AND c.id>? ORDER BY c.id LIMIT ?`, vaultID, cursor, limit+1)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	out := make([]LibraryConcept, 0, limit)
	for rows.Next() {
		var c LibraryConcept
		var terms, anchors, prerequisites, metadata string
		var misconception int
		s := &c.Schedule
		if err = rows.Scan(&c.ID, &c.NoteID, &c.NoteTitle, &c.NotePath, &c.Title, &c.Statement, &c.Kind, &c.Importance, &c.VersionID, &c.SourceRevisionID, &c.Position, &terms, &anchors, &prerequisites, &metadata, &s.Stability, &s.Difficulty, &s.DueAt, &s.LastReviewedAt, &s.Reps, &s.Lapses, &s.State, &misconception, &s.MisconceptionClearStreak, &s.UpdatedAt); err != nil {
			return nil, "", err
		}
		if !json.Valid([]byte(terms)) || !json.Valid([]byte(anchors)) {
			return nil, "", fmt.Errorf("invalid stored concept metadata for %s", c.ID)
		}
		c.KeyTerms = json.RawMessage(terms)
		c.Anchors = json.RawMessage(anchors)
		c.MissingPrerequisites = json.RawMessage(prerequisites)
		c.GenerationMetadata = json.RawMessage(metadata)
		c.Mastered = s.Reps > 0 && s.Stability >= 60 && misconception == 0
		s.ConceptID = c.ID
		s.ActiveMisconception = misconception != 0
		out = append(out, c)
	}
	if err = rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = out[len(out)-1].ID
	}
	return out, next, nil
}
