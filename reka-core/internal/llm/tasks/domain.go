package tasks

import (
	"github.com/aleemkin/reka-core/internal/domain/evaluation"
	"github.com/aleemkin/reka-core/internal/domain/model"
)

func toDomainRubric(rp RubricPoint) evaluation.RubricPoint {
	return evaluation.RubricPoint{
		ID:         rp.ID,
		Text:       rp.Text,
		Weight:     float64(rp.Weight),
		Required:   rp.Required,
		ConceptKey: rp.ConceptKey,
	}
}
func ToDomainRubrics(points []RubricPoint) []evaluation.RubricPoint {
	domainPoints := make([]evaluation.RubricPoint, len(points))
	for i, p := range points {
		domainPoints[i] = toDomainRubric(p)
	}
	return domainPoints
}
func ToDomainJudge(j *JudgeResponse) evaluation.JudgeOutput {
	if j == nil {
		return evaluation.JudgeOutput{}
	}

	domainPoints := make([]evaluation.PointResult, len(j.Points))
	for i, p := range j.Points {
		domainPoints[i] = evaluation.PointResult{
			ID:       p.ID,
			Verdict:  model.Verdict(p.Verdict),
			Evidence: p.Evidence,
			Note:     p.Note,
		}
	}

	domainContradictions := make([]evaluation.Contradiction, len(j.Contradictions))
	for i, c := range j.Contradictions {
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
		BeyondSource:    j.BeyondSource,
		MisconductTags:  j.MisconceptionTags,
		JudgeConfidence: j.JudgeConfidence,
		FeedbackSpoken:  j.FeedbackSpoken,
		NoAnswer:        j.NoAnswer,
	}
}
