package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/service/sync"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
	"github.com/aleemkin/reka/internal/core/store/system"
	"github.com/aleemkin/reka/internal/core/testkit/fakes"
	"github.com/aleemkin/reka/internal/core/worker"
)

// A note whose extraction job gives up is reported as failed, and the user can
// queue exactly one fresh extraction for it.
func TestFailedExtractionIsVisibleAndRetryable(t *testing.T) {
	f := newHTTPFixture(t)
	base := "/api/v1/vaults/retry"
	f.json(t, "POST", "/api/v1/vaults", map[string]string{"vault_id": "retry", "name": "Retry"}, nil)
	var uploaded struct {
		Results []sync.NoteUploadResult `json:"results"`
	}
	f.json(t, "POST", base+"/sync/notes", map[string]any{"notes": []sync.NoteUploadItem{{Path: "Bio/Cell.md", Content: "Mitochondria produce ATP.", Mtime: 1}}}, &uploaded)
	noteID := uploaded.Results[0].NoteID
	retry := "/api/v1/notes/" + noteID + "/extraction/retry"
	state := func() string {
		t.Helper()
		var listed struct {
			Notes []knowledge.Note `json:"notes"`
		}
		f.json(t, "GET", base+"/notes", nil, &listed)
		return listed.Notes[0].ExtractionState
	}
	if got := state(); got != "pending" {
		t.Fatalf("new note state = %q", got)
	}
	if response := f.doRequest("POST", retry, nil, true); response.Code != http.StatusConflict {
		t.Fatalf("retry while pending: %d %s", response.Code, response.Body.String())
	}

	// The extraction job runs out of attempts and revivals.
	var job system.Job
	var payload string
	db := f.repositories.DB().Writer()
	if err := db.QueryRowContext(f.ctx, `UPDATE jobs SET status='dead' WHERE kind='extract_note' RETURNING id,kind,payload`).Scan(&job.ID, &job.Kind, &payload); err != nil {
		t.Fatal(err)
	}
	job.Payload = []byte(payload)
	service := worker.NewService(worker.Config{Store: f.repositories, LLMProvider: fakes.NewFakeProvider(), Clock: f.clock, JobQueue: jobs.NewJobQueue(f.repositories.Jobs())})
	service.ExtractionDied(f.ctx, job)
	if got := state(); got != "failed" {
		t.Fatalf("dead extraction state = %q", got)
	}

	response := f.doRequest("POST", retry, nil, true)
	var body map[string]string
	if response.Code != http.StatusAccepted || json.Unmarshal(response.Body.Bytes(), &body) != nil || body["extraction_state"] != "pending" {
		t.Fatalf("retry: %d %s", response.Code, response.Body.String())
	}
	if got := state(); got != "pending" {
		t.Fatalf("retried state = %q", got)
	}
	var queued, revivals int
	if err := db.QueryRowContext(f.ctx, `SELECT COUNT(*),COALESCE(MAX(max_revivals),0) FROM jobs WHERE kind='extract_note' AND status='queued'`).Scan(&queued, &revivals); err != nil || queued != 1 || revivals != 0 {
		t.Fatalf("retry jobs: queued=%d max_revivals=%d err=%v", queued, revivals, err)
	}
	if response := f.doRequest("POST", retry, nil, true); response.Code != http.StatusConflict {
		t.Fatalf("second retry: %d", response.Code)
	}
}
