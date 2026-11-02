package attempt_test

import (
	"context"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/service/attempt"
)

func TestAttemptBroadcaster(t *testing.T) {
	b := attempt.NewBroadcaster()
	attemptID := "att-123"

	ch, unsub := b.Subscribe(attemptID)
	defer unsub()

	done := make(chan bool)
	go func() {
		<-ch
		done <- true
	}()

	b.Broadcast(attemptID)

	select {
	case <-done:
		// success
	case <-time.After(100 * time.Millisecond):
		t.Fatal("timed out waiting for broadcast")
	}
}

func TestAttemptService_AudioSubmit_Empty(t *testing.T) {
	svc := attempt.NewService(nil, nil, nil, nil, nil, nil, nil, nil)
	ctx := context.Background()

	_, err := svc.SubmitAudio(ctx, "att-1", []byte{})
	if err == nil {
		t.Fatal("expected error on empty audio, got nil")
	}
}
