package httpapi_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/auth"
	"github.com/aleemkin/reka/internal/auth/identity"
	"github.com/aleemkin/reka/internal/httpapi"
	"github.com/aleemkin/reka/internal/knowledge/notes"
	"github.com/aleemkin/reka/internal/knowledge/notes/couchdb"
	"github.com/aleemkin/reka/internal/knowledge/vault"
	"github.com/aleemkin/reka/internal/model"
	store "github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/practice"
	speechdb "github.com/aleemkin/reka/internal/speech/postgres"
	"github.com/aleemkin/reka/internal/speech/ttsclient"
	"github.com/aleemkin/reka/internal/testkit"
	"github.com/aleemkin/reka/internal/testkit/fakes"
	testdb "github.com/aleemkin/reka/internal/testkit/storetest"
)

type httpOptions struct {
	oauth  auth.GoogleClient
	ttsURL string
}

type httpFixture struct {
	ctx           context.Context
	clock         model.Clock
	router        http.Handler
	token, userID string
	repositories  *store.Store
	authService   *auth.Service
	syncService   *notes.Service
	asr           *fakes.FakeASREngine
	objects       *fakes.Recordings
}

func newHTTPFixture(t *testing.T, options ...httpOptions) *httpFixture {
	t.Helper()
	var config httpOptions
	if len(options) != 0 {
		config = options[0]
	}
	repositories := store.New(testdb.Open(t))
	clock, idGen := model.RealClock{}, model.NewULIDGen()
	authService := auth.NewService(repositories.Auth(), config.oauth, idGen, clock)
	user, token, err := authService.CreateUserWithToken(context.Background(), "api@local", "API", "test")
	testkit.RequireNoError(t, err)
	fixture := &httpFixture{
		ctx:   identity.WithPrincipal(context.Background(), identity.Principal{UserID: user.ID}),
		clock: clock, objects: &fakes.Recordings{}, token: token, userID: user.ID, repositories: repositories, authService: authService,
		asr: &fakes.FakeASREngine{FixedTranscript: fakes.MockTranscript("Photosynthesis converts light into chemical energy.")},
	}
	queue := repositories.NewJobQueue()
	fixture.syncService = notes.NewService(repositories, queue, idGen, clock, nil)
	var couch *couchdb.Client
	if endpoint := os.Getenv("REKA_TEST_COUCHDB_URL"); endpoint != "" {
		couch, err = couchdb.New(endpoint, os.Getenv("REKA_TEST_COUCHDB_USER"), os.Getenv("REKA_TEST_COUCHDB_PASSWORD"))
		testkit.RequireNoError(t, err)
	}
	routerConfig := httpapi.RouterConfig{
		CouchDB: couch, SpeechSettings: speechdb.NewSettings(repositories.DB().Writer()), SpeechClient: ttsclient.New(config.ttsURL),
		ServerID: "01JABCD1234567890ABCDEF012", AuthService: authService,
		Version: "v1.0.0", Host: "127.0.0.1", StartTime: time.Now(),
		VaultService: vault.NewService(repositories, clock), NotesService: fixture.syncService,
		PracticeService: practice.NewService(repositories),
		Submissions:     practice.NewSubmissions(repositories, fixture.objects, queue, idGen, clock),
	}
	fixture.router = httpapi.NewRouter(routerConfig)
	return fixture
}

func (f *httpFixture) doRequest(method, path string, body []byte, authenticated bool) *httptest.ResponseRecorder {
	token := ""
	if authenticated {
		token = f.token
	}
	return requestWithToken(f.router, method, path, body, token)
}

func (fixture *httpFixture) json(t *testing.T, method, path string, body, response any) {
	t.Helper()
	raw, err := json.Marshal(body)
	testkit.RequireNoError(t, err)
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
	}, nil
}

func (f *httpFixture) syncNote(t *testing.T, vaultID, path, content string) testkit.SyncedNote {
	t.Helper()
	return testkit.SyncNote(t, f.ctx, f.syncService, vaultID, path, content)
}

func (f *httpFixture) grantRecording(t *testing.T, attemptID string, data []byte) (path string, body []byte) {
	t.Helper()
	path = "/api/v1/attempts/" + attemptID + "/recording"
	var grant practice.UploadGrant
	f.json(t, "POST", path, map[string]any{"size": len(data), "sha256": fmt.Sprintf("%x", sha256.Sum256(data))}, &grant)
	if !f.objects.Put(grant.Key, data) {
		t.Fatal("recording key was reused")
	}
	body, _ = json.Marshal(map[string]string{"key": grant.Key})
	return path + "/confirm", body
}
