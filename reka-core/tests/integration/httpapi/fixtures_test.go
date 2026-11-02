package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/httpapi"
	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/llm"
	"github.com/aleemkin/reka-core/internal/service/attempt"
	"github.com/aleemkin/reka-core/internal/service/auth"
	"github.com/aleemkin/reka-core/internal/service/practice"
	"github.com/aleemkin/reka-core/internal/service/sync"
	"github.com/aleemkin/reka-core/internal/service/vault"
	"github.com/aleemkin/reka-core/internal/speech"
	"github.com/aleemkin/reka-core/internal/speech/asr"
	"github.com/aleemkin/reka-core/internal/store"
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	storepractice "github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/store/testdb"
	"github.com/aleemkin/reka-core/internal/worker"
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
	return newHTTPFixtureWithOAuth(t, nil)
}

func newHTTPFixtureWithOAuth(t *testing.T, oauth auth.GoogleClient) *httpFixture {
	t.Helper()
	ctx := context.Background()
	serverID := "01JABCD1234567890ABCDEF012"

	db := testdb.Open(t)

	clock := model.RealClock{}
	idGen := model.NewULIDGen()
	authSvc := auth.NewService(storeAuth.NewAuthRepo(db), knowledge.NewVaultRepo(db), oauth, idGen, clock)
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
		FixedTranscript: asr.MockTranscript("Photosynthesis converts light into chemical energy."),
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
		ASRURL:           "http://localhost:8178",
		VaultService:     vaultSvc,
		SyncService:      syncSvc,
		PracticeService:  practiceSvc,
		AttemptService:   attemptSvc,
	})

	doReq := func(method, path string, body []byte, authenticated bool) *httptest.ResponseRecorder {
		bearer := ""
		if authenticated {
			bearer = token
		}
		return requestWithToken(router, method, path, body, bearer)
	}

	return &httpFixture{ctx: ctx, clock: clock, router: router, token: token, doRequest: doReq,
		authService: authSvc, vaultRepository: vaultRepo, noteRepository: noteRepo, conceptRepository: conceptRepo,
		questionRepository: questionRepo, attemptRepository: attemptRepo, evaluationRepository: evalRepo,
		syncService: syncSvc, vaultService: vaultSvc}
}

// evaluate runs the real evaluation service against the uploaded attempt. Queue
// dispatch and lease fencing are exercised separately by worker integration tests.
func (fixture *httpFixture) evaluate(t *testing.T, attemptID string) *storepractice.Evaluation {
	t.Helper()
	repositories := store.New(fixture.attemptRepository.DB())
	fake := llm.NewFakeProvider()
	fake.SetResponse("evaluate_attempt", []byte(`{"points":[{"id":"p1","verdict":"hit","evidence":"light","note":"correct"}],"contradictions":[],"judge_confidence":0.98,"feedback_spoken":"Correct.","no_answer":false}`))
	service := worker.NewService(worker.Config{Store: repositories, LLMProvider: fake, ModelFast: "fake-model", Clock: fixture.clock, JobQueue: jobs.NewJobQueue(repositories.Jobs())})
	payload, err := json.Marshal(map[string]string{"attempt_id": attemptID})
	if err != nil {
		t.Fatal(err)
	}
	if err = service.HandleEvaluateAttempt(fixture.ctx, payload); err != nil {
		t.Fatal(err)
	}
	evaluation, err := repositories.Evaluations().GetCurrentEvaluationByAttemptID(fixture.ctx, attemptID)
	if err != nil || evaluation == nil || evaluation.Overall != "correct" {
		t.Fatalf("evaluation: %+v %v", evaluation, err)
	}
	schedule, err := repositories.Concepts().GetSchedule(fixture.ctx, "c_test")
	if err != nil || schedule == nil || schedule.Reps != 1 || schedule.Stability <= 0 {
		t.Fatalf("schedule: %+v %v", schedule, err)
	}
	return evaluation
}

func requestWithToken(router http.Handler, method, path string, body []byte, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}
