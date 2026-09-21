package grading_test

import (
	"slices"
	"testing"

	"github.com/aleemkin/reka/internal/model"
	eval "github.com/aleemkin/reka/internal/practice/grading"
)

func TestGradingPolicy(t *testing.T) {
	rubric := []eval.RubricPoint{
		{ID: "primary", Weight: 2, Required: true},
		{ID: "detail", Weight: 2},
	}
	primary := eval.PointResult{ID: "primary", Verdict: model.VerdictHit, Evidence: "alpha"}
	detail := eval.PointResult{ID: "detail", Verdict: model.VerdictHit, Evidence: "beta"}
	all := []eval.PointResult{primary, detail}
	missed := func(id string) eval.PointResult { return eval.PointResult{ID: id, Verdict: model.VerdictMiss} }
	for _, tc := range []struct {
		name, transcript string
		points           []eval.PointResult
		speechMS         int
		confidence       model.Confidence
		overall          model.Overall
		rating           model.Rating
	}{
		{"silence", "alpha", all, 300, model.ConfidenceSure, model.OverallNoAnswer, model.Again},
		{"complete unsure", "alpha beta", all, 2000, model.ConfidenceUnsure, model.OverallCorrect, model.Good},
		{"complete sure", "alpha beta", all, 2000, model.ConfidenceSure, model.OverallCorrect, model.Easy},
		{"partial", "alpha", []eval.PointResult{primary, missed("detail")}, 2000, model.ConfidenceUnsure, model.OverallPartiallyCorrect, model.Hard},
		{"required miss", "beta", []eval.PointResult{missed("primary"), detail}, 2000, model.ConfidenceSure, model.OverallIncorrect, model.Again},
		{"fabricated evidence", "unrelated spoken words", all, 2000, model.ConfidenceUnsure, model.OverallIncorrect, model.Again},
	} {
		t.Run(tc.name, func(t *testing.T) {
			judge := eval.JudgeOutput{Points: tc.points, JudgeConfidence: .95}
			result := eval.Apply(rubric, judge, tc.transcript, tc.speechMS, tc.confidence, eval.DefaultPolicyConfig())
			if result.Overall != tc.overall || result.Rating != tc.rating {
				t.Fatalf("got grade %s and rating %d", result.Overall, result.Rating)
			}
			if tc.overall == model.OverallCorrect && result.Coverage != 1 {
				t.Fatalf("complete coverage = %v", result.Coverage)
			}
			if tc.name == "fabricated evidence" && !result.NeedsReview {
				t.Fatal("fabricated evidence needs review")
			}
			if tc.name == "required miss" && !slices.Contains(result.MisconductTags, "overconfident_error") {
				t.Fatal("overconfident error was not recorded")
			}
		})
	}

	judge := eval.JudgeOutput{
		Points: all, JudgeConfidence: .95,
		Contradictions: []eval.Contradiction{{Kind: model.ContradictionSelf, RubricID: "detail", Quote: "beta"}},
	}
	if result := eval.Apply(rubric, judge, "alpha beta", 2000, model.ConfidenceUnsure, eval.DefaultPolicyConfig()); result.Overall != model.OverallPartiallyCorrect {
		t.Fatalf("contradiction yielded %s", result.Overall)
	}
}
