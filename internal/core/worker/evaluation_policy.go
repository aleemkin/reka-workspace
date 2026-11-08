package worker

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"time"

	"github.com/aleemkin/reka/internal/core/domain/evaluation"
	"github.com/aleemkin/reka/internal/core/domain/fsrs"
	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/llm/tasks"
	"github.com/aleemkin/reka/internal/core/store/cognitive"
	"github.com/aleemkin/reka/internal/core/store/curriculum"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
)

func prepareDomainRubrics(questionVersion *curriculum.QuestionVersion) ([]tasks.RubricPoint, []evaluation.RubricPoint, error) {
	var taskRubrics []tasks.RubricPoint
	if err := json.Unmarshal([]byte(questionVersion.Rubric), &taskRubrics); err != nil {
		return nil, nil, fmt.Errorf("invalid question rubric: %w", err)
	}
	return taskRubrics, tasks.ToDomainRubrics(taskRubrics), nil
}

func mapJudgeOutput(judgeResp *tasks.JudgeResponse) evaluation.JudgeOutput {
	if judgeResp == nil {
		return evaluation.JudgeOutput{}
	}
	return tasks.ToDomainJudge(judgeResp)
}

func buildFSRSScheduler(settings *knowledge.VaultSettings) *fsrs.Scheduler {
	params := fsrs.DefaultFSRS6()
	if settings.FsrsVersion == "fsrs5" {
		params = fsrs.DefaultFSRS5()
	}
	return &fsrs.Scheduler{
		P:                params,
		DesiredRetention: settings.DesiredRetention,
		MaxIntervalDays:  float64(settings.MaxIntervalDays),
		RelearnDelay:     time.Duration(settings.RelearnDelayMin) * time.Minute,
		Fuzz:             false,
	}
}

func hashSeed(attemptID, conceptID string) uint64 {
	h := sha256.Sum256([]byte(attemptID + ":" + conceptID))
	return binary.BigEndian.Uint64(h[:8])
}

func computeScheduleUpdate(
	schedule *cognitive.ConceptSchedule,
	nextMemoryState fsrs.Card,
	info fsrs.Info,
	evaluationResult evaluation.EvaluationResult,
	now time.Time,
	nowMS int64,
) *cognitive.ConceptSchedule {
	activeMiscon := schedule.ActiveMisconception
	clearStreak := schedule.MisconceptionClearStreak

	hasMiscon := evaluationResult.ContradictionKind != model.ContradictionNone
	for _, tag := range evaluationResult.MisconductTags {
		if tag == "overconfident_error" {
			hasMiscon = true
			break
		}
	}

	if evaluationResult.Overall == model.OverallCorrect {
		clearStreak++
		if clearStreak >= 2 {
			activeMiscon = false
			clearStreak = 0
		}
	} else {
		clearStreak = 0
		if hasMiscon {
			activeMiscon = true
		}
	}

	dueAtMS := now.Add(time.Duration(info.Interval*24) * time.Hour).UnixMilli()
	return &cognitive.ConceptSchedule{
		ConceptID:                schedule.ConceptID,
		Stability:                nextMemoryState.Stability,
		Difficulty:               nextMemoryState.Difficulty,
		DueAt:                    dueAtMS,
		LastReviewedAt:           &nowMS,
		Reps:                     nextMemoryState.Reps,
		Lapses:                   nextMemoryState.Lapses,
		State:                    string(nextMemoryState.State),
		ActiveMisconception:      activeMiscon,
		MisconceptionClearStreak: clearStreak,
		UpdatedAt:                nowMS,
	}
}
