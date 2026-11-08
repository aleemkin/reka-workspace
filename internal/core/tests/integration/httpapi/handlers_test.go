package httpapi_test

import (
	"net/http"
	"testing"

	"github.com/aleemkin/reka/internal/core/service/attempt"
	"github.com/aleemkin/reka/internal/core/service/practice"
	"github.com/aleemkin/reka/internal/core/service/sync"
	"github.com/aleemkin/reka/internal/core/service/vault"
	"github.com/aleemkin/reka/internal/core/store/cognitive"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
	storepractice "github.com/aleemkin/reka/internal/core/store/practice"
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
	enrolled := true
	fixture.json(t, "POST", base+"/sync/manifest", sync.ManifestRequest{Full: true, Notes: []sync.ManifestNote{{Path: "Bio/Plant.md", RawHash: "hash123", Mtime: 1000, Enrolled: &enrolled}}}, &manifest)
	if len(manifest.NeedUpload) != 1 || manifest.NeedUpload[0] != "Bio/Plant.md" {
		t.Fatalf("manifest: %+v", manifest)
	}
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
	var content vault.NoteContent
	fixture.json(t, "GET", "/api/v1/notes/"+noteID+"/content", nil, &content)
	if content.NoteID != noteID || content.RevisionID == "" || content.Content != "# Plant Biology\nPhotosynthesis converts light into chemical energy." || content.WordCount == 0 {
		t.Fatalf("note content contract: %+v", content)
	}
	var concepts struct {
		Concepts []cognitive.LibraryConcept `json:"concepts"`
		Next     string                     `json:"next_cursor"`
	}
	fixture.json(t, "GET", base+"/concepts?limit=1", nil, &concepts)
	if len(concepts.Concepts) != 1 || concepts.Concepts[0].NoteID != noteID || concepts.Concepts[0].NotePath != "Bio/Plant.md" || concepts.Concepts[0].Schedule.ConceptID != "c_test" || concepts.Next != "" {
		t.Fatalf("library concept/source contract: %+v", concepts)
	}
	fixture.json(t, "GET", base+"/concepts?cursor=c_test", nil, &concepts)
	if len(concepts.Concepts) != 0 {
		t.Fatalf("cursor repeated concept: %+v", concepts)
	}
	var filtered practice.NextPracticeItemResponse
	fixture.json(t, "GET", base+"/practice/next?note_ids=missing-note", nil, &filtered)
	if !filtered.Done {
		t.Fatalf("note filter escaped its scope: %+v", filtered)
	}

	var started practice.StartPracticeResponse
	fixture.json(t, "POST", base+"/practice/start", practice.StartPracticeRequest{}, &started)
	var summary practice.QueueLimits
	fixture.json(t, "GET", base+"/practice/summary", nil, &summary)
	var next practice.NextPracticeItemResponse
	fixture.json(t, "GET", base+"/practice/next?note_ids="+noteID, nil, &next)
	if started.Limits.TotalAvailable != 1 || summary.TotalAvailable != 1 || next.Done || next.Limits.TotalAvailable != 1 {
		t.Fatalf("practice start=%+v summary=%+v next=%+v", started, summary, next)
	}
	rec := fixture.doRequest("POST", "/api/v1/attempts/"+next.AttemptID+"/audio", toneWAV(t), true)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("audio upload: %d %s", rec.Code, rec.Body.String())
	}
	var status attempt.AttemptStatusResult
	fixture.json(t, "GET", "/api/v1/attempts/"+next.AttemptID+"/status?wait=0", nil, &status)
	if status.Transcript == "" || status.PipelineState != "transcribed" || status.Status != "processing" {
		t.Fatalf("accepted audio recovery: %+v", status)
	}
	evaluation := fixture.evaluate(t, next.AttemptID)
	var details attempt.EvaluationDetails
	fixture.json(t, "GET", "/api/v1/attempts/"+next.AttemptID+"/evaluation", nil, &details)
	if details.Evaluation == nil || details.ID != evaluation.ID || details.Transcript == "" || len(details.Rubric) == 0 || details.Review == nil || details.Review.IntervalDays <= 0 {
		t.Fatalf("feedback evidence/schedule: %+v", details)
	}
	var analytics storepractice.VaultAnalytics
	fixture.json(t, "GET", base+"/analytics", nil, &analytics)
	if analytics.TotalReviews != 1 || analytics.AvgStabilityDays <= 0 || len(analytics.Forecast7D) != 7 {
		t.Fatalf("analytics aggregates: %+v", analytics)
	}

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
