// Package generate_test tests spoken practice question generation and rubric validation.
package generate_test

import (
	"context"
	"testing"

	taskmodels "github.com/aleemkin/reka-contracts/learning"
	"github.com/aleemkin/reka-inference/internal/tasks/generate"
	llm "github.com/aleemkin/reka-inference/internal/tasks/runtime"
)

func TestGenerateQuestion(t *testing.T) {
	fake := llm.NewFakeProvider()
	ctx := context.Background()

	rawValid := `{
		"qtype": "explain",
		"question_text": "How do mitochondria convert nutrient energy into ATP for the cell?",
		"expected_answer": "Mitochondria produce ATP by oxidizing glucose and fatty acids through the Krebs cycle and oxidative phosphorylation.",
		"rubric": [
			{"id": "r1", "text": "States that ATP is the produced energy currency", "weight": 2, "required": true, "concept_key": "mitochondria-energy"},
			{"id": "r2", "text": "Mentions oxidative phosphorylation or respiration", "weight": 1, "required": false, "concept_key": "mitochondria-energy"}
		],
		"est_answer_seconds": 30
	}`
	fake.SetResponse("generate_questions", []byte(rawValid))

	primary := taskmodels.ConceptContext{
		Key:        "mitochondria-energy",
		Title:      "Mitochondria Energy Production",
		Statement:  "Mitochondria generate ATP chemical energy through cellular respiration.",
		KeyTerms:   []taskmodels.KeyTerm{{Term: "ATP"}, {Term: "cellular respiration"}},
		Importance: "core",
	}

	resp, err := generate.Run(ctx, fake, "model-fast", "explain", primary, nil)
	if err != nil {
		t.Fatalf("GenerateQuestion: %v", err)
	}

	if resp.QuestionText != "How do mitochondria convert nutrient energy into ATP for the cell?" {
		t.Errorf("question_text mismatch: %s", resp.QuestionText)
	}
	if len(resp.Rubric) != 2 {
		t.Fatalf("expected 2 rubric points, got %d", len(resp.Rubric))
	}
	if !resp.Rubric[0].Required {
		t.Errorf("expected r1 to be required")
	}
}
