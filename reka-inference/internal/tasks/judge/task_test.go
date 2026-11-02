// Package judge_test tests rubric evaluation, ASR tolerance, and contradiction detection.
package judge_test

import (
	"context"
	"strings"
	"testing"

	taskmodels "github.com/aleemkin/reka-contracts/learning"
	"github.com/aleemkin/reka-inference/internal/tasks/judge"
	llm "github.com/aleemkin/reka-inference/internal/tasks/runtime"
)

func TestJudgeSourceOrderingIsStableForCheckpointReplay(t *testing.T) {
	fake := llm.NewFakeProvider()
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

func TestJudgeAnswer(t *testing.T) {
	fake := llm.NewFakeProvider()
	ctx := context.Background()

	rawValid := `{
		"points": [
			{"id": "r1", "verdict": "hit", "evidence": "ATP is the energy currency", "note": "Clear accurate definition"},
			{"id": "r2", "verdict": "partial", "evidence": "happens in cellular respiration", "note": "Did not mention oxidative phosphorylation explicitly"}
		],
		"contradictions": [],
		"beyond_source": [],
		"misconception_tags": [],
		"judge_confidence": 0.95,
		"feedback_spoken": "Solid response. You clearly defined ATP, though you could mention oxidative phosphorylation.",
		"no_answer": false
	}`
	fake.SetResponse("evaluate_attempt", []byte(rawValid))

	input := taskmodels.JudgeInput{
		QuestionText:   "How do mitochondria produce energy?",
		ExpectedAnswer: "Mitochondria produce ATP through cellular respiration and oxidative phosphorylation.",
		Rubric: []taskmodels.RubricPoint{
			{ID: "r1", Text: "Defines ATP as product", Required: true, Weight: 2, ConceptKey: "mitochondria-energy"},
			{ID: "r2", Text: "Mentions oxidative phosphorylation", Required: false, Weight: 1, ConceptKey: "mitochondria-energy"},
		},
		SourceExcerpts: map[string]string{
			"mitochondria-energy": "Mitochondria produce ATP through cellular respiration.",
		},
		Transcript:   "Mitochondria produce ATP as the energy currency of the cell. It happens in cellular respiration.",
		KeyTermHints: []string{"ATP", "respiration"},
	}

	resp, err := judge.Run(ctx, fake, "model-fast", input)
	if err != nil {
		t.Fatalf("JudgeAnswer: %v", err)
	}

	if len(resp.Points) != 2 {
		t.Fatalf("expected 2 points, got %d", len(resp.Points))
	}
	if resp.Points[0].Verdict != "hit" {
		t.Errorf("expected r1 verdict = hit, got %s", resp.Points[0].Verdict)
	}
	if resp.Points[1].Verdict != "partial" {
		t.Errorf("expected r2 verdict = partial, got %s", resp.Points[1].Verdict)
	}
	if resp.NoAnswer {
		t.Errorf("expected no_answer = false")
	}
}

func TestTechnicalSoftwareDevWorkflows(t *testing.T) {
	fake := llm.NewFakeProvider()
	ctx := context.Background()

	rawJudge := `{
		"points": [
			{"id": "r1", "verdict": "hit", "evidence": "mute x serializes goroutine access to shared state", "note": "Correctly accounted for phonetic slip"},
			{"id": "r2", "verdict": "miss", "evidence": "none", "note": "Failed to mention lock contention bounds"}
		],
		"contradictions": [],
		"judge_confidence": 0.98,
		"feedback_spoken": "Good work on mutex mechanics, but review lock contention tradeoffs.",
		"no_answer": false
	}`
	fake.SetResponse("evaluate_attempt", []byte(rawJudge))

	input := taskmodels.JudgeInput{
		QuestionText:   "Explain the concurrency guarantees of sync.Mutex in Go.",
		ExpectedAnswer: "sync.Mutex provides mutual exclusion so only one goroutine enters the critical section.",
		Rubric: []taskmodels.RubricPoint{
			{ID: "r1", Text: "Mutual exclusion guarantees", Required: true, Weight: 2, ConceptKey: "go-concurrency"},
			{ID: "r2", Text: "Contention and scheduler overhead", Required: false, Weight: 1, ConceptKey: "go-concurrency"},
		},
		SourceExcerpts: map[string]string{
			"go-concurrency": "sync.Mutex provides mutual exclusion guarantees.",
		},
		Transcript:   "A mute x serializes goroutine access to shared state in go.",
		KeyTermHints: []string{"mutex", "goroutine"},
	}

	resp, err := judge.Run(ctx, fake, "model-fast", input)
	if err != nil {
		t.Fatalf("unexpected judge error: %v", err)
	}
	if len(resp.Points) != 2 || resp.Points[0].Verdict != "hit" {
		t.Fatalf("expected hit on phonetic slip, got %+v", resp.Points)
	}
}
