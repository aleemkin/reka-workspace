package handlers_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/ai"
	"github.com/aleemkin/reka/internal/core/httpapi/handlers"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/core/testkit"
)

func newAIHandlerFixture(t *testing.T) (*testkit.Learning, func(context.Context, string, string, string) *httptest.ResponseRecorder) {
	t.Helper()
	f := testkit.NewLearning(t, testdb.Open(t)).BuildConcept()
	service, err := ai.New(f.Store.DB(), base64.StdEncoding.EncodeToString(make([]byte, 32)))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	handlers.RegisterAI(mux, service)
	call := func(ctx context.Context, method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx))
		return w
	}
	return f, call
}

func TestAIRecoveryRoutesPreserveOwnershipAndAcknowledgement(t *testing.T) {
	f, call := newAIHandlerFixture(t)
	_, err := f.Store.DB().Writer().Exec(`INSERT INTO ai_checkpoints(id,user_id,fingerprint,configuration,model,created_at) VALUES('unknown',$1,'fingerprint','{}','model',$2)`, f.User.ID, time.Now().Add(-time.Hour).UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	other := identity.WithPrincipal(f.Context, identity.Principal{UserID: "another-owner"})
	response := call(other, "GET", "/api/v1/ai/requests", "")
	if response.Code != 200 || strings.Contains(response.Body.String(), "unknown") {
		t.Fatalf("foreign checkpoint disclosed: %d %s", response.Code, response.Body.String())
	}
	response = call(f.Context, "GET", "/api/v1/ai/requests", "")
	var pending struct {
		Requests []ai.PendingRequest `json:"requests"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &pending); err != nil || response.Code != 200 || len(pending.Requests) != 1 || pending.Requests[0].ID != "unknown" {
		t.Fatalf("pending requests contract: %d %s %v", response.Code, response.Body.String(), err)
	}
	for _, test := range []struct {
		name   string
		ctx    context.Context
		body   string
		status int
	}{
		{"foreign", other, `{"accept_duplicate_usage":true}`, 404},
		{"missing acknowledgement", f.Context, `{}`, 400},
		{"invalid JSON", f.Context, `{`, 400},
		{"owner recovery", f.Context, `{"accept_duplicate_usage":true}`, 200},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := call(test.ctx, "POST", "/api/v1/ai/requests/unknown/recover", test.body)
			if response.Code != test.status {
				t.Fatalf("recovery: %d %s", response.Code, response.Body.String())
			}
		})
	}
	var count int
	if err := f.Store.DB().Reader().QueryRow(`SELECT COUNT(*) FROM ai_checkpoints WHERE id='unknown'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("recovered checkpoint remains: %d %v", count, err)
	}
}

func TestChatRoutesPreserveReplayStreamingAndPreStreamErrors(t *testing.T) {
	f, call := newAIHandlerFixture(t)
	body, _ := json.Marshal(map[string]string{"concept_id": f.Concept.ID})
	response := call(f.Context, "POST", "/api/v1/chats", string(body))
	var thread ai.Thread
	if err := json.Unmarshal(response.Body.Bytes(), &thread); err != nil || response.Code != 200 || thread.ID == "" {
		t.Fatalf("create thread: %d %s %v", response.Code, response.Body.String(), err)
	}
	const inputID = "message-1234567890"
	messageID := thread.ID + ":" + inputID
	_, err := f.Store.DB().Writer().Exec(`INSERT INTO chat_messages(id,thread_id,role,content,created_at) VALUES($1,$2,'user','Explain this.',1),($3,$2,'assistant','A saved explanation.',2)`, messageID, thread.ID, messageID+":answer")
	if err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/chats/" + thread.ID + "/messages"
	response = call(f.Context, "POST", path, `{"id":"`+inputID+`","content":"Explain this."}`)
	if response.Code != 200 || response.Header().Get("Content-Type") != "text/event-stream" || response.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("stream headers: %d %v", response.Code, response.Header())
	}
	for _, part := range []string{"event: ready\n", "event: delta\n", `"text":"A saved explanation."`, "event: done\n", messageID + ":answer"} {
		if !strings.Contains(response.Body.String(), part) {
			t.Fatalf("missing stream event %q: %s", part, response.Body.String())
		}
	}
	for _, test := range []struct {
		name   string
		ctx    context.Context
		body   string
		status int
	}{
		{"reused message", f.Context, `{"id":"` + inputID + `","content":"Changed content."}`, 409},
		{"foreign thread", identity.WithPrincipal(f.Context, identity.Principal{UserID: "another-owner"}), `{"id":"` + inputID + `","content":"Explain this."}`, 404},
		{"invalid input", f.Context, `{"id":"short","content":"Explain this."}`, 400},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := call(test.ctx, "POST", path, test.body)
			if response.Code != test.status || strings.Contains(response.Header().Get("Content-Type"), "event-stream") {
				t.Fatalf("error before streaming: %d %s", response.Code, response.Body.String())
			}
		})
	}
	// A missing provider connection occurs after admission and must remain an SSE error.
	response = call(f.Context, "POST", path, `{"id":"new-message-123456","content":"Explain this again."}`)
	if response.Code != 200 || !strings.Contains(response.Body.String(), "event: ready\n") || !strings.Contains(response.Body.String(), "event: error\n") || strings.Contains(response.Body.String(), "event: done\n") {
		t.Fatalf("stream error contract: %d %s", response.Code, response.Body.String())
	}
	if _, err := f.Store.DB().Writer().Exec(`UPDATE chat_threads SET expires_at=1 WHERE id=$1`, thread.ID); err != nil {
		t.Fatal(err)
	}
	response = call(f.Context, "GET", "/api/v1/chats/"+thread.ID, "")
	if response.Code != 404 {
		t.Fatalf("expired thread visible: %d %s", response.Code, response.Body.String())
	}
}
