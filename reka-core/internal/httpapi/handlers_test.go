// Package httpapi defines HTTP routing, middleware, and request dispatching for reka-server.
//
// File handlers_test.go tests HTTP route registrations, status codes, and error formatting.
package httpapi_test

import (
	"encoding/json"
	"math"
	"net/http"
	"testing"

	"github.com/aleemkin/reka-core/internal/service/practice"
	"github.com/aleemkin/reka-core/internal/service/sync"
	"github.com/aleemkin/reka-core/internal/speech/audio"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	storepractice "github.com/aleemkin/reka-core/internal/store/practice"
)

func TestFullHTTPAPILifecycle(t *testing.T) {
	fixture := newHTTPFixture(t)
	doReq := fixture.doRequest
	ctx := fixture.ctx
	evalRepo := fixture.evaluationRepository
	nowMS := fixture.clock.Now().UnixMilli()

	// 1. Check Unauthenticated Request Fails
	rec := doReq(http.MethodGet, "/api/v1/vaults/v1", nil, false)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 unauthorized without token, got %d", rec.Code)
	}

	// 2. Healthz should succeed without auth
	rec = doReq(http.MethodGet, "/healthz", nil, false)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /healthz, got %d", rec.Code)
	}

	// 3. Create Vault
	vaultReq, _ := json.Marshal(map[string]string{"name": "Biology"})
	rec = doReq(http.MethodPost, "/api/v1/vaults", vaultReq, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("create vault failed: %d: %s", rec.Code, rec.Body.String())
	}
	var vResp struct {
		Vault knowledge.Vault `json:"vault"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &vResp)
	vaultID := vResp.Vault.ID

	// 4. Update Vault Settings
	patchReq, _ := json.Marshal(map[string]any{"desired_retention": 0.85})
	rec = doReq(http.MethodPatch, "/api/v1/vaults/"+vaultID+"/settings", patchReq, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("patch settings failed: %d: %s", rec.Code, rec.Body.String())
	}

	// 5. Sync Manifest
	manReq, _ := json.Marshal(sync.ManifestRequest{
		Notes: []sync.ManifestNote{
			{Path: "Bio/Plant.md", RawHash: "hash123", Mtime: 1000, Enrolled: true},
		},
	})
	rec = doReq(http.MethodPost, "/api/v1/vaults/"+vaultID+"/sync/manifest", manReq, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("sync manifest failed: %d: %s", rec.Code, rec.Body.String())
	}

	// 6. Sync Notes Upload
	isEnrolled := true
	uploadReq, _ := json.Marshal(map[string]any{
		"notes": []sync.NoteUploadItem{
			{
				Path:     "Bio/Plant.md",
				Content:  "# Plant Biology\nPhotosynthesis converts light into chemical energy.",
				Mtime:    1000,
				Enrolled: &isEnrolled,
			},
		},
	})
	rec = doReq(http.MethodPost, "/api/v1/vaults/"+vaultID+"/sync/notes", uploadReq, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("sync notes upload failed: %d: %s", rec.Code, rec.Body.String())
	}

	// 6b. Verify the note listing endpoint
	recNotes := doReq(http.MethodGet, "/api/v1/vaults/"+vaultID+"/notes", nil, true)
	if recNotes.Code != http.StatusOK {
		t.Fatalf("GET /notes endpoint failed: %d: %s", recNotes.Code, recNotes.Body.String())
	}

	noteID := fixture.seedPractice(t, vaultID)

	// 8. Practice: Start session
	startReq, _ := json.Marshal(practice.StartPracticeRequest{})
	rec = doReq(http.MethodPost, "/api/v1/vaults/"+vaultID+"/practice/start", startReq, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("start practice failed: %d: %s", rec.Code, rec.Body.String())
	}
	var startResp practice.StartPracticeResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &startResp)
	if startResp.Limits.TotalAvailable != 1 {
		t.Fatalf("expected 1 item available in start response, got %+v", startResp.Limits)
	}

	// 8b. Practice: Get summary
	rec = doReq(http.MethodGet, "/api/v1/vaults/"+vaultID+"/practice/summary", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("get practice summary failed: %d: %s", rec.Code, rec.Body.String())
	}
	var sumResp practice.QueueLimits
	_ = json.Unmarshal(rec.Body.Bytes(), &sumResp)
	if sumResp.TotalAvailable != 1 {
		t.Fatalf("expected 1 item available in summary response, got %+v", sumResp)
	}

	// 9. Practice: Get next item
	rec = doReq(http.MethodGet, "/api/v1/vaults/"+vaultID+"/practice/next", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("get next practice failed: %d: %s", rec.Code, rec.Body.String())
	}
	var nextResp practice.NextPracticeItemResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &nextResp)
	if nextResp.Done {
		t.Fatal("expected item from practice next")
	}
	if nextResp.Limits.TotalAvailable != 1 {
		t.Fatalf("expected limits in next response, got %+v", nextResp.Limits)
	}

	// 10. Attempt Audio Upload (encode 1s WAV)
	samples := make([]float32, 16000)
	for i := 2000; i < 14000; i++ {
		tSec := float64(i) / 16000.0
		samples[i] = float32(0.5 * math.Sin(2.0*math.Pi*440.0*tSec))
	}
	wavBytes, err := audio.EncodeWAV(samples, 16000)
	if err != nil {
		t.Fatalf("EncodeWAV: %v", err)
	}

	rec = doReq(http.MethodPost, "/api/v1/attempts/"+nextResp.AttemptID+"/audio", wavBytes, true)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("attempt audio upload failed: %d: %s", rec.Code, rec.Body.String())
	}

	if err := evalRepo.InsertEvaluation(ctx, &storepractice.Evaluation{ID: "eval_123", AttemptID: nextResp.AttemptID, Version: 1, IsCurrent: true, Overall: "correct", Rating: 3, RatingSource: "policy", ContradictionKind: "none", MisconceptionTags: "[]", Detail: "{}", CreatedAt: nowMS}); err != nil {
		t.Fatal(err)
	}

	// 11. Flag Evaluation
	flagReq, _ := json.Marshal(map[string]string{
		"reason": "wrong_evaluation",
		"note":   "Answer was correct",
	})
	rec = doReq(http.MethodPost, "/api/v1/evaluations/eval_123/flag", flagReq, true)
	if rec.Code != http.StatusCreated {
		t.Fatalf("flag evaluation failed: %d: %s", rec.Code, rec.Body.String())
	}

	// 12. Practice History feed
	rec = doReq(http.MethodGet, "/api/v1/vaults/"+vaultID+"/practice/history", nil, true)
	if rec.Code != http.StatusOK {
		t.Fatalf("practice history failed: %d: %s", rec.Code, rec.Body.String())
	}
	fixture.assertTenantIsolation(t, vaultID, noteID, nextResp.AttemptID)

}
