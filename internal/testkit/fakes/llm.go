package fakes

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/aleemkin/reka/internal/ai/llm"
	learning "github.com/aleemkin/reka/internal/knowledge/learning/content"
	"github.com/aleemkin/reka/internal/practice/grading/judge"
)

type FakeProvider struct {
	mu        sync.Mutex
	responses map[string][]byte
	requests  []llm.Identity
}

func NewFakeProvider() *FakeProvider {
	return &FakeProvider{responses: make(map[string][]byte)}
}

func NewPracticeProvider() *FakeProvider {
	provider := NewFakeProvider()
	provider.SetResponse("evaluate_attempt", []byte(`{"points":[{"id":"r1","verdict":"hit","evidence":"ATP"},{"id":"r2","verdict":"hit","evidence":"cellular respiration"}],"contradictions":[],"judge_confidence":1,"feedback_spoken":"Correct."}`))
	provider.SetResponse("generate_questions", []byte(`{"qtype":"explain","question_text":"How do mitochondria produce energy?","expected_answer":"Mitochondria produce ATP through cellular respiration.","est_answer_seconds":20,"rubric":[{"id":"r1","text":"ATP production","weight":2,"required":true,"concept_key":"mitochondria"},{"id":"r2","text":"Cellular respiration","weight":1,"concept_key":"mitochondria"}]}`))
	provider.SetResponse("extract_note", []byte(`{"concepts":[{"key":"mitochondria","title":"Mitochondria","statement":"Mitochondria produce ATP through cellular respiration.","kind":"mechanism","importance":"core","key_terms":[{"term":"ATP"}],"anchors":[]}]}`))
	return provider
}

func (f *FakeProvider) SetResponse(purpose string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.responses[purpose] = data
}

func (f *FakeProvider) Requests() []llm.Identity {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]llm.Identity(nil), f.requests...)
}

func (f *FakeProvider) task(ctx context.Context, purpose string, out any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	id, _ := llm.FromContext(ctx)
	id.Purpose = purpose
	f.requests = append(f.requests, id)
	raw, ok := f.responses[purpose]
	f.mu.Unlock()
	if !ok {
		return fmt.Errorf("fake provider: no response configured for purpose %q", purpose)
	}
	return json.Unmarshal(raw, out)
}
func (f *FakeProvider) ExtractConcepts(ctx context.Context, title string, content string, existing []learning.ExistingConceptRef) (*learning.ExtractionResponse, error) {
	var out learning.ExtractionResponse
	err := f.task(ctx, "extract_note", &out)
	return &out, err
}
func (f *FakeProvider) GenerateQuestion(ctx context.Context, kind string, primary learning.ConceptContext, related []learning.ConceptContext) (*learning.QuestionResponse, error) {
	var out learning.QuestionResponse
	err := f.task(ctx, "generate_questions", &out)
	return &out, err
}
func (f *FakeProvider) JudgeAttempt(ctx context.Context, input judge.Input) (*judge.Response, error) {
	var out judge.Response
	err := f.task(ctx, "evaluate_attempt", &out)
	return &out, err
}
