package cognitive

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/aleemkin/reka/internal/core/domain/model"
)

// GetSchedule retrieves the current FSRS schedule for a concept.
func (r *ConceptRepo) GetSchedule(ctx context.Context, conceptID string) (*ConceptSchedule, error) {
	query := `
		SELECT concept_id, stability, difficulty, due_at, last_reviewed_at,
		       reps, lapses, state, active_misconception, misconception_clear_streak, updated_at
		FROM concept_schedule WHERE concept_id = ?
	`
	row := r.Reader().QueryRowContext(ctx, query, conceptID)
	var cs ConceptSchedule
	var lastRev sql.NullInt64
	var activeMiscon int
	err := row.Scan(
		&cs.ConceptID, &cs.Stability, &cs.Difficulty, &cs.DueAt, &lastRev,
		&cs.Reps, &cs.Lapses, &cs.State, &activeMiscon, &cs.MisconceptionClearStreak, &cs.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get concept schedule: %w", err)
	}
	if lastRev.Valid {
		cs.LastReviewedAt = &lastRev.Int64
	}
	cs.ActiveMisconception = (activeMiscon == 1)
	return &cs, nil
}

// UpsertSchedule updates or inserts the FSRS schedule for a concept.
func (r *ConceptRepo) UpsertSchedule(ctx context.Context, cs *ConceptSchedule) error {
	query := `
		INSERT INTO concept_schedule (
			concept_id, stability, difficulty, due_at, last_reviewed_at,
			reps, lapses, state, active_misconception, misconception_clear_streak, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(concept_id) DO UPDATE SET
			stability = excluded.stability,
			difficulty = excluded.difficulty,
			due_at = excluded.due_at,
			last_reviewed_at = excluded.last_reviewed_at,
			reps = excluded.reps,
			lapses = excluded.lapses,
			state = excluded.state,
			active_misconception = excluded.active_misconception,
			misconception_clear_streak = excluded.misconception_clear_streak,
			updated_at = excluded.updated_at
	`
	miscon := 0
	if cs.ActiveMisconception {
		miscon = 1
	}
	_, err := r.Writer().ExecContext(ctx, query,
		cs.ConceptID, cs.Stability, cs.Difficulty, cs.DueAt, cs.LastReviewedAt,
		cs.Reps, cs.Lapses, cs.State, miscon, cs.MisconceptionClearStreak, cs.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("failed to upsert concept schedule: %w", err)
	}
	return nil
}

// RecomputeKnowledgeState updates a note's knowledge_state based on its concepts and schedules.
// Rules:
// - unseen: no concept introduced (reps == 0 for all)
// - learning: some not introduced OR mean stability < 7 d
// - familiar: all introduced, mean S >= 7 d
// - mastered: all S >= 60 d and no active misconception
func (r *ConceptRepo) RecomputeKnowledgeState(ctx context.Context, noteID string, now int64) (model.KnowledgeState, error) {
	query := `
		SELECT cs.stability, cs.reps, cs.active_misconception
		FROM concepts c
		JOIN concept_schedule cs ON cs.concept_id = c.id
		WHERE c.note_id = ? AND c.status = 'active'
	`
	rows, err := r.Reader().QueryContext(ctx, query, noteID)
	if err != nil {
		return model.KnowledgeUnseen, fmt.Errorf("querying schedules: %w", err)
	}
	defer rows.Close()

	var totalS float64
	var count int
	allIntroduced := true
	anyIntroduced := false
	allMastered := true

	for rows.Next() {
		var s float64
		var reps, miscon int
		if err := rows.Scan(&s, &reps, &miscon); err != nil {
			return model.KnowledgeUnseen, fmt.Errorf("scanning schedule: %w", err)
		}
		count++
		totalS += s
		if reps > 0 {
			anyIntroduced = true
		} else {
			allIntroduced = false
		}
		if s < 60 || miscon == 1 {
			allMastered = false
		}
	}
	if err := rows.Err(); err != nil {
		return model.KnowledgeUnseen, fmt.Errorf("rows error: %w", err)
	}

	var state model.KnowledgeState
	if count == 0 || !anyIntroduced {
		state = model.KnowledgeUnseen
	} else if allIntroduced && allMastered {
		state = model.KnowledgeMastered
	} else {
		meanS := totalS / float64(count)
		if allIntroduced && meanS >= 7.0 {
			state = model.KnowledgeFamiliar
		} else {
			state = model.KnowledgeLearning
		}
	}

	updateQ := `UPDATE notes SET knowledge_state = ?, updated_at = ? WHERE id = ?`
	if _, err := r.Writer().ExecContext(ctx, updateQ, string(state), now, noteID); err != nil {
		return state, fmt.Errorf("updating note knowledge state: %w", err)
	}
	return state, nil
}
