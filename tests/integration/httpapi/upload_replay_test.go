package httpapi_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/platform/jobs"
	"github.com/aleemkin/reka/internal/practice"
	"github.com/aleemkin/reka/internal/speech"
	"github.com/aleemkin/reka/internal/testkit"
	"github.com/aleemkin/reka/internal/testkit/fakes"
)

func TestMissingRecordingAfterAcceptanceCanBeRetried(t *testing.T) {
	f := newHTTPFixture(t)
	const vault = "recordings"
	f.json(t, "POST", "/api/v1/vaults", map[string]string{"vault_id": vault, "name": "Recordings"}, nil)
	testkit.NewLearning(t, f.repositories.DB()).InVault(vault).BuildQuestion()
	var question practice.NextPracticeItemResponse
	f.json(t, "POST", "/api/v1/vaults/"+vault+"/practice/acquire", map[string]any{}, &question)
	path, payload := f.grantRecording(t, question.AttemptID, fakes.ToneWAV())
	if response := f.doRequest(http.MethodPost, path, payload, true); response.Code != http.StatusAccepted {
		t.Fatal(response.Body.String())
	}

	queue := f.repositories.NewJobQueue()
	runner := jobs.NewRunner(queue)
	runner.Pools = [3]int{0, 0, 1}
	practice.RegisterTranscription(runner, f.repositories, queue, &fakes.Recordings{}, speech.NewService(f.asr), f.clock)
	runner.Start(t.Context())
	testkit.RequireNoError(t, runner.StartError())
	t.Cleanup(func() { runner.Stop(context.Background()) })
	attempt := "/api/v1/attempts/" + question.AttemptID
	var status practice.AttemptStatusResult
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		f.json(t, http.MethodGet, attempt+"/status?wait=0", nil, &status)
		if status.CanRerecord {
			break
		}
	}
	if !status.CanRerecord || status.Status != "failed" || f.asr.Calls.Load() != 0 {
		t.Fatalf("missing audio dispatched or failed to resolve: %+v", status)
	}
	if response := f.doRequest(http.MethodPost, attempt+"/recording/retry", nil, true); response.Code != http.StatusNoContent {
		t.Fatalf("reopen: %d %s", response.Code, response.Body.String())
	}
	if response := f.doRequest(http.MethodPost, path, payload, true); response.Code != http.StatusConflict {
		t.Fatalf("superseded authorization confirmed: %d", response.Code)
	}
}
