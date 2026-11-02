package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-commerce/migrations"
	"github.com/aleemkin/reka-commerce/rpcserver"
	api "github.com/aleemkin/reka-contracts/commerce"
	pb "github.com/aleemkin/reka-contracts/rpc/v1"
	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/httpapi"
	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/llm"
	"github.com/aleemkin/reka-core/internal/service/attempt"
	"github.com/aleemkin/reka-core/internal/service/auth"
	"github.com/aleemkin/reka-core/internal/service/billing"
	"github.com/aleemkin/reka-core/internal/service/practice"
	"github.com/aleemkin/reka-core/internal/service/sync"
	"github.com/aleemkin/reka-core/internal/service/vault"
	"github.com/aleemkin/reka-core/internal/speech"
	"github.com/aleemkin/reka-core/internal/speech/asr"
	"github.com/aleemkin/reka-core/internal/store"
	storepractice "github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/testdb"
	"github.com/aleemkin/reka-core/internal/testkit"
	"github.com/aleemkin/reka-core/internal/worker"
	"github.com/aleemkin/reka-platform/transport"
	transporttestkit "github.com/aleemkin/reka-platform/transport/testkit"
)

type httpOptions struct {
	oauth    auth.GoogleClient
	commerce *commerce.Config
}

type httpFixture struct {
	ctx           context.Context
	clock         model.Clock
	router        http.Handler
	token, userID string
	doRequest     func(string, string, []byte, bool) *httptest.ResponseRecorder
	repositories  store.Store
	authService   *auth.Service
	syncService   *sync.Service
	vaultService  *vault.Service
	asr           *asr.FakeASREngine
	engine        *commerce.Engine
}

func newHTTPFixture(t *testing.T, options ...httpOptions) *httpFixture {
	t.Helper()
	var config httpOptions
	if len(options) > 0 {
		config = options[0]
	}
	repositories := store.New(testdb.Open(t))
	database, clock, idGen := repositories.DB(), model.RealClock{}, model.NewULIDGen()
	authService := auth.NewService(repositories.Auth(), repositories.Vaults(), config.oauth, idGen, clock)
	user, token, err := authService.CreateUserWithToken(context.Background(), "api@local", "API", "test")
	if err != nil {
		t.Fatal(err)
	}
	fixture := &httpFixture{
		ctx:   identity.WithPrincipal(context.Background(), identity.Principal{UserID: user.ID}),
		clock: clock, token: token, userID: user.ID, repositories: repositories, authService: authService,
		asr: &asr.FakeASREngine{FixedTranscript: asr.MockTranscript("Photosynthesis converts light into chemical energy.")},
	}
	queue := jobs.NewJobQueue(repositories.Jobs())
	fixture.vaultService = vault.NewService(repositories.Vaults(), clock)
	fixture.syncService = sync.NewService(database, repositories.Vaults(), repositories.Notes(), queue, idGen, clock, nil)
	speechService := speech.NewService(fixture.asr)
	routerConfig := httpapi.RouterConfig{
		ServerID: "01JABCD1234567890ABCDEF012", AuthService: authService, AudioConcurrency: 1,
		Version: "v1.0.0", SPKIPin: "pin123", Host: "127.0.0.1", StartTime: time.Now(),
		SpeechService: speechService, ASRURL: "http://localhost:8178",
		VaultService: fixture.vaultService, SyncService: fixture.syncService,
		PracticeService: practice.NewService(repositories.Practice(), repositories.Questions(), repositories.Attempts(), repositories.Vaults(), repositories.ReviewLogs(), vault.NewLockManager()),
		AttemptService:  attempt.NewService(speechService, repositories.Attempts(), repositories.Evaluations(), repositories.Flags(), attempt.NewBroadcaster(), queue, idGen, clock),
	}
	if config.commerce != nil {
		if err := migrations.Apply(fixture.ctx, database.Writer()); err != nil {
			t.Fatal(err)
		}
		fixture.engine, err = commerce.New(fixture.ctx, database.Writer(), *config.commerce)
		if err != nil {
			t.Fatal(err)
		}
		if config.commerce.RequireRecoveryGate {
			if err := fixture.engine.SetRecoveryGate(fixture.ctx, true, true); err != nil {
				t.Fatal(err)
			}
		}
		queue.Commerce = fixture.engine
		if len(config.commerce.Rates) > 0 {
			queue.SetModelProfiles(map[string]string{"balanced": config.commerce.Rates[0].Model})
		}
		routerConfig.Hosted, routerConfig.Database, routerConfig.PublicBaseURL = true, database, "https://reka.example"
		routerConfig.BillingService = &billing.Service{Engine: remoteCommerce(t, fixture.engine), Database: database}
	}
	fixture.router = httpapi.NewRouter(routerConfig)
	fixture.doRequest = func(method, path string, body []byte, authenticated bool) *httptest.ResponseRecorder {
		bearer := ""
		if authenticated {
			bearer = token
		}
		return requestWithToken(fixture.router, method, path, body, bearer)
	}
	return fixture
}

// json performs an authenticated JSON operation expecting HTTP 200 and checks
// decoding. Scenario assertions remain at the call site.
func (fixture *httpFixture) json(t *testing.T, method, path string, body, response any) {
	t.Helper()
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	record := fixture.doRequest(method, path, raw, true)
	if record.Code != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, path, record.Code, record.Body.String())
	}
	if response != nil {
		if err := json.Unmarshal(record.Body.Bytes(), response); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
	}
}

// evaluate runs the real evaluation service against the uploaded attempt. Queue
// dispatch and lease fencing are exercised separately by worker integration tests.
func (fixture *httpFixture) evaluate(t *testing.T, attemptID string) *storepractice.Evaluation {
	t.Helper()
	repositories := fixture.repositories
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

type mockOAuthClient struct {
	email string
	sub   string
	name  string
}

func (m *mockOAuthClient) AuthCodeURL(state, challenge string) string {
	return "https://accounts.google.com/o/oauth2/v2/auth?state=" + state
}

func (m *mockOAuthClient) Exchange(ctx context.Context, code, verifier string) (*auth.GoogleTokens, error) {
	return &auth.GoogleTokens{AccessToken: "mock-token", TokenType: "Bearer"}, nil
}

func (m *mockOAuthClient) UserInfo(ctx context.Context, accessToken string) (*auth.GoogleUserInfo, error) {
	return &auth.GoogleUserInfo{
		Sub:           m.sub,
		Email:         m.email,
		EmailVerified: true,
		Name:          m.name,
	}, nil
}

func (fixture *httpFixture) seedPractice(t *testing.T, noteID string) {
	t.Helper()
	fixtureGraph := testkit.NewLearning(t, fixture.repositories.Notes().DB()).OnNote(noteID)
	// Keep the uploaded content; add only the practice graph.
	fixtureGraph.Concept.ID, fixtureGraph.ConceptVersion.ID = "c_test", "cv_test"
	fixtureGraph.Concept.Key = "photo"
	fixtureGraph.ConceptVersion.Title = "Photosynthesis"
	fixtureGraph.ConceptVersion.Statement = "Converts light to chemical energy."
	fixtureGraph.QuestionVersion.QuestionText = "Explain photosynthesis"
	fixtureGraph.QuestionVersion.ExpectedAnswer = "Photosynthesis converts light to chemical energy."
	fixtureGraph.QuestionVersion.Rubric = `[{"id":"p1","text":"light conversion","weight":1,"required":true,"concept_key":"photo"}]`
	fixtureGraph.BuildQuestion()

}

func remoteCommerce(t *testing.T, e *commerce.Engine) *api.Client {
	t.Helper()
	pki := transporttestkit.New(t)
	pki.Role("commerce")
	server, _, err := transport.NewServer("core")
	if err != nil {
		t.Fatal(err)
	}
	pb.RegisterCommerceServer(server, &rpcserver.Server{Engine: e})
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(listener)
	t.Cleanup(func() { server.Stop(); listener.Close() })
	pki.Role("core")
	conn, err := transport.Dial(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	client, err := api.NewClient(context.Background(), conn)
	if err != nil {
		t.Fatal(err)
	}
	return client
}
