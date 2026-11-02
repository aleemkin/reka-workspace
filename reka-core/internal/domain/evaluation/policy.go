package evaluation

import (
	"strings"

	"github.com/aleemkin/reka-core/internal/domain/model"
)

// Apply executes the deterministic 7-step evaluation policy:
//
// Steps:
//  1. Silence / No-Answer Short-Circuit: speech_ms < 400ms or NoAnswer=true -> OverallNoAnswer, Rating Again(1).
//  2. Anti-Hallucination Evidence Verification: ensures every cited evidence quote is physically
//     contained in the normalized transcript. If the LLM fabricated an evidence quote, the verdict is
//     downgraded to "miss" and flagged for review.
//  3. Contradiction Verification: checks quotes for purported contradictions in the transcript.
//  4. Weighted Rubric Coverage: computes coverage = Σ(weight * credit) / Σ(weight),
//     where hit = 1.0 credit, partial = 0.5 credit, and miss = 0.0 credit.
//  5. Required-Point & Contradiction Gating: missing a required point caps overall result at incorrect.
//  6. FSRS Grade Mapping:
//     - OverallCorrect -> Good(3); boosted to Easy(4) if confidence was "Sure" and coverage was 100%.
//     - OverallPartiallyCorrect -> Hard(2).
//     - OverallIncorrect / NoAnswer -> Again(1).
//  7. Misconception & Calibration Analysis: detects overconfident errors (Sure + Incorrect).
//  8. Borderline Review Triggering: flags scores within ±5% of passing thresholds or low judge confidence.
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

	// 1. Silence / No-Answer short-circuit
	if speechMS < 400 || (judge.NoAnswer && countEvidence(judge.Points) == 0) {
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

	// 2. Anti-hallucination verification: downgrade fabricated quotes to miss
	normTranscript := strings.ToLower(strings.TrimSpace(transcript))
	points := make([]PointResult, len(judge.Points))
	copy(points, judge.Points)
	var needsReview bool
	var needsReviewReason string

	for i, p := range points {
		if (p.Verdict == model.VerdictHit || p.Verdict == model.VerdictPartial) && p.Evidence != "" {
			if !ValidateEvidence(p.Evidence, normTranscript, 0.85) {
				points[i].Verdict = model.VerdictMiss
				needsReview = true
				needsReviewReason = "evidence_not_found_in_transcript"
			}
		}
	}

	// 3. Contradiction quote verification
	var validContradictions []Contradiction
	for _, c := range judge.Contradictions {
		if c.Quote == "" || ValidateEvidence(c.Quote, normTranscript, 0.85) {
			validContradictions = append(validContradictions, c)
		}
	}

	// 4. Compute weighted rubric coverage: Σ(weight * credit) / Σ(weight)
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

	// 5. Check for required-point misses and contradictions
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

	// 6. Overall qualitative grade & discrete FSRS rating
	overall := determineOverall(coverage, cfg, missedRequired, hasContradiction, missedRequiredContradiction)
	rating := determineRating(overall, confidence, coverage, hasContradiction)

	// 7. Misconception analysis: detect overconfident errors (Sure + Incorrect)
	misconductTags := judge.MisconductTags
	if overall == model.OverallIncorrect && confidence == model.ConfidenceSure {
		misconductTags = appendIfMissing(misconductTags, "overconfident_error")
	}

	// 8. Flag for human review if judge confidence is low or coverage is borderline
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
