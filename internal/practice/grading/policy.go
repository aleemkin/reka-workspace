// Package evaluation implements the deterministic evaluation policy mapping LLM verdicts and evidence to FSRS ratings.
package grading

import (
	"strings"

	"github.com/aleemkin/reka/internal/model"
)

// Apply evaluates a learner's attempt against a rubric and judge output using strict policy rules.
// It verifies evidence quotations, checks for source/self contradictions, computes weighted coverage,
// and maps the final performance to an FSRS rating (Again, Hard, Good, Easy).
func Apply(
	rubric []RubricPoint,
	judge JudgeOutput,
	transcript string,
	speechMS int,
	confidence model.Confidence,
	cfg PolicyConfig,
) EvaluationResult {
	rubricByID := make(map[string]*RubricPoint, len(rubric))
	for i := range rubric {
		rubricByID[rubric[i].ID] = &rubric[i]
	}

	// Silence, speech under 400ms, or explicit no-answer fallback
	if (speechMS >= 0 && speechMS < 400) || (judge.NoAnswer && countEvidence(judge.Points) == 0) {
		return EvaluationResult{
			Overall:           model.OverallNoAnswer,
			Coverage:          0,
			Rating:            model.Again,
			RatingSource:      model.RatingPolicy,
			ContradictionKind: model.ContradictionNone,
			MisconductTags:    judge.MisconductTags,
			FeedbackSpoken:    judge.FeedbackSpoken,
		}
	}

	normTranscript := strings.ToLower(strings.TrimSpace(transcript))
	points := make([]PointResult, len(judge.Points))
	copy(points, judge.Points)
	var needsReview bool
	var needsReviewReason string

	// Verify that evidence quoted by the judge actually appears in the speech transcript
	for i, p := range points {
		if (p.Verdict == model.VerdictHit || p.Verdict == model.VerdictPartial) && p.Evidence != "" {
			if !ValidateEvidence(p.Evidence, normTranscript, 0.85) {
				points[i].Verdict = model.VerdictMiss
				needsReview = true
				needsReviewReason = "evidence_not_found_in_transcript"
			}
		}
	}

	// Filter and validate detected contradictions
	var validContradictions []Contradiction
	for _, c := range judge.Contradictions {
		if c.Quote == "" || ValidateEvidence(c.Quote, normTranscript, 0.85) {
			validContradictions = append(validContradictions, c)
		}
	}

	// Calculate weighted rubric coverage (Hit = 1.0 credit, Partial = 0.5 credit)
	totalWeight := 0.0
	weightedCredit := 0.0
	for _, p := range points {
		rp, ok := rubricByID[p.ID]
		if !ok {
			continue
		}
		w := rp.Weight
		totalWeight += w
		switch p.Verdict {
		case model.VerdictHit:
			weightedCredit += w * 1.0
		case model.VerdictPartial:
			weightedCredit += w * 0.5
		}
	}
	var coverage float64
	if totalWeight > 0 {
		coverage = weightedCredit / totalWeight
	}

	missedRequired := false
	for _, p := range points {
		if rp, ok := rubricByID[p.ID]; ok && rp.Required && p.Verdict == model.VerdictMiss {
			missedRequired = true
			break
		}
	}

	contradictionKind := model.ContradictionNone
	missedRequiredContradiction := false
	for _, c := range validContradictions {
		if c.Kind == model.ContradictionSource || c.Kind == model.ContradictionSelf {
			contradictionKind = c.Kind
			if rp, ok := rubricByID[c.RubricID]; ok && rp.Required {
				missedRequiredContradiction = true
			}
		}
	}
	hasContradiction := contradictionKind != model.ContradictionNone

	overall := determineOverall(coverage, cfg, missedRequired, hasContradiction, missedRequiredContradiction)
	rating := determineRating(overall, confidence, coverage, hasContradiction)

	misconductTags := judge.MisconductTags
	if overall == model.OverallIncorrect && confidence == model.ConfidenceSure {
		misconductTags = appendIfMissing(misconductTags, "overconfident_error")
	}

	// Flag review for low judge confidence or borderline scores near threshold boundaries
	if judge.JudgeConfidence < cfg.NeedsReviewJudgeConfidence {
		needsReview = true
		if needsReviewReason == "" {
			needsReviewReason = "low_judge_confidence"
		}
	}
	if isNearThreshold(coverage, cfg.CorrectMinCoverage, cfg.BorderlineWindow) ||
		isNearThreshold(coverage, cfg.PartialMinCoverage, cfg.BorderlineWindow) {
		needsReview = true
		if needsReviewReason == "" {
			needsReviewReason = "borderline_coverage"
		}
	}

	return EvaluationResult{
		Overall:           overall,
		Coverage:          coverage,
		Rating:            rating,
		RatingSource:      model.RatingPolicy,
		ContradictionKind: contradictionKind,
		MisconductTags:    misconductTags,
		NeedsReview:       needsReview,
		NeedsReviewReason: needsReviewReason,
		Points:            points,
		Contradictions:    validContradictions,
		FeedbackSpoken:    judge.FeedbackSpoken,
	}
}
