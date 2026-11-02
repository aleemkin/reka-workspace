package httpapi_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http/httptest"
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
	"github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/store/testdb"
	"github.com/aleemkin/reka-core/internal/testkit"
)

type countedReader struct {
	io.Reader
	reads int
}

func (r *countedReader) Read(p []byte) (int, error) { r.reads++; return r.Reader.Read(p) }

func TestHostedPracticeReservesBeforeBodyAndTransfersAfterASR(t *testing.T) {
	database := testdb.Open(t)
	fixture := testkit.NewLearning(t, database)
	fixture.Attempt.ID = "attempt"
	fixture.Attempt.FeedbackMode = "immediate"
	fixture.Attempt.PipelineState = "awaiting_input"
	fixture.Attempt.Transcript, fixture.Attempt.SpeechMeta = nil, nil
	fixture.BuildAttempt()
	ctx, user := fixture.Context, fixture.User
	authSvc := auth.NewService(fixture.Store.Auth(), fixture.Store.Vaults(), nil, model.NewULIDGen(), model.RealClock{})
	token, _, err := authSvc.CreateAPIToken(ctx, user.ID, "test")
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
	attempts := fixture.Store.Attempts()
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
	wav := toneWAV(t)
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
