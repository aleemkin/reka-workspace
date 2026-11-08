package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	learning "github.com/aleemkin/reka/internal/contracts/learning"
	llm "github.com/aleemkin/reka/internal/inference/tasks/runtime"
)

func TestClientPreservesJSONModeAndUsage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if payload["response_format"].(map[string]any)["type"] != "json_object" || payload["temperature"] != float64(0) || payload["max_tokens"] != float64(4096) {
			t.Errorf("wrong request settings")
		}
		if r.Header.Get("Authorization") != "Bearer test" {
			t.Error("missing authentication")
		}
		_, _ = w.Write([]byte(`{"model":"tested","choices":[{"message":{"content":"{\"points\":[]}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":12,"completion_tokens":25,"total_tokens":37,"neurons":4.5}}`))
	}))
	defer server.Close()
	c := &client{endpoint: server.URL, token: "test", http: server.Client()}
	raw, u, err := c.GenerateJSON(context.Background(), llm.JSONRequest{Model: "tested", Purpose: "evaluate_attempt", CallIndex: 1})
	if err != nil || string(raw) != `{"points":[]}` || u.InputTokens != 12 || len(c.calls) != 1 || c.calls[0].Usage.Neurons != 4.5 {
		t.Fatalf("response lost: %s %+v %v", raw, u, err)
	}
}

func TestClientSendsExplicitThinkingModeOnlyWhenRequested(t *testing.T) {
	for _, mode := range []string{"default", "on", "off"} {
		t.Run(mode, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var payload map[string]any
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Fatal(err)
				}
				options, present := payload["chat_template_kwargs"].(map[string]any)
				if mode == "default" {
					if present {
						t.Error("default unexpectedly overrides provider thinking")
					}
				} else if !present || options["enable_thinking"] != (mode == "on") {
					t.Error("explicit thinking option missing or changed")
				}
				_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{}"},"finish_reason":"stop"}]}`))
			}))
			defer server.Close()
			c := &client{endpoint: server.URL, http: server.Client(), thinking: mode}
			if _, _, err := c.GenerateJSON(context.Background(), llm.JSONRequest{}); err != nil {
				t.Fatal(err)
			}
		})
	}
}
func TestClientRejectsTruncationAndDoesNotEchoErrors(t *testing.T) {
	for _, status := range []int{200, 403, 429} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				if status == 200 {
					_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{}"},"finish_reason":"length"}]}`))
				} else {
					_, _ = w.Write([]byte(`secret echo`))
				}
			}))
			defer server.Close()
			c := &client{endpoint: server.URL, token: "test", http: server.Client()}
			_, _, err := c.GenerateJSON(context.Background(), llm.JSONRequest{})
			if err == nil || strings.Contains(err.Error(), "secret") || len(c.calls) != 1 {
				t.Fatal("unsafe failure result", err)
			}
		})
	}
}
func TestScoringChecksKindsAndNoAnswerIndependently(t *testing.T) {
	tc := testCase{Gold: gold{Verdicts: map[string]string{"r1": "hit", "r2": "miss"}, ContradictionKinds: []string{"source"}}}
	o := &learning.JudgeResponse{Points: []learning.PointVerdict{{ID: "r1", Verdict: "hit"}, {ID: "r2", Verdict: "miss"}}, NoAnswer: true}
	s := score(tc, o)
	if s["verdict_correct"] != 2 || s["no_answer_correct"] != false || s["contradiction_kinds_correct"] != false {
		t.Fatal(s)
	}
}

func TestClientRecordsQuotaCodeWithoutProviderMessage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "60")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"errors":[{"code":3036,"message":"private request echo"}]}`))
	}))
	defer server.Close()
	c := &client{endpoint: server.URL, http: server.Client()}
	_, _, err := c.GenerateJSON(context.Background(), llm.JSONRequest{})
	if err == nil || len(c.calls) != 1 || len(c.calls[0].ErrorCodes) != 1 || c.calls[0].ErrorCodes[0] != 3036 || c.calls[0].RetryAfter != 60 || c.calls[0].ErrorCategory != "daily_quota" {
		t.Fatal("quota diagnostics lost", err)
	}
	raw, _ := json.Marshal(c.calls)
	if strings.Contains(string(raw), "private request echo") {
		t.Fatal("provider message leaked")
	}
}

func TestClientClassifiesUndocumentedCodeFromMessage(t *testing.T) {
	for _, tc := range []struct{ message, category string }{
		{"Daily free allocation exhausted; private request echo", "daily_quota"},
		{"Service temporarily at capacity; private request echo", "capacity"},
	} {
		t.Run(tc.category, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(http.StatusTooManyRequests)
				_ = json.NewEncoder(w).Encode(map[string]any{"errors": []any{map[string]any{"code": 4006, "message": tc.message}}})
			}))
			defer server.Close()
			c := &client{endpoint: server.URL, http: server.Client()}
			_, _, _ = c.GenerateJSON(context.Background(), llm.JSONRequest{})
			if len(c.calls) != 1 || c.calls[0].ErrorCategory != tc.category {
				t.Fatal("error category lost")
			}
			raw, _ := json.Marshal(c.calls)
			if strings.Contains(string(raw), "private request echo") {
				t.Fatal("provider message leaked")
			}
		})
	}
}
