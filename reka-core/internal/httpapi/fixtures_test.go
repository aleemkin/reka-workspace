// Package httpapi defines HTTP routing, middleware, and request dispatching for reka-server.
//
// File handlers_test.go tests HTTP route registrations, status codes, and error formatting.
package httpapi_test

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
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
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	storepractice "github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

type httpFixture struct {
	ctx                  context.Context
	clock                model.Clock
	router               http.Handler
	token                string
	doRequest            func(string, string, []byte, bool) *httptest.ResponseRecorder
	authService          *auth.Service
	vaultRepository      *knowledge.VaultRepo
	noteRepository       *knowledge.NoteRepo
	conceptRepository    *cognitive.ConceptRepo
	questionRepository   *curriculum.QuestionRepo
	attemptRepository    *storepractice.AttemptRepo
	evaluationRepository *storepractice.EvaluationRepo
	syncService          *sync.Service
	vaultService         *vault.Service
}

func newHTTPFixture(t *testing.T) *httpFixture {
	t.Helper()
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
	noteRepo := knowledge.NewNoteRepo(db)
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
	syncSvc := sync.NewService(db, vaultRepo, noteRepo, jobQueue, idGen, clock, nil)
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

	return &httpFixture{ctx: ctx, clock: clock, router: router, token: token, doRequest: doReq,
		authService: authSvc, vaultRepository: vaultRepo, noteRepository: noteRepo, conceptRepository: conceptRepo,
		questionRepository: questionRepo, attemptRepository: attemptRepo, evaluationRepository: evalRepo,
		syncService: syncSvc, vaultService: vaultSvc}
}
