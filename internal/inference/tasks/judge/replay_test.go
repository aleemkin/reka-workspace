// Package judge_test tests rubric evaluation, ASR tolerance, and contradiction detection.
package judge_test

import (
	"context"
	"strings"
	"testing"

	taskmodels "github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/inference/tasks/judge"
	"github.com/aleemkin/reka/internal/inference/testkit"
)

func TestJudgeSourceOrderingIsStableForCheckpointReplay(t *testing.T) {
	fake := testkit.NewFakeProvider()
	fake.SetResponse("evaluate_attempt", []byte(`{"points":[{"id":"r1","verdict":"hit"}],"contradictions":[],"no_answer":false}`))
	input := taskmodels.JudgeInput{QuestionText: "Question", ExpectedAnswer: "Answer", Rubric: []taskmodels.RubricPoint{{ID: "r1", Text: "Criterion", Required: true, Weight: 1}}, Transcript: "A sufficient answer.", SourceExcerpts: map[string]string{"zeta": "Z", "alpha": "A", "middle": "M"}}
	for range 32 {
		if _, err := judge.Run(context.Background(), fake, "model", input); err != nil {
			t.Fatal(err)
		}
	}
	requests := fake.Requests()
	if len(requests) != 32 {
		t.Fatal("unnecessary repair calls", len(requests))
	}
	for _, req := range requests {
		if req.User != requests[0].User || !strings.Contains(req.User, "[alpha]: A\n[middle]: M\n[zeta]: Z\n") {
			t.Fatal("prompt fingerprint changed with map iteration")
		}
	}
}
