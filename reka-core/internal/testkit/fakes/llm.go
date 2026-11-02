package fakes

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/aleemkin/reka-contracts/invocation"
	"github.com/aleemkin/reka-contracts/learning"
	"github.com/aleemkin/reka-core/internal/llm"
)

// FakeProvider supplies typed learning responses and captures task identities for tests.
type FakeProvider struct {
	mu        sync.Mutex
	responses map[string][]byte
	requests  []invocation.Identity
}

func NewFakeProvider() *FakeProvider {
	return &FakeProvider{responses: make(map[string][]byte)}
}

func (f *FakeProvider) SetResponse(purpose string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.responses[purpose] = data
}

func (f *FakeProvider) Requests() []invocation.Identity {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]invocation.Identity(nil), f.requests...)
}

var _ llm.LLMProvider = (*FakeProvider)(nil)

func (f *FakeProvider) task(ctx context.Context, model, purpose string, out any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	f.mu.Lock()
	f.requests = append(f.requests, llm.TaskIdentity(ctx, model, purpose))
	raw, ok := f.responses[purpose]
	f.mu.Unlock()
	if !ok {
		return fmt.Errorf("fake provider: no response configured for purpose %q", purpose)
	}
	return json.Unmarshal(raw, out)
}
func (f *FakeProvider) ExtractConcepts(ctx context.Context, model, title string, sections []learning.SectionInput, existing []learning.ExistingConceptRef) (*learning.ExtractionResponse, error) {
	var out learning.ExtractionResponse
	err := f.task(ctx, model, "extract_note", &out)
	return &out, err
}
func (f *FakeProvider) GenerateQuestion(ctx context.Context, model, kind string, primary learning.ConceptContext, related []learning.ConceptContext) (*learning.QuestionResponse, error) {
	var out learning.QuestionResponse
	err := f.task(ctx, model, "generate_questions", &out)
	return &out, err
}
func (f *FakeProvider) JudgeAttempt(ctx context.Context, model string, input learning.JudgeInput) (*learning.JudgeResponse, error) {
	var out learning.JudgeResponse
	err := f.task(ctx, model, "evaluate_attempt", &out)
	return &out, err
}
