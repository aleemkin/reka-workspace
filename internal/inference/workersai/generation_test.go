package workersai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/contracts/invocation"
	"github.com/aleemkin/reka/internal/inference/provider"
)

const chatOK = `{"model":"@cf/qwen/qwen3.8-27b","choices":[{"message":{"content":"{\"ok\":true}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1310,"completion_tokens":1403,"neurons":461.2}}`

// cloudflare answers per account; the token identifies the account.
func cloudflare(t *testing.T, answers map[string]func(http.ResponseWriter)) (*httptest.Server, *[]string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		account := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer token-")
		mu.Lock()
		seen = append(seen, account)
		mu.Unlock()
		if !strings.HasSuffix(r.URL.Path, "/ai/v1/chat/completions") {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["response_format"].(map[string]any)["type"] != "json_object" || body["stream"] != false {
			t.Errorf("request is not JSON mode: %v", body)
		}
		answer, ok := answers[account]
		if !ok {
			t.Errorf("unexpected account %q", account)
			w.WriteHeader(500)
			return
		}
		answer(w)
	}))
	t.Cleanup(server.Close)
	return server, &seen
}

func reply(status int, body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.WriteHeader(status)
		w.Write([]byte(body))
	}
}

func request() provider.GenerateRequest {
	return provider.GenerateRequest{Identity: invocation.Identity{TenantID: "owner", JobID: "job", Purpose: "extract_note", TariffVersion: "v1"}, Model: "@cf/qwen/qwen3.8-27b", SystemInstruction: "system", Prompt: "note", MaxTokens: 1000}
}

func TestGenerateSettlesReportedNeurons(t *testing.T) {
	server, _ := cloudflare(t, map[string]func(http.ResponseWriter){"a": reply(200, chatOK)})
	admission := newAdmission("a")
	g, _ := NewGenerator(mustClient(t, server.URL, "a"), admission, 400)
	out, err := g.GenerateContent(context.Background(), request())
	if err != nil {
		t.Fatal(err)
	}
	if out.Content != `{"ok":true}` || out.Neurons != 462 || out.InputTokens != 1310 || out.OutputTokens != 1403 || out.FinishReason != "stop" {
		t.Fatalf("unexpected response: %+v", out)
	}
	r := admission.reserved[0]
	if r.Task != "extract_note" || r.EstimatedNeurons != 402 /* ceil((10 bytes / 3 + 1000 tokens) × 0.4) */ {
		t.Fatalf("unexpected reservation: %+v", r)
	}
	if admission.settled[r.ID] != "success" || admission.usage[r.ID].Neurons != 462 || !admission.usage[r.ID].Known {
		t.Fatalf("usage not settled: %+v", admission.usage[r.ID])
	}
}

func TestGenerateFailsOverOnAccountProblems(t *testing.T) {
	for name, failure := range map[string]func(http.ResponseWriter){
		"authentication": reply(401, `{"errors":[{"code":10000,"message":"Authentication error"}]}`),
		"rate limit":     reply(429, `{"errors":[{"code":3001,"message":"rate limit"}]}`),
		"capacity":       reply(400, `{"errors":[{"code":3040,"message":"Capacity temporarily exceeded"}]}`),
		"daily quota":    reply(429, `{"errors":[{"code":3036,"message":"daily free allocation exceeded"}]}`),
		"server error":   reply(503, `upstream down`),
	} {
		t.Run(name, func(t *testing.T) {
			server, seen := cloudflare(t, map[string]func(http.ResponseWriter){"a": failure, "b": reply(200, chatOK)})
			admission := newAdmission("a", "b")
			g, _ := NewGenerator(mustClient(t, server.URL, "a", "b"), admission, 400)
			if _, err := g.GenerateContent(context.Background(), request()); err != nil {
				t.Fatal(err)
			}
			if strings.Join(*seen, ",") != "a,b" || admission.failures["a"] == "" {
				t.Fatalf("calls=%v failures=%v", *seen, admission.failures)
			}
			first, second := admission.reserved[0], admission.reserved[1]
			if first.ID == second.ID || admission.settled[first.ID] != "failed" || admission.settled[second.ID] != "success" || len(second.ExcludeAccounts) != 1 {
				t.Fatalf("attempts not recorded separately: %+v %v", admission.reserved, admission.settled)
			}
		})
	}
}

func TestGenerateDoesNotFailOverRequestProblems(t *testing.T) {
	for _, status := range []int{400, 408, 413} {
		server, seen := cloudflare(t, map[string]func(http.ResponseWriter){"a": reply(status, `{"errors":[{"code":5006,"message":"bad input with private prompt"}]}`), "b": reply(200, chatOK)})
		admission := newAdmission("a", "b")
		g, _ := NewGenerator(mustClient(t, server.URL, "a", "b"), admission, 400)
		_, err := g.GenerateContent(context.Background(), request())
		var api *APIError
		if !errors.As(err, &api) || api.Status != status || strings.Contains(err.Error(), "private") {
			t.Fatalf("status %d: %v", status, err)
		}
		if len(*seen) != 1 || len(admission.failures) != 0 || admission.settled[admission.reserved[0].ID] != "failed" {
			t.Fatalf("status %d moved accounts or was not settled: %v %v", status, *seen, admission.settled)
		}
	}
}

func TestGenerateExhaustsAccountsThenDefers(t *testing.T) {
	server, _ := cloudflare(t, map[string]func(http.ResponseWriter){"a": reply(503, ""), "b": reply(503, "")})
	g, _ := NewGenerator(mustClient(t, server.URL, "a", "b"), newAdmission("a", "b"), 400)
	var retry *commerce.RetryError
	if _, err := g.GenerateContent(context.Background(), request()); !errors.As(err, &retry) {
		t.Fatalf("expected deferral, got %v", err)
	}
}

func TestTruncatedGenerationIsStillSettled(t *testing.T) {
	server, _ := cloudflare(t, map[string]func(http.ResponseWriter){"a": reply(200, `{"choices":[{"message":{"content":"{\"partial"},"finish_reason":"length"}],"usage":{"prompt_tokens":5,"completion_tokens":1000,"neurons":300}}`)})
	admission := newAdmission("a")
	g, _ := NewGenerator(mustClient(t, server.URL, "a"), admission, 400)
	out, err := g.GenerateContent(context.Background(), request())
	if err != nil || out.FinishReason != "length" {
		t.Fatalf("%+v %v", out, err)
	}
	if admission.usage[admission.reserved[0].ID].Neurons != 300 {
		t.Fatal("consumed neurons were not recorded")
	}
}

func TestInterruptedPaidCallIsUnknownAndNotSettled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, _, _ := w.(http.Hijacker).Hijack()
		conn.Close()
	}))
	defer server.Close()
	admission := newAdmission("a", "b")
	admission.checkpoints, admission.mode = true, commerce.ModeEnforced
	g, _ := NewGenerator(mustClient(t, server.URL, "a", "b"), admission, 400)
	if _, err := g.GenerateContent(context.Background(), request()); !errors.Is(err, commerce.ErrUnknownCall) {
		t.Fatalf("expected unknown outcome, got %v", err)
	}
	if len(admission.settled) != 0 || len(admission.reserved) != 1 {
		t.Fatalf("unknown call was settled or repeated: %v", admission.settled)
	}
}

func TestPaidCallReplaysCheckpointWithoutDispatch(t *testing.T) {
	stored, _ := json.Marshal(provider.GenerateResponse{Content: `{"replayed":true}`, Neurons: 5})
	admission := newAdmission("a")
	admission.checkpoints, admission.mode = true, commerce.ModeEnforced
	admission.latest = &commerce.Call{State: "success", Response: stored}
	g, _ := NewGenerator(mustClient(t, "http://127.0.0.1:1", "a"), admission, 400)
	out, err := g.GenerateContent(context.Background(), request())
	if err != nil || out.Content != `{"replayed":true}` || len(admission.reserved) != 0 {
		t.Fatalf("%+v %v reserved=%d", out, err, len(admission.reserved))
	}
}

func TestPaidRetryResumesAfterFailedAttempts(t *testing.T) {
	server, _ := cloudflare(t, map[string]func(http.ResponseWriter){"a": reply(200, chatOK)})
	admission := newAdmission("a")
	admission.checkpoints, admission.mode = true, commerce.ModeEnforced
	admission.latest = &commerce.Call{State: "failed", Attempt: 2}
	admission.calls["job/extract_note/upstream/3"] = &commerce.Call{State: "failed"}
	g, _ := NewGenerator(mustClient(t, server.URL, "a"), admission, 400)
	if _, err := g.GenerateContent(context.Background(), request()); err != nil {
		t.Fatal(err)
	}
	r := admission.reserved[0]
	if r.CallAttempt != 4 || r.CallGroup != "job/extract_note" || r.Identity.LogicalCallID != "job/extract_note/upstream/4" || len(r.ID) != 64 {
		t.Fatalf("resumed at the wrong attempt: %+v", r)
	}
}

func TestEnforcedBillingRequiresCheckpoints(t *testing.T) {
	admission := newAdmission("a")
	admission.mode = commerce.ModeEnforced
	g, _ := NewGenerator(mustClient(t, "http://127.0.0.1:1", "a"), admission, 400)
	if _, err := g.GenerateContent(context.Background(), request()); err == nil {
		t.Fatal("paid call without checkpoints accepted")
	}
}

func TestGenerateValidatesLimitsAndIdentity(t *testing.T) {
	g, _ := NewGenerator(mustClient(t, "http://127.0.0.1:1", "a"), newAdmission("a"), 400)
	for name, mutate := range map[string]func(*provider.GenerateRequest){
		"tokens":      func(r *provider.GenerateRequest) { r.MaxTokens = MaxTokens + 1 },
		"temperature": func(r *provider.GenerateRequest) { r.Temperature = 3 },
		"model":       func(r *provider.GenerateRequest) { r.Model = "" },
		"tenant":      func(r *provider.GenerateRequest) { r.TenantID = "" },
	} {
		r := request()
		mutate(&r)
		if _, err := g.GenerateContent(context.Background(), r); err == nil {
			t.Errorf("%s: invalid request accepted", name)
		}
	}
}

func TestMissingNeuronUsageDoesNotBecomeFree(t *testing.T) {
	body := `{"model":"m","choices":[{"message":{"content":"{}"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`
	server, _ := cloudflare(t, map[string]func(http.ResponseWriter){"a": reply(200, body)})
	admission := newAdmission("a")
	g, _ := NewGenerator(mustClient(t, server.URL, "a"), admission, 400)
	out, err := g.GenerateContent(context.Background(), request())
	if err != nil {
		t.Fatal(err)
	}
	id := admission.reserved[0].ID
	if out.UsageKnown || admission.usage[id].Known {
		t.Fatal("missing neurons reported as measured zero usage")
	}
}

func TestMalformedPaidResponseIsUnknownAndNotSettled(t *testing.T) {
	for _, body := range []string{`not-json`, `{"choices":[]}`} {
		t.Run(body, func(t *testing.T) {
			server, seen := cloudflare(t, map[string]func(http.ResponseWriter){"a": reply(200, body), "b": reply(200, chatOK)})
			admission := newAdmission("a", "b")
			admission.checkpoints, admission.mode = true, commerce.ModeEnforced
			g, _ := NewGenerator(mustClient(t, server.URL, "a", "b"), admission, 400)
			if _, err := g.GenerateContent(context.Background(), request()); !errors.Is(err, commerce.ErrUnknownCall) {
				t.Fatalf("malformed paid response: %v", err)
			}
			if len(admission.settled) != 0 || len(*seen) != 1 {
				t.Fatal("unknown outcome settled or failed over")
			}
		})
	}
}

func TestChatDisablesThinkingOnlyForListedModels(t *testing.T) {
	var mu sync.Mutex
	kwargs := map[string]any{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		mu.Lock()
		kwargs[body["model"].(string)] = body["chat_template_kwargs"]
		mu.Unlock()
		_, _ = w.Write([]byte(chatOK))
	}))
	defer server.Close()
	client := mustClient(t, server.URL, "a")
	client.DisableThinking("@cf/qwen/qwen3.8-27b")
	for _, model := range []string{"@cf/qwen/qwen3.8-27b", "@cf/google/gemma-4-26b-a4b-it"} {
		if _, err := client.Chat(context.Background(), "a", ChatRequest{Model: model, System: "s", User: "u", MaxTokens: 10}); err != nil {
			t.Fatalf("%s: %v", model, err)
		}
	}
	if got := kwargs["@cf/qwen/qwen3.8-27b"]; got == nil || got.(map[string]any)["enable_thinking"] != false {
		t.Fatalf("listed model kwargs = %v", got)
	}
	if got := kwargs["@cf/google/gemma-4-26b-a4b-it"]; got != nil {
		t.Fatalf("unlisted model must keep its default, got %v", got)
	}
}
