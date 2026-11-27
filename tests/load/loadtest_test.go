package loadtest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/auth"
	"github.com/aleemkin/reka/internal/httpapi"
	learningservice "github.com/aleemkin/reka/internal/knowledge/learning"
	"github.com/aleemkin/reka/internal/knowledge/notes"
	"github.com/aleemkin/reka/internal/knowledge/notes/couchdb"
	"github.com/aleemkin/reka/internal/knowledge/vault"
	"github.com/aleemkin/reka/internal/model"
	store "github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/platform/jobs"
	"github.com/aleemkin/reka/internal/practice"
	"github.com/aleemkin/reka/internal/speech"
	"github.com/aleemkin/reka/internal/testkit"
	"github.com/aleemkin/reka/internal/testkit/fakes"
	testdb "github.com/aleemkin/reka/internal/testkit/storetest"
)

func TestK6(t *testing.T) {
	if os.Getenv("REKA_RUN_LOADTEST") != "1" {
		t.Skip("run make load-test to execute k6")
	}
	k6, err := exec.LookPath("k6")
	if err != nil {
		t.Fatal("k6 is required; install go.k6.io/k6/v2@v2.0.0")
	}
	users, concepts := positiveEnv(t, "REKA_LOAD_USERS", 5), positiveEnv(t, "REKA_LOAD_CONCEPTS", 200)
	database := testdb.Open(t)
	st := store.New(database)
	clock, ids := model.RealClock{}, model.NewULIDGen()
	authService := auth.NewService(st.Auth(), nil, ids, clock)
	var clients []map[string]string
	for i := 0; i < users; i++ {
		f := testkit.NewLearning(t, database).BuildQuestion()
		_, token, err := authService.CreateUserWithToken(t.Context(), f.User.Email, "Load learner", "loadtest")
		testkit.RequireNoError(t, err)
		clients = append(clients, map[string]string{"token": token, "vault_id": f.Vault.ID})
		for j := 1; j < concepts; j++ {
			testkit.NewLearning(t, database).InVault(f.Vault.ID).BuildQuestion()
		}
	}
	queue := st.NewJobQueue()
	provider := fakes.NewPracticeProvider()
	runner := jobs.NewRunner(queue)
	learningservice.NewExtractionWorker(st, provider, queue, clock, ids).Register(runner)
	learningservice.NewQuestionWorker(st, provider, clock, ids).Register(runner)
	practice.NewWorkers(st, provider, queue, clock, ids).Register(runner)
	objects := &fakes.Recordings{}
	storage := httptest.NewServer(objects)
	defer storage.Close()
	objects.Endpoint = storage.URL
	speechService := speech.NewService(loadASR{delay: time.Duration(positiveEnv(t, "REKA_LOAD_ASR_MS", 10)) * time.Millisecond})
	runner.Pools[jobs.TranscriptionQueue] = positiveEnv(t, "REKA_LOAD_AUDIO_LIMIT", users)
	practice.RegisterTranscription(runner, st, queue, objects, speechService, clock)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runner.Start(ctx)
	testkit.RequireNoError(t, runner.StartError())
	defer runner.Stop(context.Background())
	attemptService := practice.NewSubmissions(st, objects, queue, ids, clock)
	notifications := practice.NewNotifications()
	attemptService.SetNotifications(notifications)
	done := make(chan struct{})
	go func() { defer close(done); notifications.Listen(ctx, database.Writer()) }()
	defer func() { cancel(); <-done }()
	couch, err := couchdb.New(os.Getenv("REKA_TEST_COUCHDB_URL"), os.Getenv("REKA_TEST_COUCHDB_USER"), os.Getenv("REKA_TEST_COUCHDB_PASSWORD"))
	testkit.RequireNoError(t, err)
	feed := notes.NewService(st, queue, ids, clock, nil)
	go feed.Follow(ctx, couch)
	router := httpapi.NewRouter(httpapi.RouterConfig{
		CouchDB:      couch,
		AuthService:  authService,
		VaultService: vault.NewService(st, clock), NotesService: notes.NewService(st, queue, ids, clock, nil),
		PracticeService: practice.NewService(st), Submissions: attemptService,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	server := httptest.NewServer(router)
	defer server.Close()
	config, err := json.Marshal(map[string]any{"base_url": server.URL, "clients": clients})
	testkit.RequireNoError(t, err)
	dir := t.TempDir()
	configPath, wavPath := filepath.Join(dir, "fixture.json"), filepath.Join(dir, "answer.wav")
	testkit.RequireNoError(t, os.WriteFile(configPath, config, 0600))
	wav := fakes.ToneWAV()
	testkit.RequireNoError(t, os.WriteFile(wavPath, wav, 0600))
	summary := os.Getenv("REKA_LOAD_SUMMARY")
	if summary == "" {
		summary = filepath.Join("..", "..", ".generated", "loadtest", "summary.json")
	}
	testkit.RequireNoError(t, os.MkdirAll(filepath.Dir(summary), 0700))
	cmd := exec.CommandContext(ctx, k6, "run", "--address", "127.0.0.1:0", "--no-usage-report", "--summary-export", summary, "workload.js")
	cmd.Env = append(os.Environ(), "REKA_LOAD_CONFIG="+configPath, "REKA_LOAD_WAV="+wavPath)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("k6 workload: %v", err)
	}
}

func positiveEnv(t *testing.T, name string, fallback int) int {
	t.Helper()
	raw := os.Getenv(name)
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 10000 {
		t.Fatalf("%s must be an integer between 1 and 10000", name)
	}
	return n
}

type loadASR struct{ delay time.Duration }

func (a loadASR) Transcribe(ctx context.Context, _ []byte, _ speech.TranscribeOpts) (*speech.Transcript, error) {
	timer := time.NewTimer(a.delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("fake ASR: %w", ctx.Err())
	case <-timer.C:
		return fakes.MockTranscript("Mitochondria produce ATP through cellular respiration."), nil
	}
}
