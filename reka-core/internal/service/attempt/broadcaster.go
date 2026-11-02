package attempt

import "sync"

// Broadcaster provides an in-memory Pub/Sub notification mechanism
// enabling zero-latency long-polling for attempt evaluations without repeated database polling.
type Broadcaster struct {
	mu          sync.Mutex
	subscribers map[string][]chan struct{}
}

// NewBroadcaster creates an initialized Broadcaster.
func NewBroadcaster() *Broadcaster {
	return &Broadcaster{
		subscribers: make(map[string][]chan struct{}),
	}
}

// Subscribe registers a listener channel for events on attemptID, returning
// the listener channel and an idempotent unsubscription cleanup function.
func (b *Broadcaster) Subscribe(attemptID string) (chan struct{}, func()) {
	b.mu.Lock()
	defer b.mu.Unlock()

	ch := make(chan struct{}, 1)
	b.subscribers[attemptID] = append(b.subscribers[attemptID], ch)

	unsubscribe := func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		subs := b.subscribers[attemptID]
		for i, c := range subs {
			if c == ch {
				b.subscribers[attemptID] = append(subs[:i], subs[i+1:]...)
				break
			}
		}
		if len(b.subscribers[attemptID]) == 0 {
			delete(b.subscribers, attemptID)
		}
	}

	return ch, unsubscribe
}

// Broadcast notifies all active subscribers waiting on attemptID without blocking.
func (b *Broadcaster) Broadcast(attemptID string) {
	b.mu.Lock()
	defer b.mu.Unlock()

	for _, ch := range b.subscribers[attemptID] {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
}
