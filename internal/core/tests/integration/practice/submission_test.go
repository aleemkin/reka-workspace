package practice_test

import (
	"context"
	"errors"
	"github.com/aleemkin/reka/internal/core/jobs"
	attemptservice "github.com/aleemkin/reka/internal/core/service/attempt"
	"github.com/aleemkin/reka/internal/core/service/practice"
	"github.com/aleemkin/reka/internal/core/speech"
	"github.com/aleemkin/reka/internal/core/speech/asr"
	"github.com/aleemkin/reka/internal/core/speech/audio"
	"github.com/aleemkin/reka/internal/core/store"
	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/core/testkit"
	"math"
	"sync/atomic"
	"testing"
	"time"
)

type gatedSpeech struct {
	calls            atomic.Int32
	started, release chan struct{}
}

func (g *gatedSpeech) Ping(context.Context) error { return nil }
func (g *gatedSpeech) Transcribe(ctx context.Context, _ []float32, _ asr.TranscribeOpts) (*asr.Transcript, error) {
	if g.calls.Add(1) == 1 {
		close(g.started)
	}
	select {
	case <-g.release:
		return &asr.Transcript{Text: "A valid spoken answer."}, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func TestTwoSubmittersDispatchTranscriptionOnce(t *testing.T) {
	db := testdb.Open(t)
	f := testkit.NewLearning(t, db).BuildQuestion()
	q, err := practice.NewService(f.Store).GetNextItem(f.Context, f.Vault.ID)
	if err != nil {
		t.Fatal(err)
	}
	provider := &gatedSpeech{started: make(chan struct{}), release: make(chan struct{})}
	queue := jobs.NewJobQueue(f.Store.Jobs())
	service := attemptservice.NewService(f.Store, speech.NewService(provider), queue, nil, nil)
	samples := make([]float32, 32000)
	for i := 4000; i < 28000; i++ {
		samples[i] = float32(.4 * math.Sin(2*math.Pi*400*float64(i)/16000))
	}
	wav, err := audio.EncodeWAV(samples, 16000)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(f.Context, 5*time.Second)
	defer cancel()
	first := make(chan error, 1)
	go func() { _, err := service.SubmitAudio(ctx, q.AttemptID, wav); first <- err }()
	select {
	case <-provider.started:
	case <-ctx.Done():
		t.Fatal("first dispatch did not start")
	}
	secondService := attemptservice.NewService(store.New(testdb.Peer(t, db)), speech.NewService(provider), queue, nil, nil)
	if _, err := secondService.SubmitAudio(ctx, q.AttemptID, wav); !errors.Is(err, attemptservice.ErrConflict) {
		t.Errorf("second submitter accepted: %v", err)
	}
	close(provider.release)
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	if provider.calls.Load() != 1 {
		t.Fatal("duplicate upstream dispatch")
	}
	if _, err := secondService.SubmitAudio(ctx, q.AttemptID, wav); err != nil {
		t.Fatal("accepted response replay failed", err)
	}
	if provider.calls.Load() != 1 {
		t.Fatal("accepted replay dispatched again")
	}
}
