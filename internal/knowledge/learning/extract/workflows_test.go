package extract_test

import (
	"strings"
	"testing"

	"github.com/aleemkin/reka/internal/ai/llm"
	"github.com/aleemkin/reka/internal/knowledge/learning/content"
	"github.com/aleemkin/reka/internal/knowledge/learning/extract"
	"github.com/aleemkin/reka/internal/knowledge/learning/questions"
	"github.com/aleemkin/reka/internal/practice/grading/judge"
	"github.com/aleemkin/reka/internal/testkit/llmtest"
)

func TestLearningTasksRepairMalformedResponses(t *testing.T) {
	const source = "# 細胞\n\nCells produce **ATP**.\n"
	rubric := []content.RubricPoint{{ID: "r1", Text: "States that cells make ATP", Weight: 1, Required: true, ConceptKey: "energy"}}
	cases := []struct {
		purpose, response string
		limit             int
		run               func(*testing.T, llm.JSONGenerator) error
	}{
		{"extract_note", `{"concepts":[{"key":"energy","title":"Cell energy","statement":"Cells produce ATP.","kind":"fact","importance":"core","anchors":[]}]}`, 2,
			func(t *testing.T, provider llm.JSONGenerator) error {
				_, err := extract.Run(t.Context(), provider, "test-model", "Cells", source, nil)
				return err
			}},
		{"generate_questions", `{"qtype":"explain","question_text":"What do cells produce for energy?","expected_answer":"Cells produce ATP.","est_answer_seconds":15,"rubric":[{"id":"r1","text":"States that cells make ATP","weight":1,"required":true,"concept_key":"energy"},{"id":"r2","text":"Relates ATP to energy","weight":1,"concept_key":"energy"}]}`, 2,
			func(t *testing.T, provider llm.JSONGenerator) error {
				primary := content.ConceptContext{Key: "energy", Title: "Cell energy", Statement: source, Importance: "core"}
				_, err := questions.Run(t.Context(), provider, "test-model", "explain", primary, nil)
				return err
			}},
		{"evaluate_attempt", `{"points":[{"id":"r1","verdict":"hit","evidence":"Cells produce ATP."}],"contradictions":[],"judge_confidence":0.95,"feedback_spoken":"Correct."}`, 3,
			func(t *testing.T, provider llm.JSONGenerator) error {
				_, err := judge.Run(t.Context(), provider, "test-model", judge.Input{
					QuestionText: "What do cells produce?", ExpectedAnswer: "ATP", Rubric: rubric, Transcript: "Cells produce ATP.",
				})
				return err
			}},
	}
	for _, tc := range cases {
		t.Run(tc.purpose, func(t *testing.T) {
			for _, opts := range []struct {
				name      string
				exhausted bool
				calls     int
			}{{"repaired", false, 2}, {"exhausted", true, tc.limit}} {
				t.Run(opts.name, func(t *testing.T) {
					p := llmtest.NewFakeProvider()
					p.SetDefaultFn(func(req llm.JSONRequest) ([]byte, error) {
						if req.CallIndex == 1 || opts.exhausted {
							return []byte("{"), nil
						}
						return []byte("```json\n" + tc.response + "\n```"), nil
					})
					err := tc.run(t, p)
					requests := p.Requests()
					if (err != nil) != opts.exhausted || len(requests) != opts.calls {
						t.Fatalf("calls=%d error=%v", len(requests), err)
					}
					if requests[0].Purpose != tc.purpose || !strings.Contains(requests[1].User, "JSON syntax error") {
						t.Fatal("repair lost its task identity or feedback")
					}
					if tc.purpose == "extract_note" && !strings.Contains(requests[0].User, source) {
						t.Fatal("source Markdown was changed")
					}
				})
			}
		})
	}
}
