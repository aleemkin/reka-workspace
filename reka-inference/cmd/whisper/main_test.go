package main

import (
	"context"
	"encoding/binary"
	"errors"
	"net"
	"sync/atomic"
	"testing"
	"time"

	commerce "github.com/aleemkin/reka-commerce/accounting"
	v1 "github.com/aleemkin/reka-contracts/rpc/v1"
	"github.com/aleemkin/reka-platform/transport"
	"github.com/aleemkin/reka-platform/transport/testkit"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type fakeProvider struct {
	calls atomic.Int64
	err   error
}

func (f *fakeProvider) Transcribe(context.Context, *v1.TranscriptionRequest) (*v1.Transcript, error) {
	f.calls.Add(1)
	if f.err != nil {
		return nil, f.err
	}
	return &v1.Transcript{Text: "transcript"}, nil
}

type fakeAdmission struct {
	calls, settled atomic.Int64
	err            error
	t              *testing.T
}

func (f *fakeAdmission) Reserve(ctx context.Context, r *v1.TranscriptionRequest, duration int64) error {
	f.calls.Add(1)
	if duration != 1000 || r.TenantId != "owner" || r.InvocationId != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		f.t.Error("speech admission identity or duration lost")
	}
	return f.err
}
func (f *fakeAdmission) Settle(ctx context.Context, id, outcome string) error {
	f.settled.Add(1)
	if id != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" || outcome != "success" {
		f.t.Error("incorrect speech settlement")
	}
	return nil
}
func testWAV() []byte {
	w := make([]byte, 32044)
	copy(w, "RIFF")
	binary.LittleEndian.PutUint32(w[4:8], uint32(len(w)-8))
	copy(w[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(w[16:20], 16)
	binary.LittleEndian.PutUint16(w[20:22], 1)
	binary.LittleEndian.PutUint16(w[22:24], 1)
	binary.LittleEndian.PutUint32(w[24:28], 16000)
	binary.LittleEndian.PutUint32(w[28:32], 32000)
	binary.LittleEndian.PutUint16(w[32:34], 2)
	binary.LittleEndian.PutUint16(w[34:36], 16)
	copy(w[36:], "data")
	binary.LittleEndian.PutUint32(w[40:44], 32000)
	return w
}
func TestSpeechAdmissionPrecedesPaidCallAndInterruptedOutcomeStaysUnknown(t *testing.T) {
	for _, tc := range []struct {
		name                string
		admission, provider error
		code                codes.Code
		calls, settled      int64
	}{
		{name: "success", code: codes.OK, calls: 1, settled: 1},
		{name: "quota", admission: &commerce.RetryError{At: time.Now().Add(time.Hour)}, code: codes.ResourceExhausted},
		{name: "interrupted", provider: errors.New("request interrupted"), code: codes.Unavailable, calls: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pki := testkit.New(t)
			pki.Role("whisper")
			server, _, err := transport.NewServer("core", "operator")
			if err != nil {
				t.Fatal(err)
			}
			provider := &fakeProvider{err: tc.provider}
			admission := &fakeAdmission{err: tc.admission, t: t}
			v1.RegisterWhisperServer(server, &service{client: provider, admission: admission, slots: make(chan struct{}, 2)})
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			go server.Serve(l)
			defer server.Stop()
			defer l.Close()
			pki.Role("core")
			conn, err := transport.Dial(l.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, err = v1.NewWhisperClient(conn).Transcribe(ctx, &v1.TranscriptionRequest{Wav: testWAV(), TenantId: "owner", InvocationId: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", OperationId: "practice"})
			if status.Code(err) != tc.code || provider.calls.Load() != tc.calls || admission.settled.Load() != tc.settled {
				t.Fatalf("incorrect admission/outcome: err=%v calls=%d settled=%d", err, provider.calls.Load(), admission.settled.Load())
			}
		})
	}
}
