package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	v1 "github.com/aleemkin/reka-contracts/rpc/v1"
	"github.com/aleemkin/reka-inference/internal/speech"
	"github.com/aleemkin/reka-platform/telemetry"
	"github.com/aleemkin/reka-platform/transport"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
)

type service struct {
	v1.UnimplementedWhisperServer
	client interface {
		Transcribe(context.Context, *v1.TranscriptionRequest) (*v1.Transcript, error)
	}
	slots     chan struct{}
	admission interface {
		Reserve(context.Context, *v1.TranscriptionRequest, int64) error
		Settle(context.Context, string, string) error
	}
}

func (s *service) Transcribe(ctx context.Context, r *v1.TranscriptionRequest) (*v1.Transcript, error) {
	if role := transport.Role(ctx); role != "core" && role != "operator" {
		return nil, status.Error(codes.PermissionDenied, "service identity denied")
	}
	duration, err := speech.ValidateWAV(r.Wav)
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, "invalid audio")
	}
	if speech.ValidateOptions(r) != nil || r.TenantId == "" || len(r.InvocationId) != 32 {
		return nil, status.Error(codes.InvalidArgument, "invalid speech identity or options")
	}
	select {
	case s.slots <- struct{}{}:
		defer func() { <-s.slots }()
	default:
		return nil, status.Error(codes.ResourceExhausted, "speech service busy")
	}
	c, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if err := s.admission.Reserve(c, r, int64(duration)); err != nil {
		var retry interface{ RetryAt() time.Time }
		if errors.As(err, &retry) {
			st := status.New(codes.ResourceExhausted, "speech quota exhausted")
			st, _ = st.WithDetails(&errdetails.RetryInfo{RetryDelay: durationpb.New(max(time.Second, time.Until(retry.RetryAt())))})
			return nil, st.Err()
		}
		slog.ErrorContext(ctx, "speech admission unavailable", "error", err)
		return nil, status.Error(codes.Unavailable, "speech admission unavailable")
	}
	out, err := s.client.Transcribe(c, r)
	outcome := ""
	if err == nil {
		outcome = "success"
	} else {
		var p *speech.ProviderError
		if errors.As(err, &p) && p.Status >= 400 && p.Status < 500 && p.Status != 408 {
			outcome = "failed"
		}
	}
	if outcome != "" {
		settle, stop := context.WithTimeout(context.WithoutCancel(ctx), 3*time.Second)
		if e := s.admission.Settle(settle, r.InvocationId, outcome); e != nil {
			transport.Event(ctx, "speech.accounting_failure")
			slog.ErrorContext(ctx, "speech usage settlement failed", "error", e)
		}
		stop()
	}
	if err != nil {
		if c.Err() != nil {
			return nil, status.FromContextError(c.Err()).Err()
		}
		slog.ErrorContext(ctx, "hosted speech failed", "error", err)
		var p *speech.ProviderError
		if errors.As(err, &p) && p.Status == 429 {
			return nil, status.Error(codes.ResourceExhausted, "speech provider busy")
		}
		return nil, status.Error(codes.Unavailable, "speech unavailable")
	}
	return out, nil
}
func main() {
	if err := run(); err != nil {
		slog.Error("whisper stopped", "error", err)
		os.Exit(1)
	}
}
func run() error {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	obs, err := telemetry.Init(ctx, telemetry.Config{ServiceName: "reka-whisper", Socket: os.Getenv("OTEL_SOCKET"), LogPath: os.Getenv("LOG_PATH")}, nil)
	if err != nil {
		return err
	}
	slog.SetDefault(obs.Logger)
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		obs.Shutdown(c)
	}()
	token, err := os.ReadFile(os.Getenv("CLOUDFLARE_AI_TOKEN_FILE"))
	if err != nil {
		return errors.New("workers AI token file required")
	}
	client, err := speech.New(os.Getenv("CLOUDFLARE_ACCOUNT_ID"), strings.TrimSpace(string(token)))
	if err != nil {
		return err
	}
	admission, err := speech.NewAdmission(os.Getenv("COMMERCE_RPC_TARGET"), os.Getenv("CLOUDFLARE_ACCOUNT_ID"))
	if err != nil {
		return err
	}
	defer admission.Close()
	server, health, err := transport.NewServer("core", "operator", "whisper")
	if err != nil {
		return err
	}
	v1.RegisterWhisperServer(server, &service{client: client, slots: make(chan struct{}, 2), admission: admission})
	address := os.Getenv("RPC_LISTEN")
	if address == "" {
		address = ":9092"
	}
	return transport.Serve(ctx, server, health, address)
}
