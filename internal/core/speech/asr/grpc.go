package asr

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	v1 "github.com/aleemkin/reka/internal/contracts/rpc/v1"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/speech/audio"
	"github.com/aleemkin/reka/internal/platform/transport"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"time"
	"unicode/utf8"
)

var ErrOutcomeUnknown = errors.New("transcription outcome unknown; recover before retrying")

type GRPCEngine struct {
	conn    *grpc.ClientConn
	service v1.WhisperClient
}

func NewGRPCEngine(target string) (*GRPCEngine, error) {
	c, err := transport.Dial(target)
	if err != nil {
		return nil, err
	}
	return &GRPCEngine{conn: c, service: v1.NewWhisperClient(c)}, nil
}
func (c *GRPCEngine) Close() error                   { return c.conn.Close() }
func (c *GRPCEngine) Ping(ctx context.Context) error { return transport.Check(ctx, c.conn) }
func (c *GRPCEngine) Transcribe(ctx context.Context, pcm []float32, o TranscribeOpts) (*Transcript, error) {
	if len(pcm) == 0 {
		return &Transcript{}, nil
	}
	if len(pcm) > 16000*300 {
		return nil, errors.New("audio exceeds five minutes")
	}
	principal, err := identity.Require(ctx)
	if err != nil {
		return nil, err
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return nil, err
	}
	invocation := hex.EncodeToString(id[:])
	wav, err := audio.EncodeWAV(pcm, 16000)
	if err != nil {
		return nil, err
	}
	prompt := o.InitialPrompt
	if len(prompt) > 600 {
		n := 600
		for n > 0 && !utf8.ValidString(prompt[:n]) {
			n--
		}
		prompt = prompt[:n]
	}
	r, err := c.service.Transcribe(ctx, &v1.TranscriptionRequest{Wav: wav, TenantId: principal.UserID, InvocationId: invocation, OperationId: invocation, Language: o.Language, InitialPrompt: prompt, VadFilter: o.VAD, BeamSize: int32(o.Beam)})
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		switch status.Code(err) {
		case codes.DeadlineExceeded:
			return nil, context.DeadlineExceeded
		case codes.Canceled:
			return nil, context.Canceled
		case codes.ResourceExhausted:
			at := time.Now().Add(time.Minute)
			for _, d := range status.Convert(err).Details() {
				if retry, ok := d.(*errdetails.RetryInfo); ok {
					at = time.Now().Add(retry.RetryDelay.AsDuration())
				}
			}
			return nil, &BusyError{At: at}
		}
		return nil, errors.Join(ErrOutcomeUnknown, err)
	}
	out := &Transcript{Text: r.Text, Language: r.Language, WordTimingAvailable: r.WordTimingAvailable}
	for _, s := range r.Segments {
		out.Segments = append(out.Segments, Segment{StartMS: int(s.StartMs), EndMS: int(s.EndMs), Text: s.Text, AvgLogprob: s.AvgLogprob, NoSpeechProb: s.NoSpeechProb, CompressionRatio: s.CompressionRatio})
	}
	for _, w := range r.Words {
		out.Words = append(out.Words, Word{Word: w.Word, StartMS: int(w.StartMs), EndMS: int(w.EndMs), Probability: w.Probability})
	}
	return out, nil
}

type BusyError struct{ At time.Time }

func (e *BusyError) Error() string      { return "speech temporarily unavailable" }
func (e *BusyError) RetryAt() time.Time { return e.At }
