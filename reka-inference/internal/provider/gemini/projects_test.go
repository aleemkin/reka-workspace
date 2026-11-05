package gemini

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aleemkin/reka-contracts/commerce"
	"github.com/aleemkin/reka-inference/internal/provider"
)

type projectStub struct {
	err           error
	calls, closed int
	seen          provider.GenerateRequest
}

func (p *projectStub) GenerateContent(_ context.Context, r provider.GenerateRequest) (*provider.GenerateResponse, error) {
	p.calls++
	p.seen = r
	if p.err != nil {
		return nil, p.err
	}
	return &provider.GenerateResponse{Content: "ok"}, nil
}
func (p *projectStub) Close() error { p.closed++; return nil }
func TestProjectFailoverPreservesIdentityAndUncertainOutcomes(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name      string
		err       error
		wantCalls int
	}{
		{"quota switches project", &commerce.RetryError{At: now.Add(time.Hour)}, 1},
		{"unknown stops", commerce.ErrUnknownCall, 0},
		{"conflict stops", commerce.ErrConflict, 0},
		{"billing stops", commerce.ErrBillingRequired, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			first, second := &projectStub{err: tc.err}, &projectStub{}
			r := &ProjectRouter{providers: []provider.Provider{first, second}}
			request := provider.GenerateRequest{Identity: provider.Identity{TenantID: "owner", JobID: "job", ClaimToken: "claim", LogicalCallID: "logical", Model: "model", TariffVersion: "tariff"}, Prompt: "private", MaxTokens: 20}
			_, err := r.GenerateContent(context.Background(), request)
			if second.calls != tc.wantCalls {
				t.Fatalf("second calls=%d error=%v", second.calls, err)
			}
			if tc.wantCalls == 1 && (err != nil || second.seen.Identity != request.Identity) {
				t.Fatal("failover changed identity", err)
			}
			if tc.wantCalls == 0 && !errors.Is(err, tc.err) {
				t.Fatal("lost failure", err)
			}
		})
	}
}
func TestAllProjectsCoolingReturnsEarliestAndRoundRobins(t *testing.T) {
	now := time.Now()
	a, b := &projectStub{err: &commerce.RetryError{At: now.Add(time.Hour)}}, &projectStub{err: &commerce.RetryError{At: now.Add(time.Minute)}}
	r := &ProjectRouter{providers: []provider.Provider{a, b}}
	_, err := r.GenerateContent(context.Background(), provider.GenerateRequest{})
	var retry *commerce.RetryError
	if !errors.As(err, &retry) || !retry.At.Equal(now.Add(time.Minute)) {
		t.Fatal("lost earliest cooldown", err)
	}
	a.err = nil
	b.err = nil
	if _, err = r.GenerateContent(context.Background(), provider.GenerateRequest{}); err != nil || b.calls != 2 || a.calls != 1 {
		t.Fatal("project rotation lost", err)
	}
}
func TestProjectConfigurationRejectsAmbiguousKeys(t *testing.T) {
	for _, groups := range [][]ProjectKeys{nil, {{Project: "one", APIKeys: []string{"key"}}, {Project: "two", APIKeys: []string{"key"}}}, {{Project: "one", APIKeys: []string{"a"}}, {Project: "one", APIKeys: []string{"b"}}}} {
		if ValidateProjects(groups) == nil {
			t.Fatal("accepted ambiguous configuration")
		}
	}
	if err := ValidateProjects([]ProjectKeys{{Project: "one", APIKeys: []string{"a", "b"}}, {Project: "two", APIKeys: []string{"c"}}}); err != nil {
		t.Fatal(err)
	}
}
