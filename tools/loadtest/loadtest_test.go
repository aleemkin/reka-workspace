// Package loadtest runs k6 against real Core HTTP handlers and disposable PostgreSQL.
package loadtest

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/httpapi"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/service/attempt"
	"github.com/aleemkin/reka/internal/core/service/auth"
	"github.com/aleemkin/reka/internal/core/service/practice"
	syncservice "github.com/aleemkin/reka/internal/core/service/sync"
	"github.com/aleemkin/reka/internal/core/service/vault"
	"github.com/aleemkin/reka/internal/core/speech"
	"github.com/aleemkin/reka/internal/core/speech/asr"
	"github.com/aleemkin/reka/internal/core/speech/audio"
	"github.com/aleemkin/reka/internal/core/store"
	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/core/testkit"
	"github.com/aleemkin/reka/internal/core/testkit/fakes"
	"github.com/aleemkin/reka/internal/core/worker"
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
	authService := auth.NewService(st.Auth(), st.Vaults(), nil, ids, clock)
	var clients []map[string]string
	for i := 0; i < users; i++ {
		f := testkit.NewLearning(t, database).BuildQuestion()
		_, token, err := authService.CreateUserWithToken(t.Context(), f.User.Email, "Load learner", "loadtest")
		if err != nil {
			t.Fatal(err)
		}
		clients = append(clients, map[string]string{"token": token, "vault_id": f.Vault.ID})
		for j := 1; j < concepts; j++ {
			testkit.NewLearning(t, database).InVault(f.Vault.ID).BuildQuestion()
		}
	}
	queue := jobs.NewJobQueue(st.Jobs())
	provider := fakes.NewFakeProvider()
	provider.SetResponse("evaluate_attempt", []byte(`{"points":[{"id":"r1","verdict":"hit","evidence":"ATP"},{"id":"r2","verdict":"hit","evidence":"cellular respiration"}],"contradictions":[],"judge_confidence":1,"feedback_spoken":"Correct."}`))
	provider.SetResponse("generate_questions", []byte(`{"qtype":"explain","question_text":"How do mitochondria produce energy?","expected_answer":"Mitochondria produce ATP through cellular respiration.","est_answer_seconds":20,"rubric":[{"id":"r1","text":"ATP production","weight":2,"required":true,"concept_key":"mitochondria"},{"id":"r2","text":"Cellular respiration","weight":1,"concept_key":"mitochondria"}]}`))
	provider.SetResponse("extract_note", []byte(`{"concepts":[{"key":"mitochondria","title":"Mitochondria","statement":"Mitochondria produce ATP through cellular respiration.","kind":"mechanism","importance":"core","key_terms":[{"term":"ATP"}],"anchors":[]}]}`))
	runner := jobs.NewRunner(queue)
	worker.NewService(worker.Config{Store: st, LLMProvider: provider, Clock: clock, IDGen: ids, JobQueue: queue}).Register(runner)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	runner.Start(ctx)
	defer func() {
		stop, done := context.WithTimeout(context.Background(), 10*time.Second)
		defer done()
		runner.Stop(stop)
	}()
	speechService := speech.NewService(loadASR{delay: time.Duration(positiveEnv(t, "REKA_LOAD_ASR_MS", 10)) * time.Millisecond})
	attemptService := attempt.NewService(st, speechService, queue, ids, clock)
	notifications := attempt.NewNotifications()
	attemptService.SetNotifications(notifications)
	done := make(chan struct{})
	go func() { defer close(done); notifications.Listen(ctx, database.Writer()) }()
	defer func() { cancel(); <-done }()
	router := httpapi.NewRouter(httpapi.RouterConfig{
		AuthService: authService, Database: database,
		VaultService: vault.NewService(st.Vaults(), clock), SyncService: syncservice.NewService(st, queue, ids, clock, nil),
		PracticeService: practice.NewService(st), AttemptService: attemptService,
		SpeechService: speechService, AudioConcurrency: positiveEnv(t, "REKA_LOAD_AUDIO_LIMIT", users), AudioPerTenant: 1,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	server := httptest.NewServer(router)
	defer server.Close()
	config, err := json.Marshal(map[string]any{"base_url": server.URL, "clients": clients})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	configPath, wavPath := filepath.Join(dir, "fixture.json"), filepath.Join(dir, "answer.wav")
	if err := os.WriteFile(configPath, config, 0600); err != nil {
		t.Fatal(err)
	}
	samples := make([]float32, 24000)
	for i := 4000; i < 20000; i++ {
		samples[i] = float32(.5 * math.Sin(2*math.Pi*400*float64(i)/16000))
	}
	wav, err := audio.EncodeWAV(samples, 16000)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wavPath, wav, 0600); err != nil {
		t.Fatal(err)
	}
	summary := os.Getenv("REKA_LOAD_SUMMARY")
	if summary == "" {
		summary = filepath.Join("..", "..", ".generated", "loadtest", "summary.json")
	}
	if err := os.MkdirAll(filepath.Dir(summary), 0700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(ctx, k6, "run", "--address", "127.0.0.1:0", "--no-usage-report", "--summary-export", summary, "workload.js")
	cmd.Env = append(os.Environ(), "REKA_LOAD_CONFIG="+configPath, "REKA_LOAD_WAV="+wavPath)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	t.Logf("Local fixture: %d learners, %d concepts per vault; external providers are fake", users, concepts)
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

// Each invocation creates its own transcript; concurrent audio calls share no mutable fake state.
type loadASR struct{ delay time.Duration }

func (loadASR) Ping(context.Context) error { return nil }
func (a loadASR) Transcribe(ctx context.Context, _ []float32, _ asr.TranscribeOpts) (*asr.Transcript, error) {
	timer := time.NewTimer(a.delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return nil, fmt.Errorf("fake ASR: %w", ctx.Err())
	case <-timer.C:
		return fakes.MockTranscript("Mitochondria produce ATP through cellular respiration."), nil
	}
}
