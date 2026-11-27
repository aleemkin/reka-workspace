package httpapi_test

import (
	"encoding/json"
	"net/http"
	"testing"

	learningservice "github.com/aleemkin/reka/internal/knowledge/learning"
	system "github.com/aleemkin/reka/internal/platform/jobs/postgres"
	"github.com/aleemkin/reka/internal/testkit/fakes"
)

func TestFailedExtractionIsVisibleAndRetryable(t *testing.T) {
	f := newHTTPFixture(t)
	f.json(t, "POST", "/api/v1/vaults", map[string]string{"vault_id": "retry", "name": "Retry"}, nil)
	uploaded := f.syncNote(t, "retry", "Bio/Cell.md", "Mitochondria produce ATP.")
	retry := "/api/v1/notes/" + uploaded.NoteID + "/extraction/retry"
	var job system.Job
	var payload string
	db := f.repositories.DB().Writer()
	if err := db.QueryRowContext(f.ctx, `UPDATE river_job SET state='discarded',finalized_at=now() WHERE args->>'task'='extract_note' RETURNING id::text,args->>'task',args->>'payload'`).Scan(&job.ID, &job.Kind, &payload); err != nil {
		t.Fatal(err)
	}
	job.Payload = []byte(payload)
	service := learningservice.NewExtractionWorker(f.repositories, fakes.NewFakeProvider(), f.repositories.NewJobQueue(), f.clock, nil)
	service.ExtractionDied(f.ctx, job)
	response := f.doRequest("POST", retry, nil, true)
	var body map[string]string
	if response.Code != http.StatusAccepted || json.Unmarshal(response.Body.Bytes(), &body) != nil || body["extraction_state"] != "pending" {
		t.Fatalf("retry: %d %s", response.Code, response.Body.String())
	}
	var queued, attempts int
	if err := db.QueryRowContext(f.ctx, `SELECT COUNT(*),COALESCE(MAX(max_attempts),0) FROM river_job WHERE args->>'task'='extract_note' AND state IN ('available','scheduled')`).Scan(&queued, &attempts); err != nil || queued != 1 || attempts != 3 {
		t.Fatalf("retry jobs: queued=%d max_attempts=%d err=%v", queued, attempts, err)
	}
	if response := f.doRequest("POST", retry, nil, true); response.Code != http.StatusConflict {
		t.Fatalf("second retry: %d", response.Code)
	}
}
