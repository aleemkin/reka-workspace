package httpapi_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aleemkin/reka/internal/testkit"
)

func TestForeignResourcesAreHiddenBeforeReadingRequestBodies(t *testing.T) {
	f := newHTTPFixture(t)
	f.json(t, "POST", "/api/v1/vaults", map[string]string{"vault_id": "private", "name": "Private"}, nil)
	graph := testkit.NewLearning(t, f.repositories.DB()).InVault("private").BuildAttempt()
	_, other, err := f.authService.CreateUserWithToken(t.Context(), "other@local", "Other", "test")
	testkit.RequireNoError(t, err)

	for _, group := range []struct {
		prefix, id string
		routes     map[string][]string
	}{
		{"/api/v1/vaults/", graph.Vault.ID, map[string][]string{
			"GET":   {"", "/sync", "/notes", "/concepts", "/practice/pending", "/practice/summary", "/practice/history", "/analytics"},
			"POST":  {"/sync", "/practice/acquire"},
			"PATCH": {"/settings"},
		}},
		{"/api/v1/notes/", graph.Note.ID, map[string][]string{
			"GET": {"/content"}, "PATCH": {""}, "POST": {"/extraction/retry"},
		}},
		{"/api/v1/attempts/", graph.Attempt.ID, map[string][]string{
			"GET": {"/status", "/evaluation"}, "POST": {"/recording", "/recording/confirm", "/recording/retry"},
		}},
	} {
		for method, suffixes := range group.routes {
			for _, suffix := range suffixes {
				for _, id := range []string{group.id, "missing"} {
					path := group.prefix + id + suffix
					body := &deniedBody{}
					req := httptest.NewRequest(method, path, body)
					req.Header.Set("Authorization", "Bearer "+other)
					rec := httptest.NewRecorder()
					f.router.ServeHTTP(rec, req)
					if rec.Code != http.StatusNotFound || body.read {
						t.Errorf("%s %s: status=%d body read=%t", method, path, rec.Code, body.read)
					}
				}
			}
		}
	}

	upsert := requestWithToken(f.router, "POST", "/api/v1/vaults", []byte(`{"vault_id":"private","name":"Hijacked"}`), other)
	stored, err := f.repositories.Vaults().GetVault(f.ctx, graph.Vault.ID)
	if upsert.Code != http.StatusNotFound || err != nil || stored == nil || stored.Name != "Private" {
		t.Fatalf("foreign upsert: status=%d vault=%+v error=%v", upsert.Code, stored, err)
	}
}

type deniedBody struct{ read bool }

func (b *deniedBody) Read([]byte) (int, error) {
	b.read = true
	return 0, io.EOF
}
