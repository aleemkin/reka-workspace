package llmtest

import (
	"context"
	"fmt"
	"sync"

	llm "github.com/aleemkin/reka/internal/ai/llm"
)

type FakeProvider struct {
	mu        sync.Mutex
	responses map[string][]byte
	defaultFn func(req llm.JSONRequest) ([]byte, error)
	requests  []llm.JSONRequest
}

func NewFakeProvider() *FakeProvider {
	return &FakeProvider{
		responses: make(map[string][]byte),
	}
}

func (f *FakeProvider) SetResponse(purpose string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.responses[purpose] = data
}

func (f *FakeProvider) SetDefaultFn(fn func(req llm.JSONRequest) ([]byte, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.defaultFn = fn
}

func (f *FakeProvider) Requests() []llm.JSONRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]llm.JSONRequest(nil), f.requests...)
}

func (f *FakeProvider) GenerateJSON(ctx context.Context, req llm.JSONRequest) ([]byte, llm.Usage, error) {
	f.mu.Lock()
	f.requests = append(f.requests, req)
	resp, ok := f.responses[req.Purpose]
	fn := f.defaultFn
	f.mu.Unlock()

	if ok {
		return resp, llm.Usage{}, nil
	}
	if fn != nil {
		out, err := fn(req)
		return out, llm.Usage{}, err
	}
	return nil, llm.Usage{}, fmt.Errorf("fake provider: no response configured for purpose %q", req.Purpose)
}

var _ llm.JSONGenerator = (*FakeProvider)(nil)
