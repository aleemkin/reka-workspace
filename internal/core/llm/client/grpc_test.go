package client

import (
	"context"
	"errors"
	"net"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	"github.com/aleemkin/reka/internal/contracts/invocation"
	"github.com/aleemkin/reka/internal/contracts/learning"
	v1 "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/speech/asr"
	"github.com/aleemkin/reka/internal/platform/transport"
	"github.com/aleemkin/reka/internal/platform/transport/testkit"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials"
	"google.golang.org/grpc/status"
)

type fakeLanguage struct {
	v1.UnimplementedLanguageModelServer
	t *testing.T
}

func (s *fakeLanguage) ExtractConcepts(ctx context.Context, r *v1.ExtractConceptsRequest) (*v1.ExtractionResponse, error) {
	if r.NoteTitle == "check_deadline" {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > 331*time.Second {
			s.t.Error("server processing deadline unbounded")
		}
		return &v1.ExtractionResponse{}, nil
	}
	if r.NoteTitle == "block" {
		<-ctx.Done()
		return nil, status.FromContextError(ctx.Err()).Err()
	}
	if r.NoteTitle == "unfunded" {
		return nil, commerce.EncodeError(commerce.ErrBillingRequired)
	}
	if r.Identity.TenantId != "owner" || r.Identity.JobId != "job" || r.Identity.ClaimToken != "claim" || r.Identity.TariffVersion != "rate-v1" || r.TaskVersion != learning.TaskVersion || r.Content != "original source" {
		s.t.Error("routing/fencing snapshot lost")
	}
	return &v1.ExtractionResponse{Model: "actual-version", Concepts: []*v1.ExtractedConcept{{Key: "concept", Title: "Concept"}}}, nil
}

func (s *fakeLanguage) GenerateQuestion(ctx context.Context, r *v1.GenerateQuestionRequest) (*v1.QuestionResponse, error) {
	if r.TaskVersion != learning.TaskVersion || r.Primary.Key != "concept" || r.Qtype != "explain" {
		s.t.Error("question task input lost", r)
	}
	return &v1.QuestionResponse{QuestionText: "Explain ATP production", ExpectedAnswer: "Cellular respiration", Rubric: []*v1.RubricPoint{{Id: "r1", Text: "ATP production", Weight: 2, Required: true, ConceptKey: "concept"}}}, nil
}

func (s *fakeLanguage) JudgeAttempt(ctx context.Context, r *v1.JudgeAttemptRequest) (*v1.JudgeResponse, error) {
	if r.TaskVersion != learning.TaskVersion || r.Input.QuestionText != "Explain ATP production" || r.Input.Transcript != "Cells produce ATP" || len(r.Input.Rubric) != 1 || r.Input.Rubric[0].Text != "ATP production" {
		s.t.Error("judge task input lost", r)
	}
	return &v1.JudgeResponse{Points: []*v1.PointVerdict{{Id: "r1", Verdict: "hit", Evidence: "produce ATP"}}, FeedbackSpoken: "You explained ATP production.", JudgeConfidence: 0.9}, nil
}

type fakeWhisper struct{ v1.UnimplementedWhisperServer }

func (s *fakeWhisper) Transcribe(ctx context.Context, r *v1.TranscriptionRequest) (*v1.Transcript, error) {
	if r.InitialPrompt != "" && (len(r.InitialPrompt) != 597 || !utf8.ValidString(r.InitialPrompt)) {
		return nil, status.Error(codes.InvalidArgument, "bad prompt boundary")
	}
	if len(r.Wav) != 32044 {
		return nil, status.Error(codes.InvalidArgument, "bad audio")
	}
	return &v1.Transcript{Text: "test transcript", Language: "en", Segments: []*v1.Segment{{StartMs: 0, EndMs: 1000, Text: "test transcript"}}}, nil
}
func TestGRPCClientsPreserveRoutingUsageAndCancellation(t *testing.T) {
	pki := testkit.New(t)
	pki.Role("inference")
	server, _, err := transport.NewServerTimeout(transport.TaskTimeout, "core", "operator")
	if err != nil {
		t.Fatal(err)
	}
	v1.RegisterLanguageModelServer(server, &fakeLanguage{t: t})
	v1.RegisterWhisperServer(server, &fakeWhisper{})
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go server.Serve(l)
	defer server.Stop()
	defer l.Close()
	pki.Role("core")
	c, err := NewGRPC(l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tlsConfig, err := transport.TLSFromEnv(false)
	if err != nil {
		t.Fatal(err)
	}
	direct, err := grpc.NewClient(l.Addr().String(), grpc.WithTransportCredentials(credentials.NewTLS(tlsConfig)))
	if err != nil {
		t.Fatal(err)
	}
	defer direct.Close()
	long, stopLong := context.WithTimeout(context.Background(), 10*time.Minute)
	defer stopLong()
	if _, err = v1.NewLanguageModelClient(direct).ExtractConcepts(long, &v1.ExtractConceptsRequest{NoteTitle: "check_deadline"}); err != nil {
		t.Fatal(err)
	}
	if err = c.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	ctx = invocation.WithIdentity(ctx, invocation.Identity{TenantID: "owner", OperationID: "operation", JobID: "job", TariffVersion: "rate-v1", ClaimToken: "claim", HoldID: "hold", Pool: "interactive"})
	out, err := c.ExtractConcepts(ctx, "prompt", "original source", nil)
	if err != nil || out.Model != "actual-version" || len(out.Concepts) != 1 || out.Concepts[0].Key != "concept" {
		t.Fatalf("typed result changed: %+v %v", out, err)
	}
	question, err := c.GenerateQuestion(ctx, "explain", learning.ConceptContext{Key: "concept"}, nil)
	if err != nil || question.QuestionText != "Explain ATP production" || question.ExpectedAnswer != "Cellular respiration" || len(question.Rubric) != 1 || question.Rubric[0] != (learning.RubricPoint{ID: "r1", Text: "ATP production", Weight: 2, Required: true, ConceptKey: "concept"}) {
		t.Fatalf("question contract changed: %+v %v", question, err)
	}
	judgement, err := c.JudgeAttempt(ctx, learning.JudgeInput{QuestionText: question.QuestionText, ExpectedAnswer: question.ExpectedAnswer, Rubric: question.Rubric, Transcript: "Cells produce ATP"})
	if err != nil || len(judgement.Points) != 1 || judgement.Points[0].ID != "r1" || judgement.Points[0].Verdict != "hit" || judgement.Points[0].Evidence != "produce ATP" || judgement.FeedbackSpoken != "You explained ATP production." || judgement.JudgeConfidence != 0.9 {
		t.Fatalf("judge contract changed: %+v %v", judgement, err)
	}
	_, err = c.ExtractConcepts(ctx, "unfunded", "text", nil)
	var funds interface{ BillingBlocked() string }
	if !errors.As(err, &funds) || funds.BillingBlocked() != "billing_required" {
		t.Fatalf("billing classification lost: %v", err)
	}
	short, stop := context.WithTimeout(ctx, 30*time.Millisecond)
	defer stop()
	_, err = c.ExtractConcepts(short, "block", "text", nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("deadline lost: %v", err)
	}
	speech, err := asr.NewGRPCEngine(l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer speech.Close()
	transcript, err := speech.Transcribe(identity.WithPrincipal(ctx, identity.Principal{UserID: "owner"}), make([]float32, 16000), asr.TranscribeOpts{Language: "en", InitialPrompt: "a" + strings.Repeat("🙂", 200)})
	if err != nil || transcript.Text != "test transcript" || len(transcript.Words) != 0 || transcript.WordTimingAvailable {
		t.Fatalf("speech alignment fabricated: %+v %v", transcript, err)
	}
}
