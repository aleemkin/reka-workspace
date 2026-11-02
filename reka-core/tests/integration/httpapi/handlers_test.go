package httpapi_test

import (
	"net/http"
	"testing"

	"github.com/aleemkin/reka-core/internal/service/practice"
	"github.com/aleemkin/reka-core/internal/service/sync"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	storepractice "github.com/aleemkin/reka-core/internal/store/practice"
)

func TestFullHTTPAPILifecycle(t *testing.T) {
	fixture := newHTTPFixture(t)
	for _, route := range []struct {
		path          string
		authenticated bool
		status        int
	}{
		{"/api/v1/vaults/v1", false, http.StatusUnauthorized},
		{"/healthz", false, http.StatusOK},
		{"/api/v1/auth/me", true, http.StatusOK},
	} {
		rec := fixture.doRequest("GET", route.path, nil, route.authenticated)
		if rec.Code != route.status {
			t.Fatalf("GET %s: %d %s", route.path, rec.Code, rec.Body.String())
		}
	}
	var created struct {
		Vault knowledge.Vault `json:"vault"`
	}
	fixture.json(t, "POST", "/api/v1/vaults", map[string]string{"name": "Biology"}, &created)
	vaultID := created.Vault.ID
	if vaultID == "" {
		t.Fatal("create returned no vault ID")
	}
	base := "/api/v1/vaults/" + vaultID
	fixture.json(t, "PATCH", base+"/settings", map[string]any{"desired_retention": 0.85}, nil)
	var manifest sync.ManifestResponse
	fixture.json(t, "POST", base+"/sync/manifest", sync.ManifestRequest{Full: true, Notes: []sync.ManifestNote{{Path: "Bio/Plant.md", RawHash: "hash123", Mtime: 1000, Enrolled: true}}}, &manifest)
	if len(manifest.NeedUpload) != 1 || manifest.NeedUpload[0] != "Bio/Plant.md" {
		t.Fatalf("manifest: %+v", manifest)
	}
	enrolled := true
	var uploaded struct {
		Results []sync.NoteUploadResult `json:"results"`
	}
	fixture.json(t, "POST", base+"/sync/notes", map[string]any{"notes": []sync.NoteUploadItem{{Path: "Bio/Plant.md", Content: "# Plant Biology\nPhotosynthesis converts light into chemical energy.", Mtime: 1000, Enrolled: &enrolled}}}, &uploaded)
	if len(uploaded.Results) != 1 || uploaded.Results[0].Status != "created" {
		t.Fatalf("upload: %+v", uploaded)
	}
	var listed struct {
		Notes []knowledge.Note `json:"notes"`
	}
	fixture.json(t, "GET", base+"/notes", nil, &listed)
	if len(listed.Notes) != 1 || listed.Notes[0].Path != "Bio/Plant.md" || listed.Notes[0].ID != uploaded.Results[0].NoteID {
		t.Fatalf("uploaded note listing: %+v", listed)
	}
	noteID := listed.Notes[0].ID
	fixture.seedPractice(t, noteID)

	var started practice.StartPracticeResponse
	fixture.json(t, "POST", base+"/practice/start", practice.StartPracticeRequest{}, &started)
	var summary practice.QueueLimits
	fixture.json(t, "GET", base+"/practice/summary", nil, &summary)
	var next practice.NextPracticeItemResponse
	fixture.json(t, "GET", base+"/practice/next", nil, &next)
	if started.Limits.TotalAvailable != 1 || summary.TotalAvailable != 1 || next.Done || next.Limits.TotalAvailable != 1 {
		t.Fatalf("practice start=%+v summary=%+v next=%+v", started, summary, next)
	}
	rec := fixture.doRequest("POST", "/api/v1/attempts/"+next.AttemptID+"/audio", toneWAV(t), true)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("audio upload: %d %s", rec.Code, rec.Body.String())
	}
	evaluation := fixture.evaluate(t, next.AttemptID)
	rec = fixture.doRequest("POST", "/api/v1/evaluations/"+evaluation.ID+"/flag", []byte(`{"reason":"wrong_evaluation","note":"Answer was correct"}`), true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("flag evaluation: %d %s", rec.Code, rec.Body.String())
	}
	var history struct {
		Reviews []storepractice.PracticeHistoryEntry `json:"reviews"`
	}
	fixture.json(t, "GET", base+"/practice/history", nil, &history)
	if len(history.Reviews) != 1 || history.Reviews[0].NoteID != noteID || history.Reviews[0].QuestionText != "Explain photosynthesis" {
		t.Fatalf("persisted review absent from history: %+v", history.Reviews)
	}
	fixture.assertTenantIsolation(t, vaultID, noteID, next.AttemptID, evaluation.ID)
}
