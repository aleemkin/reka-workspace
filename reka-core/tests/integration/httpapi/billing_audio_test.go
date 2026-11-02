package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-commerce/migrations"
	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/httpapi"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/service/attempt"
	"github.com/aleemkin/reka-core/internal/service/auth"
	"github.com/aleemkin/reka-core/internal/service/billing"
	"github.com/aleemkin/reka-core/internal/speech"
	"github.com/aleemkin/reka-core/internal/speech/asr"
	"github.com/aleemkin/reka-core/internal/speech/audio"
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

type countedReader struct {
	io.Reader
	reads int
}

func (r *countedReader) Read(p []byte) (int, error) { r.reads++; return r.Reader.Read(p) }

func TestHostedPracticeReservesBeforeBodyAndTransfersAfterASR(t *testing.T) {
	if os.Getenv("REKA_TEST_POSTGRES_DSN") == "" {
		t.Fatal("REKA_TEST_POSTGRES_DSN is required")
	}
	database := testdb.Open(t)
	ctx := context.Background()
	vaults := knowledge.NewVaultRepo(database)
	authSvc := auth.NewService(storeAuth.NewAuthRepo(database), vaults, nil, model.NewULIDGen(), model.RealClock{})
	user, token, err := authSvc.CreateUserWithToken(ctx, "practice@example.test", "Practice", "test")
	if err != nil {
		t.Fatal(err)
	}
	if err := migrations.Apply(context.Background(), database.Writer()); err != nil {
		t.Fatal(err)
	}
	engine, err := commerce.New(ctx, database.Writer(), commerce.Config{Mode: "enforced", RequireRecoveryGate: true, CheckpointKey: bytes.Repeat([]byte{1}, 32), Models: []string{"gemini-test"}, Rates: []commerce.RateCard{{Model: "gemini-test", Version: "test-v1", InputPaisePerMillion: 1, OutputPaisePerMillion: 2}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = engine.SetRecoveryGate(ctx, true, true); err != nil {
		t.Fatal(err)
	}
	if err = vaults.UpsertVaultWithUser(ctx, "vault", user.ID, "Practice", 1000); err != nil {
		t.Fatal(err)
	}
	if err = knowledge.NewNoteRepo(database).UpsertNote(ctx, &knowledge.Note{ID: "note", VaultID: "vault", Path: "Practice.md", Title: "Practice", Lifecycle: "active", KnowledgeState: "unseen", Importance: "core", LastSeenAt: 1000, UpdatedAt: 1000}); err != nil {
		t.Fatal(err)
	}
	if err = cognitive.NewConceptRepo(database).UpsertConcept(ctx, &cognitive.Concept{ID: "concept", NoteID: "note", Key: "concept", Status: "active", CreatedAt: 1000, UpdatedAt: 1000}); err != nil {
		t.Fatal(err)
	}
	questions := curriculum.NewQuestionRepo(database)
	if err = questions.InsertQuestion(ctx, &curriculum.Question{ID: "question", VaultID: "vault", PrimaryConceptID: "concept", QType: "explain", Status: "active", CreatedAt: 1000}); err != nil {
		t.Fatal(err)
	}
	if err = questions.InsertQuestionVersion(ctx, &curriculum.QuestionVersion{ID: "question-version", QuestionID: "question", Version: 1, QuestionText: "Explain.", ExpectedAnswer: "Answer.", Rubric: "[]", ConceptVersionIDs: "[]", CreatedAt: 1000}); err != nil {
		t.Fatal(err)
	}
	attempts := practice.NewAttemptRepo(database)
	if err = attempts.InsertAttempt(ctx, &practice.Attempt{ID: "attempt", VaultID: "vault", NoteID: "note", ConceptID: "concept", QuestionVersionID: "question-version", InputMode: "voice", FeedbackMode: "immediate", PipelineState: "awaiting_input", Rev: 1, CreatedAt: 1000}); err != nil {
		t.Fatal(err)
	}
	queue := jobs.NewJobQueue(system.NewJobRepo(database))
	queue.SetModelProfiles(map[string]string{"balanced": "gemini-test"})
	queue.Commerce = engine
	fakeASR := &asr.FakeASREngine{FixedError: errors.New("private provider diagnostic")}
	speechSvc := speech.NewService(fakeASR)
	attemptSvc := attempt.NewService(speechSvc, attempts, practice.NewEvaluationRepo(database), system.NewFlagRepo(database), nil, queue, nil, nil)
	router := httpapi.NewRouter(httpapi.RouterConfig{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Hosted: true, Database: database, AuthService: authSvc, AttemptService: attemptSvc, SpeechService: speechSvc, BillingService: &billing.Service{Engine: remoteCommerce(t, engine), Database: database}, StartTime: time.Now()})
	request := func(path string, reader io.Reader) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, reader)
		r.Header.Set("Authorization", "Bearer "+token)
		r.Header.Set("Content-Type", "audio/wav")
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	unfunded := &countedReader{Reader: strings.NewReader("must not read")}
	if w := request("/api/v1/attempts/attempt/audio", unfunded); w.Code != 402 || unfunded.reads != 0 || fakeASR.LastPCMLen != 0 {
		t.Fatalf("unfunded operation consumed audio: %d reads=%d ASR=%d", w.Code, unfunded.reads, fakeASR.LastPCMLen)
	}
	if w := request("/api/v1/audio/transcribe", strings.NewReader("disabled")); w.Code != 404 {
		t.Fatal("standalone hosted transcription enabled", w.Code)
	}
	if err = engine.Adjust(ctx, user.ID, "initial-balance", commerce.UnitsPerINR, "test funding"); err != nil {
		t.Fatal(err)
	}
	samples := make([]float32, 16000)
	for i := 2000; i < 14000; i++ {
		samples[i] = float32(.5 * math.Sin(2*math.Pi*440*float64(i)/16000))
	}
	wav, err := audio.EncodeWAV(samples, 16000)
	if err != nil {
		t.Fatal(err)
	}
	if w := request("/api/v1/attempts/attempt/audio", bytes.NewReader(wav)); w.Code != 500 || strings.Contains(w.Body.String(), "private provider") {
		t.Fatalf("ASR failure leaked or accepted: %d %s", w.Code, w.Body.String())
	}
	balance, err := engine.Balance(ctx, user.ID)
	if err != nil || balance.ReservedUnits != 0 {
		t.Fatal("ASR failure leaked hold", balance, err)
	}
	fakeASR.FixedError = nil
	if w := request("/api/v1/attempts/attempt/audio", bytes.NewReader(wav)); w.Code != 202 {
		t.Fatalf("funded audio rejected: %d %s", w.Code, w.Body.String())
	}
	var holdID, tariff, jobID string
	var exempt bool
	if err = database.Reader().QueryRowContext(ctx, `SELECT id,hold_id,tariff_version,billing_exempt FROM jobs WHERE kind='evaluate_attempt'`).Scan(&jobID, &holdID, &tariff, &exempt); err != nil || holdID == "" || tariff != "test-v1" || exempt {
		t.Fatalf("evaluation snapshot invalid: %s %s %t %v", holdID, tariff, exempt, err)
	}
	var ownerJob, state string
	if err = database.Reader().QueryRowContext(ctx, engine.Bind("SELECT job_id,state FROM commerce_holds WHERE id=$1"), holdID).Scan(&ownerJob, &state); err != nil || ownerJob != jobID || state != "active" {
		t.Fatal("successful upload failed to transfer hold", ownerJob, state, err)
	}
	if err = engine.CheckInvariants(ctx); err != nil {
		t.Fatal(err)
	}
}
