// Package e2e runs Core, Inference and Commerce together over mTLS gRPC against
// one PostgreSQL database and a fake Workers AI endpoint. No paid calls are made.
package e2e

import (
	"context"
	"encoding/json"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/contracts/learning"
	pb "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	localbilling "github.com/aleemkin/reka/internal/core/billing"
	"github.com/aleemkin/reka/internal/core/billing/accounting"
	"github.com/aleemkin/reka/internal/core/billing/migrations"
	payments "github.com/aleemkin/reka/internal/core/billing/payments"
	commercerpc "github.com/aleemkin/reka/internal/core/billing/rpcserver"
	commercepool "github.com/aleemkin/reka/internal/core/billing/workersai"
	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/jobs"
	"github.com/aleemkin/reka/internal/core/llm/client"
	"github.com/aleemkin/reka/internal/core/service/attempt"
	practiceService "github.com/aleemkin/reka/internal/core/service/practice"
	"github.com/aleemkin/reka/internal/core/service/sync"
	"github.com/aleemkin/reka/internal/core/speech"
	"github.com/aleemkin/reka/internal/core/speech/asr"
	"github.com/aleemkin/reka/internal/core/speech/audio"
	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/core/testkit"
	"github.com/aleemkin/reka/internal/core/worker"
	inferencerpc "github.com/aleemkin/reka/internal/inference/rpcserver"
	"github.com/aleemkin/reka/internal/inference/workersai"
	"github.com/aleemkin/reka/internal/platform/transport"
	pki "github.com/aleemkin/reka/internal/platform/transport/testkit"
	pool "github.com/aleemkin/reka/internal/platform/workersai"
	"google.golang.org/grpc"
)

const (
	extractModel = "@cf/qwen/qwen3.8-27b"
	judgeModel   = "@cf/google/gemma-4-26b-a4b-it"
	rate         = 1000 // paise per million neurons
)

// serve starts a gRPC server with the current PKI role and returns its address.
func serve(t *testing.T, register func(*grpc.Server), roles ...string) string {
	t.Helper()
	server, _, err := transport.NewServerTimeout(transport.TaskTimeout, roles...)
	if err != nil {
		t.Fatal(err)
	}
	register(server)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(listener)
	t.Cleanup(server.Stop)
	return listener.Addr().String()
}

// A note uploaded to Core is extracted by Inference on the least-used healthy
// Workers AI account, and Commerce charges the tenant for the reported neurons.
func TestSpokenPracticeAcrossServices(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	database := testdb.Open(t)
	if err := migrations.Apply(ctx, database.Writer()); err != nil {
		t.Fatal(err)
	}
	fixture := testkit.NewLearning(t, database)
	fixture.Revision.Content = []byte("# Organelles\nMitochondria generate ATP for the cell. ATP supplies energy for cellular processes.")
	fixture.BuildNote()

	// Fake Workers AI: the first account's token is revoked; the second works.
	extraction, _ := json.Marshal(learning.ExtractionResponse{Concepts: []learning.ExtractedConcept{{
		Key: "mitochondria-atp", Title: "Mitochondria", Statement: "Mitochondria generate ATP for the cell. ATP supplies energy for cellular processes.", Kind: "mechanism", Importance: "core",
		KeyTerms: []learning.KeyTerm{{Term: "ATP"}}, Anchors: []learning.AnchorQuote{{Quote: "Mitochondria generate ATP"}},
	}}})
	cloudflare := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "Bearer revoked" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.Contains(r.URL.Path, "/ai/run/") {
			json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"text": "Mitochondria generate ATP. ATP supplies energy for cellular processes.", "language": "en"}})
			return
		}
		var request struct {
			Model    string `json:"model"`
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		content, neurons := extraction, 341.2
		system := request.Messages[0].Content
		switch {
		case strings.HasPrefix(system, "You write one"):
			var input struct {
				QType string `json:"requested_qtype"`
			}
			if err := json.Unmarshal([]byte(request.Messages[1].Content), &input); err != nil {
				t.Error(err)
			}
			content, _ = json.Marshal(learning.QuestionResponse{QType: input.QType, QuestionText: "What do mitochondria generate, and what does that product supply to the cell?", ExpectedAnswer: "Mitochondria generate ATP, which supplies energy for cellular processes.", EstAnswerSeconds: 20, Rubric: []learning.RubricPoint{
				{ID: "r1", Text: "Product: Mitochondria generate ATP.", Weight: 1, Required: true, ConceptKey: "mitochondria-atp"},
				{ID: "r2", Text: "Purpose: ATP supplies energy for cellular processes.", Weight: 1, Required: true, ConceptKey: "mitochondria-atp"},
			}})
			neurons = 127.2
		case strings.HasPrefix(system, "You are a rigorous"):
			content, _ = json.Marshal(learning.JudgeResponse{Points: []learning.PointVerdict{{ID: "r1", Verdict: "hit", Evidence: "Mitochondria generate ATP"}, {ID: "r2", Verdict: "hit", Evidence: "ATP supplies energy for cellular processes"}}, Contradictions: []learning.Contradiction{}, JudgeConfidence: 1, FeedbackSpoken: "Correct. ATP supplies cellular energy."})
			neurons = 63.2
		}
		body, _ := json.Marshal(map[string]any{
			"model":   request.Model,
			"choices": []any{map[string]any{"message": map[string]string{"content": string(content)}, "finish_reason": "stop"}},
			"usage":   map[string]any{"prompt_tokens": 900, "completion_tokens": 120, "neurons": neurons},
		})
		w.Write(body)
	}))
	defer cloudflare.Close()
	accounts := []pool.Account{
		{Name: "a-revoked", AccountID: strings.Repeat("a", 32), APIToken: "revoked", Weight: 1},
		{Name: "b-healthy", AccountID: strings.Repeat("b", 32), APIToken: "valid", Weight: 1},
	}

	// Commerce.
	engine, err := accounting.New(ctx, database.Writer(), accounting.Config{Mode: accounting.ModeEnforced, RequireRecoveryGate: true, CheckpointKey: make([]byte, 32), Rates: []accounting.RateCard{{Version: "v1", PaisePerMillionNeurons: rate}}})
	if err != nil {
		t.Fatal(err)
	}
	if err = engine.SetRecoveryGate(ctx, true, true); err != nil {
		t.Fatal(err)
	}
	if err = engine.Adjust(ctx, fixture.User.ID, "fund", 100_000_000, "test funds"); err != nil {
		t.Fatal(err)
	}
	ledger, err := commercepool.New(ctx, database.Writer(), engine, accounts)
	if err != nil {
		t.Fatal(err)
	}
	certs := pki.New(t)
	certs.Role("core")
	commerceAddr := serve(t, func(s *grpc.Server) {
		pb.RegisterAdmissionServer(s, &commercerpc.Server{Engine: engine, WorkersAI: ledger})
	}, "core", "inference")

	// Inference.
	certs.Role("inference")
	conn, err := transport.DialTimeout(commerceAddr, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	admission, err := commerce.NewClient(ctx, conn)
	if err != nil {
		t.Fatal(err)
	}
	defer admission.Close()
	upstream, err := workersai.NewClient(accounts, cloudflare.URL)
	if err != nil {
		t.Fatal(err)
	}
	generator, err := workersai.NewGenerator(upstream, admission, 400)
	if err != nil {
		t.Fatal(err)
	}
	transcriber, err := workersai.NewTranscriber(upstream, admission, "@cf/openai/whisper-large-v3-turbo", 47)
	if err != nil {
		t.Fatal(err)
	}
	inferenceAddr := serve(t, func(s *grpc.Server) {
		pb.RegisterLanguageModelServer(s, &inferencerpc.Learning{Provider: generator, Models: inferencerpc.Models{Extract: extractModel, Question: extractModel, Judge: judgeModel}})
		pb.RegisterWhisperServer(s, inferencerpc.NewSpeech(transcriber, 2))
	}, "core")

	// Core worker.
	certs.Role("core")
	learningClient, err := client.NewGRPC(inferenceAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer learningClient.Close()
	coreCommerce := &localbilling.Local{Engine: engine, Payments: &payments.Service{Engine: engine}}
	queue := jobs.NewJobQueue(fixture.Store.Jobs())
	queue.Commerce = coreCommerce
	queue.NeuronCeilings = coreCommerce.Config().TaskNeuronCeilings
	runner := jobs.NewRunner(queue)
	worker.NewService(worker.Config{Store: fixture.Store, LLMProvider: learningClient, Clock: model.RealClock{}, IDGen: model.NewULIDGen(), JobQueue: queue}).Register(runner)

	payload := sync.ExtractNoteJobPayload{NoteID: fixture.Note.ID, RevisionID: fixture.Revision.ID, VaultID: fixture.Vault.ID}
	if err = queue.EnqueueTx(fixture.Context, queue.Repo, "extract_note", 1, payload, "extract:"+fixture.Revision.ID, 0); err != nil {
		t.Fatal(err)
	}
	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	go queue.Listen(runCtx, database.Writer())
	runner.Start(runCtx)
	defer runner.Stop(context.Background())

	var status string
	for status != "done" {
		if err = database.Reader().QueryRowContext(ctx, "SELECT status FROM jobs WHERE kind='extract_note'").Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status == "failed" || status == "dead" {
			var reason string
			_ = database.Reader().QueryRowContext(ctx, "SELECT COALESCE(last_error,'') FROM jobs WHERE kind='extract_note'").Scan(&reason)
			t.Fatalf("extraction job %s: %s", status, reason)
		}
		select {
		case <-ctx.Done():
			t.Fatal("extraction did not finish")
		case <-time.After(50 * time.Millisecond):
		}
	}

	concepts, err := fixture.Store.Concepts().GetConceptsByNoteID(fixture.Context, fixture.Note.ID)
	if err != nil || len(concepts) != 1 || concepts[0].Concept.Key != "mitochondria-atp" {
		t.Fatalf("concepts=%+v err=%v", concepts, err)
	}
	// Extraction tried the revoked account once, then succeeded on the healthy one.
	rows, err := database.Reader().QueryContext(ctx, "SELECT account,outcome,neurons FROM workers_ai_calls WHERE task='extract_note' ORDER BY reserved_at,id")
	if err != nil {
		t.Fatal(err)
	}
	var attempts []string
	for rows.Next() {
		var account, outcome string
		var neurons int64
		if err = rows.Scan(&account, &outcome, &neurons); err != nil {
			t.Fatal(err)
		}
		attempts = append(attempts, account+"/"+outcome+"/"+strconv.FormatInt(neurons, 10))
	}
	rows.Close()
	if strings.Join(attempts, ",") != "a-revoked/failed/0,b-healthy/success/342" {
		t.Fatalf("extraction attempts: %v", attempts)
	}
	var cooling int64
	if err = database.Reader().QueryRowContext(ctx, "SELECT cooldown_until FROM workers_ai_accounts WHERE name='a-revoked'").Scan(&cooling); err != nil || cooling <= time.Now().UnixMilli() {
		t.Fatalf("revoked account not cooling down: %d %v", cooling, err)
	}

	// Commerce charged the extraction job exactly the reported neurons.
	var jobID string
	if err = database.Reader().QueryRowContext(ctx, "SELECT id FROM jobs WHERE kind='extract_note'").Scan(&jobID); err != nil {
		t.Fatal(err)
	}
	usage, err := engine.ListUsage(ctx, fixture.User.ID, accounting.Page{})
	if err != nil {
		t.Fatal(err)
	}
	var charged int64
	for _, u := range usage {
		if u.JobID != jobID {
			continue
		}
		charged += u.ChargeUnits
		if u.Disposition == "charged" && (u.Neurons != 342 || u.Model != extractModel) {
			t.Fatalf("unexpected usage record %+v", u)
		}
	}
	if charged != 342*rate {
		t.Fatalf("extraction charged %d units, want %d", charged, 342*rate)
	}
	// The generated question is provisioned by the real API-side practice service.
	var questionReady bool
	for !questionReady {
		if err = database.Reader().QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM question_versions)").Scan(&questionReady); err != nil {
			t.Fatal(err)
		}
		if !questionReady {
			select {
			case <-ctx.Done():
				t.Fatal("question not generated")
			case <-time.After(20 * time.Millisecond):
			}
		}
	}
	next, err := practiceService.NewService(fixture.Store).GetNextItem(fixture.Context, fixture.Vault.ID)
	if err != nil || next.Done || next.AttemptID == "" {
		t.Fatalf("next=%+v err=%v", next, err)
	}
	asrClient, err := asr.NewGRPCEngine(inferenceAddr)
	if err != nil {
		t.Fatal(err)
	}
	defer asrClient.Close()
	attemptsService := attempt.NewService(fixture.Store, speech.NewService(asrClient), queue, model.NewULIDGen(), model.RealClock{})
	notifications := attempt.NewNotifications()
	attemptsService.SetNotifications(notifications)
	notificationDone := make(chan struct{})
	go func() { defer close(notificationDone); notifications.Listen(runCtx, database.Writer()) }()
	defer func() { stop(); <-notificationDone }()
	samples := make([]float32, 24000)
	for i := 4000; i < 20000; i++ {
		samples[i] = float32(.5 * math.Sin(2*math.Pi*400*float64(i)/16000))
	}
	wav, err := audio.EncodeWAV(samples, 16000)
	if err != nil {
		t.Fatal(err)
	}
	audioCtx, release, err := attemptsService.ReserveAudio(fixture.Context, next.AttemptID, coreCommerce)
	if err != nil {
		t.Fatal(err)
	}
	_, err = attemptsService.SubmitAudio(audioCtx, next.AttemptID, wav)
	release()
	if err != nil {
		t.Fatal(err)
	}
	result, err := attemptsService.GetStatus(fixture.Context, next.AttemptID, 10*time.Second)
	if err != nil || result.Status != "completed" {
		t.Fatalf("grade=%+v err=%v", result, err)
	}
	runner.Stop(ctx)
	review, err := fixture.Store.ReviewLogs().GetActiveReviewLogByAttemptID(fixture.Context, next.AttemptID)
	if err != nil || review == nil {
		t.Fatalf("review=%+v err=%v", review, err)
	}
	schedule, err := fixture.Store.Concepts().GetSchedule(fixture.Context, concepts[0].Concept.ID)
	if err != nil || schedule == nil || schedule.Reps != 1 || schedule.Stability <= 0 {
		t.Fatalf("schedule=%+v err=%v", schedule, err)
	}
	var languageNeurons, chargedUnits, activeHolds, speechCalls, speechInvocations int64
	if err = database.Reader().QueryRowContext(ctx, "SELECT COALESCE(SUM(neurons),0) FROM workers_ai_calls WHERE task<>'speech' AND outcome='success'").Scan(&languageNeurons); err != nil {
		t.Fatal(err)
	}
	if err = database.Reader().QueryRowContext(ctx, "SELECT COALESCE(SUM(charge_units),0) FROM commerce_invocations WHERE tenant_id=$1", fixture.User.ID).Scan(&chargedUnits); err != nil {
		t.Fatal(err)
	}
	if languageNeurons < 342+128+64 || chargedUnits != languageNeurons*rate {
		t.Fatalf("neurons=%d charged=%d", languageNeurons, chargedUnits)
	}
	if err = database.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM commerce_holds WHERE state='active'").Scan(&activeHolds); err != nil || activeHolds != 0 {
		t.Fatalf("unreleased holds=%d: %v", activeHolds, err)
	}
	if err = database.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM workers_ai_calls WHERE task='speech' AND outcome='success' AND neurons>0").Scan(&speechCalls); err != nil || speechCalls != 1 {
		t.Fatalf("speech calls=%d: %v", speechCalls, err)
	}
	if err = database.Reader().QueryRowContext(ctx, "SELECT COUNT(*) FROM commerce_invocations WHERE model LIKE '%whisper%'").Scan(&speechInvocations); err != nil || speechInvocations != 0 {
		t.Fatalf("speech charged: %d %v", speechInvocations, err)
	}

	if err = engine.CheckInvariants(ctx); err != nil {
		t.Fatal(err)
	}
}
