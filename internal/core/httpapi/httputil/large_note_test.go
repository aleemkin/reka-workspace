package httputil

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aleemkin/reka/internal/contracts/learning"
)

func TestEscapedFiveMegabyteNoteFitsUploadEnvelope(t *testing.T) {
	// JSON can expand one permitted UTF-8 byte into six escaped bytes.
	content := strings.Repeat("\x01", learning.MaxContentBytes)
	if err := learning.ValidateContent(content); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{"notes": []any{map[string]string{"path": "escaped.md", "content": content}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(body) <= DefaultMaxBodyBytes || len(body) >= 32<<20 {
		t.Fatal("fixture does not exercise the large-note envelope")
	}
	var input struct {
		Notes []struct {
			Content string `json:"content"`
		} `json:"notes"`
	}
	request := httptest.NewRequest("POST", "/api/v1/vaults/v/sync/notes", strings.NewReader(string(body)))
	if err = DecodeJSONWithLimit(httptest.NewRecorder(), request, &input, 32<<20); err != nil {
		t.Fatal(err)
	}
	if len(input.Notes) != 1 || input.Notes[0].Content != content {
		t.Fatal("large upload changed source content")
	}
}
