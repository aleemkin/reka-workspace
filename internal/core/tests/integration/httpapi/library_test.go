package httpapi_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	commerce "github.com/aleemkin/reka/internal/core/billing/accounting"
	"github.com/aleemkin/reka/internal/core/service/attempt"
	"github.com/aleemkin/reka/internal/core/store/cognitive"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
	"github.com/aleemkin/reka/internal/core/testkit"
)

func TestLibraryPaginationAndMissingContent(t *testing.T) {
	f := newHTTPFixture(t)
	f.json(t, "POST", "/api/v1/vaults", map[string]string{"vault_id": "library", "name": "Library"}, nil)
	for _, id := range []string{"a", "b", "c"} {
		graph := testkit.NewLearning(t, f.repositories.DB()).InVault("library")
		graph.Concept.ID = id
		graph.Concept.Key = id
		graph.ConceptVersion.Anchors = `[{"quote":"source evidence"}]`
		graph.Note.Path = "folder/" + id + ".md"
		if id == "c" {
			graph.Concept.Status = "retired"
		}
		graph.BuildConcept()
	}
	for _, page := range []struct{ cursor, id, next string }{{"", "a", "a"}, {"a", "b", ""}, {"b", "", ""}} {
		var body struct {
			Concepts []cognitive.LibraryConcept `json:"concepts"`
			Next     string                     `json:"next_cursor"`
		}
		path := "/api/v1/vaults/library/concepts?limit=1&cursor=" + page.cursor
		response := f.doRequest("GET", path, nil, true)
		if response.Code != 200 {
			t.Fatalf("concept page: %d %s", response.Code, response.Body.String())
		}
		if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		if response.Header().Get("Cache-Control") != "no-store" || body.Next != page.next {
			t.Fatalf("pagination/header: %+v", body)
		}
		if page.id == "" {
			if len(body.Concepts) != 0 {
				t.Fatal("retired or repeated concept returned")
			}
			continue
		}
		if len(body.Concepts) != 1 || body.Concepts[0].ID != page.id || body.Concepts[0].SourceRevisionID == "" || body.Concepts[0].Schedule.Stability != 1 {
			t.Fatalf("concept metadata: %+v", body)
		}
	}
	now := f.clock.Now().UnixMilli()
	note := &knowledge.Note{ID: "unpublished", VaultID: "library", Path: "empty.md", Title: "Empty", Lifecycle: "active", Importance: "core", KnowledgeState: "unseen", LastSeenAt: now, UpdatedAt: now}
	if err := f.repositories.Notes().UpsertNote(f.ctx, note); err != nil {
		t.Fatal(err)
	}
	for _, auth := range []bool{false, true} {
		response := f.doRequest("GET", "/api/v1/notes/unpublished/content", nil, auth)
		expected := http.StatusNotFound
		if !auth {
			expected = http.StatusUnauthorized
		}
		if response.Code != expected {
			t.Fatalf("unpublished content: %d", response.Code)
		}
	}
}

func TestTerminalEvaluationStatusDoesNotExposeWorkerErrors(t *testing.T) {
	f := newHTTPFixture(t)
	f.json(t, "POST", "/api/v1/vaults", map[string]string{"vault_id": "status", "name": "Status"}, nil)
	graph := testkit.NewLearning(t, f.repositories.DB()).InVault("status")
	graph.Attempt.Rev = 2
	graph.Attempt.Takes = 1
	graph.BuildAttempt()
	key := "eval:" + graph.Attempt.ID + ":1"
	// Status observes actual persisted worker state without leaking diagnostic text.
	_, err := f.repositories.DB().Writer().ExecContext(f.ctx, `INSERT INTO jobs(id,kind,priority,payload,dedupe_key,status,attempts,max_attempts,run_after,lease_until,last_error,created_at,updated_at) VALUES($1,'evaluate_attempt',0,$2,$3,'dead',8,8,0,0,'PRIVATE_PROVIDER_DIAGNOSTIC',1,1)`, "terminal-job", `{"attempt_id":"`+graph.Attempt.ID+`"}`, key)
	if err != nil {
		t.Fatal(err)
	}
	var state attempt.AttemptStatusResult
	response := f.doRequest("GET", "/api/v1/attempts/"+graph.Attempt.ID+"/status?wait=0", nil, true)
	if err = json.Unmarshal(response.Body.Bytes(), &state); err != nil {
		t.Fatal(err)
	}
	if response.Code != 200 || state.Status != "failed" || strings.Contains(response.Body.String(), "PRIVATE_PROVIDER_DIAGNOSTIC") {
		t.Fatalf("terminal status: %d %s", response.Code, response.Body.String())
	}
}

func TestMobilePricesContainOnlyPublicGatewayConfiguration(t *testing.T) {
	f := newHTTPFixture(t, httpOptions{commerce: &commerce.Config{Mode: commerce.ModeOff, Environment: "test", MerchantName: "Reka"}})
	var prices map[string]any
	f.json(t, "GET", "/api/v1/billing/prices", nil, &prices)
	if prices["gateway_key_id"] != "" || prices["payments_enabled"] != false || prices["environment"] != "test" {
		t.Fatalf("public checkout config: %+v", prices)
	}
	for _, name := range []string{"key_secret", "gateway_key_secret", "webhook_secret", "checkpoint_key"} {
		if _, ok := prices[name]; ok {
			t.Fatalf("secret exposed: %s", name)
		}
	}
}
