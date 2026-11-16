package httpapi_test

import (
	"bytes"
	"github.com/aleemkin/reka/internal/core/service/practice"
	"github.com/aleemkin/reka/internal/core/testkit"
	"net/http"
	"testing"
)

func TestAcceptedUploadReplayDoesNotTranscribeOrEnqueueAgain(t *testing.T) {
	f := newHTTPFixture(t)
	vault := "replay-vault"
	f.json(t, "POST", "/api/v1/vaults", map[string]string{"vault_id": vault, "name": "Replay"}, nil)
	testkit.NewLearning(t, f.repositories.DB()).InVault(vault).BuildQuestion()
	var question practice.NextPracticeItemResponse
	f.json(t, "POST", "/api/v1/vaults/"+vault+"/practice/acquire", map[string]any{}, &question)
	path := "/api/v1/attempts/" + question.AttemptID + "/audio"
	wav := toneWAV(t)
	first := f.doRequest("POST", path, wav, true)
	if first.Code != http.StatusAccepted {
		t.Fatal(first.Code, first.Body.String())
	}
	f.asr.LastPCMLen = 0
	replay := f.doRequest("POST", path, wav, true)
	if replay.Code != http.StatusAccepted || f.asr.LastPCMLen != 0 {
		t.Fatalf("replay transcribed: %d %d %s", replay.Code, f.asr.LastPCMLen, replay.Body.String())
	}
	var jobs int
	if err := f.repositories.DB().Reader().QueryRow("SELECT count(*) FROM jobs WHERE kind='evaluate_attempt'").Scan(&jobs); err != nil || jobs != 1 {
		t.Fatalf("duplicate evaluation: %d %v", jobs, err)
	}
	changed := bytes.Clone(wav)
	changed[len(changed)-1] ^= 1
	if response := f.doRequest("POST", path, changed, true); response.Code != http.StatusConflict {
		t.Fatal("different payload accepted", response.Code)
	}
}
