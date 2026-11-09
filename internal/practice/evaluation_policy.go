package practice

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"time"

	learning "github.com/aleemkin/reka/internal/knowledge/learning/content"
	learningdb "github.com/aleemkin/reka/internal/knowledge/learning/postgres"
	vaultdb "github.com/aleemkin/reka/internal/knowledge/vault/postgres"
	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/practice/fsrs"
	evaluation "github.com/aleemkin/reka/internal/practice/grading"
	"github.com/aleemkin/reka/internal/practice/grading/judge"
	practicedb "github.com/aleemkin/reka/internal/practice/postgres"
)

func prepareDomainRubrics(questionVersion *learningdb.QuestionVersion) ([]learning.RubricPoint, []evaluation.RubricPoint, error) {
	var taskRubrics []learning.RubricPoint
	if err := json.Unmarshal([]byte(questionVersion.Rubric), &taskRubrics); err != nil {
		return nil, nil, fmt.Errorf("invalid question rubric: %w", err)
	}
	domainPoints := make([]evaluation.RubricPoint, len(taskRubrics))
	for i, point := range taskRubrics {
		domainPoints[i] = evaluation.RubricPoint{ID: point.ID, Text: point.Text, Weight: float64(point.Weight), Required: point.Required, ConceptKey: point.ConceptKey}
	}
	return taskRubrics, domainPoints, nil
}

func mapJudgeOutput(judgeResp *judge.Response) evaluation.JudgeOutput {
	if judgeResp == nil {
		return evaluation.JudgeOutput{}
	}
	domainPoints := make([]evaluation.PointResult, len(judgeResp.Points))
	for i, p := range judgeResp.Points {
		domainPoints[i] = evaluation.PointResult{
			ID:       p.ID,
			Verdict:  model.Verdict(p.Verdict),
			Evidence: p.Evidence,
			Note:     p.Note,
		}
	}

	domainContradictions := make([]evaluation.Contradiction, len(judgeResp.Contradictions))
	for i, c := range judgeResp.Contradictions {
		domainContradictions[i] = evaluation.Contradiction{
			Kind:        model.ContradictionKind(c.Kind),
			RubricID:    c.RubricID,
			Quote:       c.Quote,
			Explanation: c.Explanation,
		}
	}

	return evaluation.JudgeOutput{
		Points:          domainPoints,
		Contradictions:  domainContradictions,
		BeyondSource:    judgeResp.BeyondSource,
		MisconductTags:  judgeResp.MisconceptionTags,
		JudgeConfidence: judgeResp.JudgeConfidence,
		FeedbackSpoken:  judgeResp.FeedbackSpoken,
		NoAnswer:        judgeResp.NoAnswer,
	}
}

func buildFSRSScheduler(settings *vaultdb.VaultSettings) *fsrs.Scheduler {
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
	schedule *practicedb.ConceptSchedule,
	nextMemoryState fsrs.Card,
	info fsrs.Info,
	evaluationResult evaluation.EvaluationResult,
	now time.Time,
	nowMS int64,
) *practicedb.ConceptSchedule {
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
	return &practicedb.ConceptSchedule{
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
