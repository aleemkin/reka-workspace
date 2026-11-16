package practice

import (
	"context"
	"database/sql"
	"sync"

	"github.com/aleemkin/reka/internal/core/store/postgres"
)

// Notifications fans database wake hints out to this process's long polls.
// It never carries results or replaces authorization and database reads.
type Notifications struct {
	mu      sync.Mutex
	waiters map[string]map[chan struct{}]struct{}
}

func NewNotifications() *Notifications {
	return &Notifications{waiters: make(map[string]map[chan struct{}]struct{})}
}

func (n *Notifications) Listen(ctx context.Context, pool *sql.DB) {
	postgres.Listen(ctx, pool, "reka_attempts", n.wake)
}

func (n *Notifications) subscribe(id string) (<-chan struct{}, func()) {
	if n == nil {
		return nil, func() {}
	}
	ch := make(chan struct{}, 1)
	n.mu.Lock()
	if n.waiters[id] == nil {
		n.waiters[id] = make(map[chan struct{}]struct{})
	}
	n.waiters[id][ch] = struct{}{}
	n.mu.Unlock()
	return ch, func() {
		n.mu.Lock()
		delete(n.waiters[id], ch)
		if len(n.waiters[id]) == 0 {
			delete(n.waiters, id)
		}
		n.mu.Unlock()
	}
}

func (n *Notifications) wake(id string) {
	n.mu.Lock()
	defer n.mu.Unlock()
	for key, waiters := range n.waiters {
		if id != "" && key != id {
			continue
		}
		for ch := range waiters {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
}

func (s *Submissions) SetNotifications(n *Notifications) { s.notifications = n }
