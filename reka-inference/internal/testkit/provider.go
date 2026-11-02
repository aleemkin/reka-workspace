// Package testkit provides JSON provider doubles for Inference task workflows.
package testkit

import (
	"context"
	"fmt"
	"sync"
	"time"

	llm "github.com/aleemkin/reka-inference/internal/tasks/runtime"
)

// FakeProvider provides an in-memory mock implementation of llm.LLMProvider for unit testing.
// It allows setting static responses by purpose or registering a dynamic callback.
type FakeProvider struct {
	mu        sync.Mutex
	responses map[string][]byte
	defaultFn func(req llm.JSONRequest) ([]byte, error)
	requests  []llm.JSONRequest
}

// NewFakeProvider creates an initialized FakeProvider.
func NewFakeProvider() *FakeProvider {
	return &FakeProvider{
		responses: make(map[string][]byte),
	}
}

// SetResponse sets a static JSON response payload for a given request Purpose tag.
func (f *FakeProvider) SetResponse(purpose string, data []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.responses[purpose] = data
}

// SetDefaultFn sets a fallback function when no explicit purpose response is configured.
func (f *FakeProvider) SetDefaultFn(fn func(req llm.JSONRequest) ([]byte, error)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.defaultFn = fn
}

// Requests returns a thread-safe snapshot of all captured requests.
func (f *FakeProvider) Requests() []llm.JSONRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	copied := make([]llm.JSONRequest, len(f.requests))
	copy(copied, f.requests)
	return copied
}

// GenerateJSON returns the mocked response and records the request for assertions.
func (f *FakeProvider) GenerateJSON(ctx context.Context, req llm.JSONRequest) ([]byte, llm.Usage, error) {
	start := time.Now()

	f.mu.Lock()
	f.requests = append(f.requests, req)
	resp, ok := f.responses[req.Purpose]
	fn := f.defaultFn
	f.mu.Unlock()

	if ok {
		u := llm.Usage{
			InputTokens:  100,
			OutputTokens: 50,
			LatencyMs:    time.Since(start).Milliseconds(),
		}
		return resp, u, nil
	}

	if fn != nil {
		out, err := fn(req)
		u := llm.Usage{
			InputTokens:  100,
			OutputTokens: 50,
			LatencyMs:    time.Since(start).Milliseconds(),
		}
		return out, u, err
	}

	return nil, llm.Usage{}, fmt.Errorf("fake provider: no response configured for purpose %q", req.Purpose)
}

var _ llm.LLMProvider = (*FakeProvider)(nil)
