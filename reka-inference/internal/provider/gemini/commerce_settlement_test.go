package gemini

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-inference/internal/provider"
)

func TestCommercialLateMeasuredEvidenceIsPlatformExpense(t *testing.T) {
	ctx := context.Background()
	l := commercialLedger(t)
	if err := l.commerce.Adjust(ctx, "owner", "fund", 100000, "test funds"); err != nil {
		t.Fatal(err)
	}
	req := provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "owner", LogicalCallID: "late", TariffVersion: "v1"}, ExactInputKnown: true, ExactInputTokens: 20, InputFingerprint: "digest", MaxTokens: 15}
	if _, err := l.Reserve(ctx, "invocation", "project", req, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := l.Settle(ctx, "invocation", "success", &provider.GenerateResponse{Content: "private response"}); err != nil {
		t.Fatal(err)
	}
	if err := l.commerce.Maintain(ctx, time.Now().Add(25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	u := &provider.GenerateResponse{UsageKnown: true, ModelName: "actual-model", PromptTokens: 20, CachedTokens: 5, CandidateTokens: 10, ThinkingTokens: 3, TotalTokens: 33, Content: "private response"}
	for range 2 {
		if err := l.Settle(ctx, "invocation", "success", u); err != nil {
			t.Fatal(err)
		}
	}
	b, err := l.commerce.Balance(ctx, "owner")
	if err != nil || b.ReservedUnits != 0 || b.BalanceUnits != 100000 {
		t.Fatal(b, err)
	}
	var disposition string
	var known, dayTokens int
	if err = l.db.QueryRow("SELECT billing_disposition,usage_known FROM llm_upstream_invocations").Scan(&disposition, &known); err != nil || disposition != "platform_expense" || known != 1 {
		t.Fatal(disposition, known, err)
	}
	if err = l.db.QueryRow("SELECT day_tokens FROM llm_project_quota").Scan(&dayTokens); err != nil || dayTokens != 33 {
		t.Fatal(dayTokens, err)
	}
	u.TotalTokens++
	if err = l.Settle(ctx, "invocation", "success", u); !errors.Is(err, commerce.ErrConflict) {
		t.Fatal(err)
	}
}

func TestCommercialInvalidMetadataIsDurableAndNeverChargedOrRedispatched(t *testing.T) {
	for _, kind := range []string{"negative", "cache", "total"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			l := commercialLedger(t)
			if err := l.commerce.Adjust(ctx, "owner", "fund", 100000, "test funds"); err != nil {
				t.Fatal(err)
			}
			metadata := map[string]int{"promptTokenCount": 20, "cachedContentTokenCount": 5, "candidatesTokenCount": 10, "thoughtsTokenCount": 3, "totalTokenCount": 33}
			switch kind {
			case "negative":
				metadata["promptTokenCount"] = -1
			case "cache":
				metadata["cachedContentTokenCount"] = 21
			case "total":
				metadata["totalTokenCount"] = 34
			}
			var generations atomic.Int64
			p := testProvider(t, l, Config{}, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.HasSuffix(r.URL.Path, ":countTokens") {
					w.Write([]byte(`{"totalTokens":20}`))
					return
				}
				generations.Add(1)
				json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"text": `{"ok":true}`}}}}}, "modelVersion": "model-actual", "usageMetadata": metadata})
			})
			req := provider.GenerateRequest{Identity: provider.Identity{Model: "model", TenantID: "owner", LogicalCallID: kind, TariffVersion: "v1"}, Prompt: "request", MaxTokens: 15}
			for range 2 {
				result, err := p.GenerateContent(ctx, req)
				if err != nil || result.Content != `{"ok":true}` {
					t.Fatal(result, err)
				}
			}
			if generations.Load() != 1 {
				t.Fatal("invalid metadata caused repeat generation", generations.Load())
			}
			var input, cached, total, known int
			var disposition string
			if err := l.db.QueryRow("SELECT input_tokens,cached_tokens,total_tokens,usage_known,billing_disposition FROM llm_upstream_invocations").Scan(&input, &cached, &total, &known, &disposition); err != nil || input != metadata["promptTokenCount"] || cached != metadata["cachedContentTokenCount"] || total != metadata["totalTokenCount"] || known != 1 || disposition != "invalid_usage" {
				t.Fatal(input, cached, total, known, disposition, err)
			}
			b, _ := l.commerce.Balance(ctx, "owner")
			if b.BalanceUnits != 100000 || b.ReservedUnits != 9500 {
				t.Fatal(b)
			}
			if err := l.commerce.Maintain(ctx, time.Now().Add(25*time.Hour)); err != nil {
				t.Fatal(err)
			}
			b, _ = l.commerce.Balance(ctx, "owner")
			if b.BalanceUnits != 100000 || b.ReservedUnits != 0 {
				t.Fatal(b)
			}
			if err := l.commerce.CheckInvariants(ctx); err != nil {
				t.Fatal(err)
			}
		})
	}
}
