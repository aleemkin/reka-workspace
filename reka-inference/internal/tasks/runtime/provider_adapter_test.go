package llm_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/reka-inference/internal/provider"
	llm "github.com/aleemkin/reka-inference/internal/tasks/runtime"
)

type completionProvider struct {
	reason    string
	request   provider.GenerateRequest
	remaining time.Duration
}

func (p *completionProvider) GenerateContent(ctx context.Context, request provider.GenerateRequest) (*provider.GenerateResponse, error) {
	p.request = request
	deadline, _ := ctx.Deadline()
	p.remaining = time.Until(deadline)
	// Valid JSON must still fail when the provider says generation was incomplete.
	return &provider.GenerateResponse{Content: `{"concepts":[]}`, FinishReason: p.reason}, nil
}
func (*completionProvider) Close() error { return nil }

func TestAdapterRejectsIncompleteGeneration(t *testing.T) {
	for _, test := range []struct {
		reason string
		fails  bool
	}{{"STOP", false}, {"MAX_TOKENS", true}, {"SAFETY", true}} {
		t.Run(test.reason, func(t *testing.T) {
			upstream := &completionProvider{reason: test.reason}
			result, _, err := (llm.Adapter{Provider: upstream}).GenerateJSON(context.Background(), llm.JSONRequest{Purpose: "extract_note", MaxOutputTokens: 65536})
			if (err != nil) != test.fails {
				t.Fatalf("result=%s error=%v", result, err)
			}
			if test.fails && (!strings.Contains(err.Error(), "incomplete generation") || result != nil) {
				t.Fatal("partial output escaped", err)
			}
			if upstream.request.MaxTokens != 65536 || upstream.remaining < 290*time.Second || upstream.remaining > 300*time.Second {
				t.Fatalf("extraction allowance changed: %+v %v", upstream.request, upstream.remaining)
			}
		})
	}
}
