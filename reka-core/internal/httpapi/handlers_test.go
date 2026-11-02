// Package httpapi defines HTTP routing, middleware, and request dispatching for reka-server.
//
// File handlers_test.go tests HTTP route registrations, status codes, and error formatting.
package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"

	"strings"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/httpapi"
	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/service/attempt"
	"github.com/aleemkin/reka-core/internal/service/auth"
	"github.com/aleemkin/reka-core/internal/service/practice"
	"github.com/aleemkin/reka-core/internal/service/sync"
	"github.com/aleemkin/reka-core/internal/service/vault"
	"github.com/aleemkin/reka-core/internal/speech"
	"github.com/aleemkin/reka-core/internal/speech/asr"
	"github.com/aleemkin/reka-core/internal/speech/audio"
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"

	"github.com/aleemkin/reka-core/internal/store/knowledge"
	storepractice "github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func TestFullHTTPAPILifecycle(t *testing.T) {
	ctx := context.Background()
	serverID := "01JABCD1234567890ABCDEF012"

	db := testdb.Open(t)

	clock := model.RealClock{}
	idGen := model.NewULIDGen()
	authSvc := auth.NewService(storeAuth.NewAuthRepo(db), knowledge.NewVaultRepo(db), nil, idGen, clock)
	user, token, err := authSvc.CreateUserWithToken(ctx, "api@local", "API", "test")
	if err != nil {
		t.Fatal(err)
	}
	ctx = identity.WithPrincipal(ctx, identity.Principal{UserID: user.ID})

	vaultRepo := knowledge.NewVaultRepo(db)
	cardRepo := knowledge.NewCardRepo(db)
	conceptRepo := cognitive.NewConceptRepo(db)
	questionRepo := curriculum.NewQuestionRepo(db)
	practiceRepo := storepractice.NewPracticeRepo(db)
	attemptRepo := storepractice.NewAttemptRepo(db)
	evalRepo := storepractice.NewEvaluationRepo(db)
	reviewLogRepo := storepractice.NewReviewLogRepo(db)
	flagRepo := system.NewFlagRepo(db)
	jobRepo := system.NewJobRepo(db)

	jobQueue := jobs.NewJobQueue(jobRepo)
	broadcaster := attempt.NewBroadcaster()
	vaultLock := vault.NewLockManager()

	vaultSvc := vault.NewService(vaultRepo, clock)
	syncSvc := sync.NewService(db, vaultRepo, cardRepo, jobQueue, idGen, clock, nil)
	practiceSvc := practice.NewService(practiceRepo, questionRepo, attemptRepo, vaultRepo, reviewLogRepo, vaultLock)

	fakeASR := &asr.FakeASREngine{
		FixedTranscript: asr.MockTranscript("Photosynthesis produces oxygen."),
	}
	speechSvc := speech.NewService(fakeASR)
	attemptSvc := attempt.NewService(speechSvc, attemptRepo, evalRepo, flagRepo, broadcaster, jobQueue, idGen, clock)

	router := httpapi.NewRouter(httpapi.RouterConfig{
		ServerID:         serverID,
		AuthService:      authSvc,
		AudioConcurrency: 1,
		Version:          "v1.0.0",
		SPKIPin:          "pin123",
		Host:             "127.0.0.1",
		StartTime:        time.Now(),
		SpeechService:    speechSvc,
		VaultService:     vaultSvc,
		SyncService:      syncSvc,
		PracticeService:  practiceSvc,
		AttemptService:   attemptSvc,
	})

	doReq := func(method, path string, body []byte, auth bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewReader(body))
		if auth {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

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

	// 6b. Verify both /notes and /cards endpoints work
	recNotes := doReq(http.MethodGet, "/api/v1/vaults/"+vaultID+"/notes", nil, true)
	if recNotes.Code != http.StatusOK {
		t.Fatalf("GET /notes endpoint failed: %d: %s", recNotes.Code, recNotes.Body.String())
	}
	recCards := doReq(http.MethodGet, "/api/v1/vaults/"+vaultID+"/cards", nil, true)
	if recCards.Code != http.StatusOK {
		t.Fatalf("GET /cards endpoint failed: %d: %s", recCards.Code, recCards.Body.String())
	}

	// 7. Seed Concept, Schedule, and Question for practice testing
	nowMS := clock.Now().UnixMilli()
	cards, _, _ := syncSvc.ListNotes(ctx, vaultID, "active", nil, 10, "")
	if len(cards) == 0 {
		t.Fatal("expected at least 1 note/card")
	}
	cardID := cards[0].ID

	_ = conceptRepo.InsertConcept(ctx, &cognitive.Concept{
		ID:               "c_test",
		CardID:           cardID,
		Key:              "photo",
		CurrentVersionID: "cv_test",
		Position:         0,
		Status:           "active",
		CreatedAt:        nowMS,
		UpdatedAt:        nowMS,
	})
	_ = conceptRepo.InsertConceptVersion(ctx, &cognitive.ConceptVersion{
		ID:               "cv_test",
		ConceptID:        "c_test",
		Version:          1,
		Title:            "Photosynthesis",
		Statement:        "Converts light to energy",
		Kind:             "definition",
		Importance:       "core",
		KeyTerms:         `["light"]`,
		Anchors:          `[]`,
		ChangeKind:       "initial",
		SourceRevisionID: "rev1",
		CreatedAt:        nowMS,
	})
	_ = conceptRepo.UpsertSchedule(ctx, &cognitive.ConceptSchedule{
		ConceptID:  "c_test",
		Stability:  1.0,
		Difficulty: 5.0,
		DueAt:      nowMS - 1000,
		State:      "new",
		Reps:       0,
		UpdatedAt:  nowMS,
	})
	_ = questionRepo.InsertQuestion(ctx, &curriculum.Question{
		ID:               "q_test",
		VaultID:          vaultID,
		PrimaryConceptID: "c_test",
		QType:            "explain",
		Status:           "active",
		CreatedAt:        nowMS,
	})
	_ = questionRepo.InsertQuestionVersion(ctx, &curriculum.QuestionVersion{
		ID:         "qv_test",
		QuestionID: "q_test",
		Version:    1,
		PromptText: "Explain photosynthesis",
		Rubric:     `[{"point_id":"p1","description":"light conversion","weight":1}]`,
		CreatedAt:  nowMS,
	})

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
	// Every ID-bearing route hides foreign, missing, and ownerless resources.
	_, otherToken, err := authSvc.CreateUserWithToken(context.Background(), "foreign@local", "Other", "foreign")
	if err != nil {
		t.Fatal(err)
	}
	if err := vaultRepo.UpsertVault(context.Background(), "legacy", "Unassigned", nowMS); err != nil {
		t.Fatal(err)
	}
	legacyCard := &knowledge.Card{ID: "legacy-card", VaultID: "legacy", Path: "legacy.md", Title: "Legacy", Lifecycle: "active", Importance: "core", KnowledgeState: "unseen", LastSeenAt: nowMS, UpdatedAt: nowMS}
	if err := cardRepo.UpsertCard(ctx, legacyCard); err != nil {
		t.Fatal(err)
	}
	legacyAttempt, err := attemptRepo.GetAttemptByID(ctx, nextResp.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	legacyAttempt.ID = "legacy-attempt"
	legacyAttempt.VaultID = "legacy"
	legacyAttempt.CardID = legacyCard.ID
	if err := attemptRepo.InsertAttempt(ctx, legacyAttempt); err != nil {
		t.Fatal(err)
	}
	vaultRoutes := []struct{ method, suffix string }{
		{"GET", ""}, {"PATCH", "/settings"}, {"POST", "/sync/manifest"}, {"POST", "/sync/notes"}, {"POST", "/notes/rename"}, {"DELETE", "/notes?path=Bio/Plant.md"}, {"GET", "/cards"}, {"GET", "/notes"}, {"POST", "/practice/start"}, {"GET", "/practice/next"}, {"GET", "/practice/summary"}, {"GET", "/practice/history"}, {"GET", "/analytics"}, {"POST", "/practice/finish"},
	}
	for _, route := range vaultRoutes {
		for _, vaultID := range []string{vaultID, "missing", "legacy"} {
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
	for _, prefix := range []string{"/api/v1/cards/", "/api/v1/notes/"} {
		for _, id := range []string{cardID, "missing", legacyCard.ID} {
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
	for _, suffix := range []string{"/audio", "/status", "/evaluation"} {
		for _, id := range []string{nextResp.AttemptID, "missing", legacyAttempt.ID} {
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
	for _, id := range []string{"eval_123", "missing"} {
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
	blocked := httptest.NewRequest("POST", "/api/v1/attempts/"+nextResp.AttemptID+"/audio", &blockingAudioBody{entered: entered, release: release})
	blocked.Header.Set("Authorization", "Bearer "+token)
	done := make(chan struct{})
	go func() { defer close(done); router.ServeHTTP(httptest.NewRecorder(), blocked) }()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("owner upload did not reach bounded body read")
	}
	denied := httptest.NewRequest("POST", "/api/v1/attempts/"+nextResp.AttemptID+"/audio", &deniedBody{})
	denied.Header.Set("Authorization", "Bearer "+otherToken)
	deniedResponse := httptest.NewRecorder()
	router.ServeHTTP(deniedResponse, denied)
	close(release)
	<-done
	if deniedResponse.Code != http.StatusNotFound {
		t.Fatalf("capacity leaked inaccessible attempt: code=%d", deniedResponse.Code)
	}
	// Owner mutations continue to work after all denial checks.
	renamed := doReq("POST", "/api/v1/vaults/"+vaultID+"/notes/rename", []byte(`{"old_path":"Bio/Plant.md","new_path":"Bio/Renamed.md"}`), true)
	if renamed.Code != http.StatusOK {
		t.Fatalf("owner rename: %d %s", renamed.Code, renamed.Body.String())
	}
	archived := doReq("DELETE", "/api/v1/vaults/"+vaultID+"/notes?path=Bio/Renamed.md", nil, true)
	if archived.Code != http.StatusOK {
		t.Fatalf("owner archive: %d %s", archived.Code, archived.Body.String())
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
