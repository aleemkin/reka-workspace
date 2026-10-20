package postgres

import (
	"context"

	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/platform/postgres/db"
	"gorm.io/gorm/clause"
)

type ScheduleRepo struct{ db.Handle }

func NewScheduleRepo(database db.Database) *ScheduleRepo {
	return &ScheduleRepo{Handle: db.NewHandle(database)}
}

func (r *ScheduleRepo) WithTx(tx db.DBTX) *ScheduleRepo {
	return &ScheduleRepo{Handle: r.Handle.WithTx(tx)}
}

type ConceptSchedule struct {
	ConceptID                string  `json:"concept_id"`
	Stability                float64 `json:"stability"`
	Difficulty               float64 `json:"difficulty"`
	DueAt                    int64   `json:"due_at"`
	LastReviewedAt           *int64  `json:"last_reviewed_at"`
	Reps                     int     `json:"reps"`
	Lapses                   int     `json:"lapses"`
	State                    string  `json:"state"`
	ActiveMisconception      bool    `gorm:"serializer:flag" json:"active_misconception"`
	MisconceptionClearStreak int     `json:"misconception_clear_streak"`
	UpdatedAt                int64   `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"updated_at"`
}

func (r *ScheduleRepo) GetSchedule(ctx context.Context, concept string) (*ConceptSchedule, error) {
	return db.Optional[ConceptSchedule](r.Query(ctx).Table("concept_schedule").Where("concept_id = ?", concept))
}
func (r *ScheduleRepo) UpsertSchedule(ctx context.Context, schedule *ConceptSchedule) error {
	return r.Query(ctx).Table("concept_schedule").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "concept_id"}}, DoUpdates: clause.AssignmentColumns([]string{"stability", "difficulty", "due_at", "last_reviewed_at", "reps", "lapses", "state", "active_misconception", "misconception_clear_streak", "updated_at"})}).Create(schedule).Error
}

func (r *ScheduleRepo) RecomputeKnowledgeState(ctx context.Context, noteID string, now int64) (model.KnowledgeState, error) {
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
