package rpcserver

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/aleemkin/reka/internal/contracts/commerce"
	v1 "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	"github.com/aleemkin/reka/internal/inference/workersai"
	"github.com/aleemkin/reka/internal/platform/transport"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
)

// SpeechTimeout bounds one transcription, including admission and settlement.
const SpeechTimeout = 90 * time.Second

// Transcriber converts validated audio into a transcript.
type Transcriber interface {
	Transcribe(context.Context, *v1.TranscriptionRequest) (*v1.Transcript, error)
}

// Speech serves transcription with a bounded number of concurrent requests per replica.
type Speech struct {
	v1.UnimplementedWhisperServer
	Transcriber Transcriber
	slots       chan struct{}
}

// NewSpeech returns a speech server that runs at most concurrency requests at once.
func NewSpeech(t Transcriber, concurrency int) *Speech {
	return &Speech{Transcriber: t, slots: make(chan struct{}, max(concurrency, 1))}
}

func (s *Speech) Transcribe(ctx context.Context, r *v1.TranscriptionRequest) (*v1.Transcript, error) {
	if role := transport.Role(ctx); role != "core" && role != "operator" {
		return nil, status.Error(codes.PermissionDenied, "service identity denied")
	}
	if _, err := workersai.ValidateWAV(r.Wav); err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid audio")
	}
	if workersai.ValidateOptions(r) != nil || r.TenantId == "" || len(r.InvocationId) != 32 {
		return nil, status.Error(codes.InvalidArgument, "invalid speech identity or options")
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return nil, status.Error(codes.ResourceExhausted, "speech service busy")
	}
	ctx, cancel := context.WithTimeout(ctx, SpeechTimeout)
	defer cancel()
	out, err := s.Transcriber.Transcribe(ctx, r)
	if err == nil {
		return out, nil
	}
	if ctx.Err() != nil {
		return nil, status.FromContextError(ctx.Err()).Err()
	}
	var retry interface{ RetryAt() time.Time }
	if errors.As(err, &retry) {
		st := status.New(codes.ResourceExhausted, "speech capacity exhausted")
		st, _ = st.WithDetails(&errdetails.RetryInfo{RetryDelay: durationpb.New(max(time.Second, time.Until(retry.RetryAt())))})
		return nil, st.Err()
	}
	var upstream *workersai.APIError
	if errors.As(err, &upstream) && upstream.Status == http.StatusTooManyRequests {
		return nil, status.Error(codes.ResourceExhausted, "speech provider busy")
	}
	if errors.Is(err, commerce.ErrInvalidRequest) {
		return nil, status.Error(codes.InvalidArgument, "invalid speech request")
	}
	slog.ErrorContext(ctx, "transcription failed", "error_type", errorType(err))
	return nil, status.Error(codes.Unavailable, "speech unavailable")
}
