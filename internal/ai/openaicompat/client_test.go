package openaicompat

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStreamSendsDeepSeekThinkingMediumAndMaxTokens(t *testing.T) {
	var seen struct {
		Model           string            `json:"model"`
		MaxTokens       int               `json:"max_tokens"`
		Thinking        map[string]string `json:"thinking"`
		ReasoningEffort string            `json:"reasoning_effort"`
		ResponseFormat  map[string]string `json:"response_format"`
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&seen); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"model\":\"deepseek-flash\",\"choices\":[{\"delta\":{\"content\":\"{\\\"ok\\\":true}\"},\"finish_reason\":\"stop\"}]}\n\n")
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":12,\"completion_tokens\":34}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()

	res, err := Stream(t.Context(), server.Client(), server.URL, "deepseek", "deepseek-flash", "medium", "k", "sys", nil, 65536, true, nil)
	if err != nil {
		t.Fatalf("Stream error: %v", err)
	}
	if seen.Model != "deepseek-flash" || seen.MaxTokens != 65536 || seen.Thinking["type"] != "enabled" ||
		seen.ReasoningEffort != "medium" || seen.ResponseFormat["type"] != "json_object" {
		t.Fatalf("unexpected DeepSeek request payload: %+v", seen)
	}
	if res.Text != `{"ok":true}` || res.Input != 12 || res.Output != 34 {
		t.Fatalf("unexpected stream result: %+v", res)
	}
}
