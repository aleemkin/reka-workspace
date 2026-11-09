package tasks_test

import (
	"context"
	"strings"
	"testing"

	learning "github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/inference/tasks/extract"
	"github.com/aleemkin/reka/internal/inference/tasks/generate"
	"github.com/aleemkin/reka/internal/inference/tasks/judge"
	llm "github.com/aleemkin/reka/internal/inference/tasks/runtime"
	"github.com/aleemkin/reka/internal/inference/testkit"
)

// Exercise the common provider/parse/repair contract through each public task.
// Typed output assertions stay in each row; no reflection or generic JSON mapper.
func TestTaskResponseWorkflows(t *testing.T) {
	for _, task := range []struct {
		name, purpose, valid, invalid string
		run                           func(*testing.T, llm.LLMProvider) error
	}{
		{
			name: "extract", purpose: "extract_note",
			valid: `{
  "concepts": [
    {
      "key": "mitochondria-energy",
      "title": "Mitochondria Energy Production",
      "statement": "Mitochondria generate ATP chemical energy through cellular respiration.",
      "kind": "mechanism",
      "importance": "core",
      "key_terms": [
        {
          "term": "ATP",
          "aliases": [
            "adenosine triphosphate"
          ]
        }
      ],
      "anchors": [
        {
          "quote": "cellular respiration"
        }
      ]
    }
  ],
  "skipped_reason": null
}`,
			invalid: `{
  "concepts": [
    {
      "key": "bad-ref",
      "title": "Bad Reference",
      "statement": "As mentioned in the above section, this happens.",
      "kind": "mechanism",
      "importance": "core",
      "key_terms": [],
      "anchors": []
    }
  ]
}`,
			run: func(t *testing.T, provider llm.LLMProvider) error {
				t.Helper()
				response, err := extract.Run(context.Background(), provider, "model-fast", "Cell Biology", "In cell biology, mitochondria generate ATP through cellular respiration.", nil)
				if err == nil && (len(response.Concepts) != 1 || response.Concepts[0].Key != "mitochondria-energy") {
					t.Fatalf("extracted concepts: %+v", response)
				}
				return err
			},
		},
		{
			name: "generate", purpose: "generate_questions",
			valid: `{
  "qtype": "explain",
  "question_text": "How do mitochondria convert nutrient energy into ATP for the cell?",
  "expected_answer": "Mitochondria produce ATP through cellular respiration and oxidative phosphorylation.",
  "rubric": [
    {
      "id": "r1",
      "text": "States that ATP is the produced energy currency",
      "weight": 2,
      "required": true,
      "concept_key": "mitochondria-energy"
    },
    {
      "id": "r2",
      "text": "Mentions oxidative phosphorylation or respiration",
      "weight": 1,
      "required": false,
      "concept_key": "mitochondria-energy"
    }
  ],
  "est_answer_seconds": 30
}`,
			invalid: `{
  "question_text": "Explain this concept",
  "rubric": []
}`,
			run: func(t *testing.T, provider llm.LLMProvider) error {
				t.Helper()
				primary := learning.ConceptContext{Key: "mitochondria-energy", Title: "Mitochondria Energy Production", Statement: "Mitochondria generate ATP chemical energy through cellular respiration.", KeyTerms: []learning.KeyTerm{{Term: "ATP"}, {Term: "cellular respiration"}}, Importance: "core"}
				response, err := generate.Run(context.Background(), provider, "model-fast", "explain", primary, nil)
				if err == nil && (response.QuestionText != "How do mitochondria convert nutrient energy into ATP for the cell?" || len(response.Rubric) != 2 || !response.Rubric[0].Required) {
					t.Fatalf("generated question: %+v", response)
				}
				return err
			},
		},
		{
			name: "judge biology", purpose: "evaluate_attempt",
			valid: `{
  "points": [
    {
      "id": "r1",
      "verdict": "hit",
      "evidence": "ATP is the energy currency"
    },
    {
      "id": "r2",
      "verdict": "partial",
      "evidence": "happens in cellular respiration"
    }
  ],
  "contradictions": [],
  "judge_confidence": 0.95,
  "feedback_spoken": "You clearly defined ATP, though you could mention oxidative phosphorylation.",
  "no_answer": false
}`,
			run: func(t *testing.T, provider llm.LLMProvider) error {
				t.Helper()
				input := learning.JudgeInput{
					QuestionText: "How do mitochondria produce energy?", ExpectedAnswer: "Mitochondria produce ATP through cellular respiration and oxidative phosphorylation.",
					Rubric:         []learning.RubricPoint{{ID: "r1", Text: "Defines ATP as product", Required: true, Weight: 2, ConceptKey: "mitochondria-energy"}, {ID: "r2", Text: "Mentions oxidative phosphorylation", Weight: 1, ConceptKey: "mitochondria-energy"}},
					SourceExcerpts: map[string]string{"mitochondria-energy": "Mitochondria produce ATP through cellular respiration."},
					Transcript:     "Mitochondria produce ATP as the energy currency of the cell. It happens in cellular respiration.", KeyTermHints: []string{"ATP", "respiration"},
				}
				response, err := judge.Run(context.Background(), provider, "model-fast", input)
				if err == nil && (len(response.Points) != 2 || response.Points[0].Verdict != "hit" || response.Points[1].Verdict != "partial" || response.NoAnswer) {
					t.Fatalf("judge response: %+v", response)
				}
				return err
			},
		},
		{
			name: "judge ASR transcript", purpose: "evaluate_attempt",
			valid: `{
  "points": [
    {
      "id": "r1",
      "verdict": "hit",
      "evidence": "mute x serializes goroutine access to shared state"
    },
    {
      "id": "r2",
      "verdict": "miss",
      "evidence": "none"
    }
  ],
  "contradictions": [],
  "judge_confidence": 0.98,
  "feedback_spoken": "You explained mutex mechanics, but review lock contention tradeoffs.",
  "no_answer": false
}`,
			run: func(t *testing.T, provider llm.LLMProvider) error {
				t.Helper()
				input := learning.JudgeInput{
					QuestionText: "Explain the concurrency guarantees of sync.Mutex in Go.", ExpectedAnswer: "sync.Mutex provides mutual exclusion so only one goroutine enters the critical section.",
					Rubric:         []learning.RubricPoint{{ID: "r1", Text: "Mutual exclusion guarantees", Required: true, Weight: 2, ConceptKey: "go-concurrency"}, {ID: "r2", Text: "Contention and scheduler overhead", Weight: 1, ConceptKey: "go-concurrency"}},
					SourceExcerpts: map[string]string{"go-concurrency": "sync.Mutex provides mutual exclusion guarantees."},
					Transcript:     "A mute x serializes goroutine access to shared state in go.", KeyTermHints: []string{"mutex", "goroutine"},
				}
				response, err := judge.Run(context.Background(), provider, "model-fast", input)
				if err == nil && (len(response.Points) != 2 || response.Points[0].Verdict != "hit" || response.Points[1].Verdict != "miss") {
					t.Fatalf("ASR judge response: %+v", response)
				}
				return err
			},
		},
	} {
		t.Run(task.name, func(t *testing.T) {
			type scenario struct {
				name, first, feedback string
				calls                 int
				fails                 bool
			}
			// Extraction and generation allow one repair; judge allows two.
			exhausted := 2
			if task.purpose == "evaluate_attempt" {
				exhausted = 3
			}
			scenarios := []scenario{
				{name: "valid", calls: 1},
				{name: "syntax repair", first: "{", feedback: "JSON syntax error", calls: 2},
				{name: "syntax repair exhausted", first: "{", feedback: "JSON syntax error", calls: exhausted, fails: true},
			}
			if task.name == "generate" {
				missingText := strings.Replace(task.valid, `"States that ATP is the produced energy currency"`, `""`, 1)
				numericID := strings.Replace(task.valid, `"id": "r1"`, `"id": 1`, 1)
				longQuestion := strings.Replace(task.valid, "How do mitochondria convert nutrient energy into ATP for the cell?", strings.TrimSpace(strings.Repeat("word ", 46)), 1)
				scenarios = append(scenarios,
					scenario{"missing rubric text repair", missingText, "rubric point 1 text is empty", 2, false},
					scenario{"missing rubric text exhausted", missingText, "rubric point 1 text is empty", exhausted, true},
					scenario{"numeric rubric ID repair", numericID, "cannot unmarshal number", 2, false},
					scenario{"numeric rubric ID exhausted", numericID, "cannot unmarshal number", exhausted, true},
					scenario{"46 word question repair", longQuestion, "46 words > 45", 2, false},
					scenario{"46 word question exhausted", longQuestion, "46 words > 45", exhausted, true})
			}
			// Judge normalizes semantic anomalies instead of retrying them. Only
			// extraction and generation have a semantic repair contract.
			if task.invalid != "" {
				scenarios = append(scenarios,
					scenario{"semantic repair", task.invalid, "validation errors", 2, false},
					scenario{"semantic repair exhausted", task.invalid, "validation errors", exhausted, true})
			}
			for _, scenario := range scenarios {
				t.Run(scenario.name, func(t *testing.T) {
					provider := testkit.NewFakeProvider()
					calls := 0
					provider.SetDefaultFn(func(request llm.JSONRequest) ([]byte, error) {
						calls++
						if request.Purpose != task.purpose || request.Model != "model-fast" || request.CallIndex != calls {
							t.Errorf("request identity: %+v", request)
						}
						if calls > 1 && !strings.Contains(request.User, scenario.feedback) {
							t.Errorf("missing repair feedback: %s", request.User)
						}
						if scenario.first != "" && (calls == 1 || scenario.fails) {
							return []byte(scenario.first), nil
						}
						return []byte(task.valid), nil
					})
					err := task.run(t, provider)
					if (err != nil) != scenario.fails || calls != scenario.calls {
						t.Fatalf("calls=%d want=%d error=%v expectFailure=%t", calls, scenario.calls, err, scenario.fails)
					}
				})
			}
		})
	}
}
