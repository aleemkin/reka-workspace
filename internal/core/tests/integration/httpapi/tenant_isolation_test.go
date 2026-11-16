package httpapi_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/service/sync"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
)

func (fixture *httpFixture) assertTenantIsolation(t *testing.T, vaultID, noteID, attemptID, evaluationID string) {
	t.Helper()
	ctx, router, token := fixture.ctx, fixture.router, fixture.token
	authSvc, vaultRepo, noteRepo, attemptRepo := fixture.authService, fixture.repositories.Vaults(), fixture.repositories.Notes(), fixture.repositories.Attempts()
	vaultSvc, doReq := fixture.vaultService, fixture.doRequest
	nowMS := fixture.clock.Now().UnixMilli()
	// Every ID-bearing route hides foreign, missing, and ownerless resources.
	_, otherToken, err := authSvc.CreateUserWithToken(context.Background(), "foreign@local", "Other", "foreign")
	if err != nil {
		t.Fatal(err)
	}
	otherVault := "foreign-vault"
	rec := requestWithToken(router, "POST", "/api/v1/vaults", []byte(`{"vault_id":"`+otherVault+`","name":"Foreign"}`), otherToken)
	if rec.Code != http.StatusOK {
		t.Fatalf("foreign-owned vault: %d %s", rec.Code, rec.Body.String())
	}
	for _, owner := range []struct{ token, vaultID string }{{token, vaultID}, {otherToken, otherVault}} {
		rec := requestWithToken(router, "GET", "/api/v1/vaults", nil, owner.token)
		var listed struct {
			Vaults []knowledge.Vault `json:"vaults"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
			t.Fatal(err)
		}
		if rec.Code != http.StatusOK || len(listed.Vaults) != 1 || listed.Vaults[0].ID != owner.vaultID {
			t.Fatalf("vault listing isolation: %d %+v", rec.Code, listed)
		}
	}
	fixture.json(t, "GET", "/api/v1/vaults/"+vaultID, nil, nil)
	if err := vaultRepo.UpsertVault(context.Background(), "unowned", "Unassigned", nowMS); err != nil {
		t.Fatal(err)
	}
	unownedNote := &knowledge.Note{ID: "unowned-note", VaultID: "unowned", Path: "unowned.md", Title: "Unowned", Lifecycle: "active", Importance: "core", KnowledgeState: "unseen", LastSeenAt: nowMS, UpdatedAt: nowMS}
	if err := noteRepo.UpsertNote(ctx, unownedNote); err != nil {
		t.Fatal(err)
	}
	unownedAttempt, err := attemptRepo.GetAttemptByID(ctx, attemptID)
	if err != nil {
		t.Fatal(err)
	}
	unownedAttempt.ID = "unowned-attempt"
	unownedAttempt.IdempotencyKey = nil
	unownedAttempt.VaultID = "unowned"
	unownedAttempt.NoteID = unownedNote.ID
	if err := attemptRepo.InsertAttempt(ctx, unownedAttempt); err != nil {
		t.Fatal(err)
	}
	vaultRoutes := []struct{ method, suffix string }{
		{"GET", ""}, {"PATCH", "/settings"}, {"POST", "/sync/manifest"}, {"POST", "/sync/notes"}, {"POST", "/notes/rename"}, {"DELETE", "/notes?path=Bio/Plant.md"}, {"GET", "/notes"}, {"GET", "/concepts"}, {"POST", "/practice/acquire"}, {"GET", "/practice/pending"}, {"GET", "/practice/summary"}, {"GET", "/practice/history"}, {"GET", "/analytics"},
	}
	for _, route := range vaultRoutes {
		for _, vaultID := range []string{vaultID, "missing", "unowned"} {
			body := &deniedBody{}
			req := httptest.NewRequest(route.method, "/api/v1/vaults/"+vaultID+route.suffix, body)
			req.Header.Set("Authorization", "Bearer "+otherToken)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != http.StatusNotFound || body.read {
				t.Errorf("%s %s: code=%d bodyRead=%v", route.method, req.URL.Path, response.Code, body.read)
			}
		}
	}
	for _, prefix := range []string{"/api/v1/notes/"} {
		for _, id := range []string{noteID, "missing", unownedNote.ID} {
			body := &deniedBody{}
			req := httptest.NewRequest("PATCH", prefix+id, body)
			req.Header.Set("Authorization", "Bearer "+otherToken)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != http.StatusNotFound || body.read {
				t.Errorf("PATCH %s: code=%d bodyRead=%v", req.URL.Path, response.Code, body.read)
			}
		}
	}
	for _, id := range []string{noteID, "missing", unownedNote.ID} {
		response := requestWithToken(router, "GET", "/api/v1/notes/"+id+"/content", nil, otherToken)
		if response.Code != http.StatusNotFound {
			t.Errorf("foreign/missing content: %d %s", response.Code, response.Body.String())
		}
	}
	for _, id := range []string{noteID, "missing", unownedNote.ID} {
		response := requestWithToken(router, "POST", "/api/v1/notes/"+id+"/extraction/retry", nil, otherToken)
		if response.Code != http.StatusNotFound {
			t.Errorf("foreign/missing extraction retry: %d %s", response.Code, response.Body.String())
		}
	}

	for _, suffix := range []string{"/audio", "/status", "/evaluation"} {
		for _, id := range []string{attemptID, "missing", unownedAttempt.ID} {
			method := "GET"
			if suffix == "/audio" {
				method = "POST"
			}
			body := &deniedBody{}
			req := httptest.NewRequest(method, "/api/v1/attempts/"+id+suffix, body)
			req.Header.Set("Authorization", "Bearer "+otherToken)
			if suffix == "/audio" {
				req.ContentLength = 33 << 20
			}
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			if response.Code != http.StatusNotFound || body.read {
				t.Errorf("%s %s: code=%d bodyRead=%v", method, req.URL.Path, response.Code, body.read)
			}
		}
	}
	for _, id := range []string{evaluationID, "missing"} {
		response := doReq("POST", "/api/v1/evaluations/"+id+"/flag", []byte(`{"reason":"other"}`), false)
		if response.Code != http.StatusUnauthorized {
			t.Errorf("unauthenticated flag code=%d", response.Code)
		}
		request := httptest.NewRequest("POST", "/api/v1/evaluations/"+id+"/flag", strings.NewReader(`{"reason":"other"}`))
		request.Header.Set("Authorization", "Bearer "+otherToken)
		response = httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != http.StatusNotFound {
			t.Errorf("foreign/missing flag code=%d body=%s", response.Code, response.Body.String())
		}
	}
	// A forged create/upsert cannot rename a vault belonging to another tenant.
	forged := httptest.NewRequest("POST", "/api/v1/vaults", strings.NewReader(`{"vault_id":"`+vaultID+`","name":"Hijacked"}`))
	forged.Header.Set("Authorization", "Bearer "+otherToken)
	forgedResponse := httptest.NewRecorder()
	router.ServeHTTP(forgedResponse, forged)
	if forgedResponse.Code != http.StatusNotFound {
		t.Errorf("foreign upsert code=%d", forgedResponse.Code)
	}
	owned, err := vaultSvc.GetVault(ctx, vaultID)
	if err != nil || owned.Name != "Biology" {
		t.Fatalf("foreign upsert changed owner data: %+v %v", owned, err)
	}
	// The same hidden-resource response wins even when audio capacity is full.
	entered, release := make(chan struct{}), make(chan struct{})
	blocked := httptest.NewRequest("POST", "/api/v1/attempts/"+attemptID+"/audio", &blockingAudioBody{entered: entered, release: release})
	blocked.Header.Set("Authorization", "Bearer "+token)
	done := make(chan struct{})
	go func() { defer close(done); router.ServeHTTP(httptest.NewRecorder(), blocked) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("owner upload did not reach bounded body read")
	}
	denied := httptest.NewRequest("POST", "/api/v1/attempts/"+attemptID+"/audio", &deniedBody{})
	denied.Header.Set("Authorization", "Bearer "+otherToken)
	deniedResponse := httptest.NewRecorder()
	router.ServeHTTP(deniedResponse, denied)
	close(release)
	<-done
	if deniedResponse.Code != http.StatusNotFound {
		t.Fatalf("capacity leaked inaccessible attempt: code=%d", deniedResponse.Code)
	}
	// Owner mutations continue to work after denial checks, preserving note identity.
	var renamed sync.RenameResponse
	fixture.json(t, "POST", "/api/v1/vaults/"+vaultID+"/notes/rename", map[string]string{"old_path": "Bio/Plant.md", "new_path": "Bio/Renamed.md"}, &renamed)
	if renamed.Path != "Bio/Renamed.md" || renamed.NoteID != noteID {
		t.Fatalf("renamed note: %+v", renamed)
	}
	fixture.json(t, "DELETE", "/api/v1/vaults/"+vaultID+"/notes?path=Bio/Renamed.md", nil, nil)
	archived, err := noteRepo.GetNoteByID(ctx, noteID)
	var allNotes struct {
		Notes []knowledge.Note `json:"notes"`
	}
	fixture.json(t, "GET", "/api/v1/vaults/"+vaultID+"/notes?lifecycle=all", nil, &allNotes)
	if len(allNotes.Notes) != 1 || allNotes.Notes[0].Lifecycle != "archived" {
		t.Fatalf("archived library: %+v", allNotes)
	}
	if err != nil || archived == nil || archived.Lifecycle != "archived" {
		t.Fatalf("archived note: %+v %v", archived, err)
	}

}

type deniedBody struct{ read bool }

func (b *deniedBody) Read([]byte) (int, error) { b.read = true; return 0, io.EOF }
func (*deniedBody) Close() error               { return nil }

type blockingAudioBody struct {
	entered chan struct{}
	release chan struct{}
}

func (b *blockingAudioBody) Read([]byte) (int, error) {
	select {
	case <-b.entered:
	default:
		close(b.entered)
	}
	<-b.release
	return 0, io.EOF
}
func (*blockingAudioBody) Close() error { return nil }
