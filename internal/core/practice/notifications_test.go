package practice

import (
	"context"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/platform/testdb"
)

func TestAttemptWakeFansOutAndUnsubscribes(t *testing.T) {
	n := NewNotifications()
	a, stopA := n.subscribe("a")
	defer stopA()
	alsoA, stopAlso := n.subscribe("a")
	b, stopB := n.subscribe("b")
	defer stopB()
	n.wake("a")
	for _, ch := range []<-chan struct{}{a, alsoA} {
		select {
		case <-ch:
		default:
			t.Fatal("subscriber not woken")
		}
	}
	select {
	case <-b:
		t.Fatal("unrelated attempt woken")
	default:
	}
	stopAlso()
	n.wake("")
	select {
	case <-b:
	default:
		t.Fatal("reconnect did not wake reader")
	}
	select {
	case <-alsoA:
		t.Fatal("unsubscribed waiter woken")
	default:
	}
}

func TestAttemptWakeAcrossDatabaseConnections(t *testing.T) {
	pool, _ := testdb.Open(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	n := NewNotifications()
	ch, unsubscribe := n.subscribe("attempt-a")
	defer unsubscribe()
	done := make(chan struct{})
	go func() { defer close(done); n.Listen(ctx, pool) }()
	select {
	case <-ch:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := pool.ExecContext(ctx, "SELECT pg_notify('reka_attempts','attempt-a')"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-ch:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("listener leaked")
	}
}
