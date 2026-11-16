package cognitive

import (
	"context"

	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/store/db"
	"gorm.io/gorm/clause"
)

func (r *ConceptRepo) GetSchedule(ctx context.Context, concept string) (*ConceptSchedule, error) {
	return db.Optional[ConceptSchedule](r.Query(ctx).Table("concept_schedule").Where("concept_id = ?", concept))
}
func (r *ConceptRepo) UpsertSchedule(ctx context.Context, schedule *ConceptSchedule) error {
	return r.Query(ctx).Table("concept_schedule").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "concept_id"}}, DoUpdates: clause.AssignmentColumns([]string{"stability", "difficulty", "due_at", "last_reviewed_at", "reps", "lapses", "state", "active_misconception", "misconception_clear_streak", "updated_at"})}).Create(schedule).Error
}

// RecomputeKnowledgeState updates a note's knowledge_state based on its concepts and schedules.
// Rules:
// - unseen: no concept introduced (reps == 0 for all)
// - learning: some not introduced OR mean stability < 7 d
// - familiar: all introduced, mean S >= 7 d
// - mastered: all S >= 60 d and no active misconception
func (r *ConceptRepo) RecomputeKnowledgeState(ctx context.Context, noteID string, now int64) (model.KnowledgeState, error) {
	var schedules []ConceptSchedule
	err := r.Query(ctx).Table("concept_schedule s").Select("s.stability,s.reps,s.active_misconception").Joins("JOIN concepts c ON c.id=s.concept_id").Where("c.note_id=? AND c.status='active'", noteID).Scan(&schedules).Error
	if err != nil {
		return model.KnowledgeUnseen, err
	}
	var totalS float64
	var count int
	allIntroduced := true
	anyIntroduced := false
	allMastered := true

	for _, schedule := range schedules {
		count++
		totalS += schedule.Stability
		if schedule.Reps > 0 {
			anyIntroduced = true
		} else {
			allIntroduced = false
		}
		if schedule.Stability < 60 || schedule.ActiveMisconception {
			allMastered = false
		}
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

	err = r.Query(ctx).Table("notes").Where("id=?", noteID).Updates(map[string]any{"knowledge_state": string(state), "updated_at": now}).Error
	return state, err
}
