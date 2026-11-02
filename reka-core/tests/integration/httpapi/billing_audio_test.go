package httpapi_test

import (
	"bytes"
	"errors"
	"io"
	"net/http/httptest"
	"strings"
	"testing"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	"github.com/aleemkin/reka-core/internal/testkit"
)

type countedReader struct {
	io.Reader
	reads int
}

func (r *countedReader) Read(p []byte) (int, error) { r.reads++; return r.Reader.Read(p) }

func TestHostedPracticeReservesBeforeBodyAndTransfersAfterASR(t *testing.T) {
	fixture := newHTTPFixture(t, httpOptions{commerce: &commerce.Config{Mode: commerce.ModeEnforced, RequireRecoveryGate: true, CheckpointKey: bytes.Repeat([]byte{1}, 32), Models: []string{"gemini-test"}, Rates: []commerce.RateCard{{Model: "gemini-test", Version: "test-v1", InputPaisePerMillion: 1, OutputPaisePerMillion: 2}}}})
	ctx, database, engine, fakeASR := fixture.ctx, fixture.repositories.DB(), fixture.engine, fixture.asr
	if err := fixture.vaultService.UpsertVaultWithUser(ctx, "practice", fixture.userID, "Practice"); err != nil {
		t.Fatal(err)
	}
	learning := testkit.NewLearning(t, database).InVault("practice")
	learning.Attempt.ID = "attempt"
	learning.Attempt.FeedbackMode, learning.Attempt.PipelineState = "immediate", "awaiting_input"
	learning.Attempt.Transcript, learning.Attempt.SpeechMeta = nil, nil
	learning.BuildAttempt()
	fakeASR.FixedError = errors.New("private provider diagnostic")
	request := func(path string, reader io.Reader) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, reader)
		r.Header.Set("Authorization", "Bearer "+fixture.token)
		r.Header.Set("Content-Type", "audio/wav")
		w := httptest.NewRecorder()
		fixture.router.ServeHTTP(w, r)
		return w
	}
	unfunded := &countedReader{Reader: strings.NewReader("must not read")}
	if w := request("/api/v1/attempts/attempt/audio", unfunded); w.Code != 402 || unfunded.reads != 0 || fakeASR.LastPCMLen != 0 {
		t.Fatalf("unfunded operation consumed audio: %d reads=%d ASR=%d", w.Code, unfunded.reads, fakeASR.LastPCMLen)
	}
	if w := request("/api/v1/audio/transcribe", strings.NewReader("disabled")); w.Code != 404 {
		t.Fatal("standalone hosted transcription enabled", w.Code)
	}
	if err := engine.Adjust(ctx, fixture.userID, "initial-balance", commerce.UnitsPerINR, "test funding"); err != nil {
		t.Fatal(err)
	}
	wav := toneWAV(t)
	if w := request("/api/v1/attempts/attempt/audio", bytes.NewReader(wav)); w.Code != 500 || strings.Contains(w.Body.String(), "private provider") {
		t.Fatalf("ASR failure leaked or accepted: %d %s", w.Code, w.Body.String())
	}
	balance, err := engine.Balance(ctx, fixture.userID)
	if err != nil || balance.ReservedUnits != 0 {
		t.Fatal("ASR failure leaked hold", balance, err)
	}
	fakeASR.FixedError = nil
	if w := request("/api/v1/attempts/attempt/audio", bytes.NewReader(wav)); w.Code != 202 {
		t.Fatalf("funded audio rejected: %d %s", w.Code, w.Body.String())
	}
	var holdID, tariff, jobID string
	var exempt bool
	if err := database.Reader().QueryRowContext(ctx, `SELECT id,hold_id,tariff_version,billing_exempt FROM jobs WHERE kind='evaluate_attempt'`).Scan(&jobID, &holdID, &tariff, &exempt); err != nil || holdID == "" || tariff != "test-v1" || exempt {
		t.Fatalf("evaluation snapshot invalid: %s %s %t %v", holdID, tariff, exempt, err)
	}
	var ownerJob, state string
	if err := database.Reader().QueryRowContext(ctx, engine.Bind("SELECT job_id,state FROM commerce_holds WHERE id=$1"), holdID).Scan(&ownerJob, &state); err != nil || ownerJob != jobID || state != "active" {
		t.Fatal("successful upload failed to transfer hold", ownerJob, state, err)
	}
	if err := engine.CheckInvariants(ctx); err != nil {
		t.Fatal(err)
	}
}
