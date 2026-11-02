package gemini

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/genai"
)

// clientSlot holds a Gemini client and its cooldown state.
type clientSlot struct {
	client        *genai.Client
	maskedKey     string
	mu            sync.RWMutex
	cooldownUntil time.Time
}

// isAvailable reports whether the slot's cooldown has expired.
func (s *clientSlot) isAvailable(now time.Time) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	return !now.Before(s.cooldownUntil)
}

// markCooldown extends the slot's cooldown without shortening an existing one.
func (s *clientSlot) markCooldown(duration time.Duration) {
	until := time.Now().Add(duration)

	s.mu.Lock()
	defer s.mu.Unlock()

	if until.After(s.cooldownUntil) {
		s.cooldownUntil = until
	}
}

// clientPool distributes requests across Gemini clients.
type clientPool struct {
	slots   []*clientSlot
	counter atomic.Uint64
}

// newClientPool initializes one Gemini client per API key.
func newClientPool(ctx context.Context, keys []string) (*clientPool, error) {
	if len(keys) == 0 {
		return nil, fmt.Errorf("no API keys provided")
	}

	pool := &clientPool{
		slots: make([]*clientSlot, 0, len(keys)),
	}

	for _, key := range keys {
		client, err := genai.NewClient(ctx, &genai.ClientConfig{
			APIKey:     key,
			Backend:    genai.BackendGeminiAPI,
			HTTPClient: &http.Client{Transport: retryCaptureTransport{base: http.DefaultTransport}, Timeout: 90 * time.Second},
		})
		if err != nil {
			return nil, fmt.Errorf("initialize Gemini client: %w", err)
		}

		maskedKey := "..." + key
		if len(key) > 4 {
			maskedKey = "..." + key[len(key)-4:]
		}

		pool.slots = append(pool.slots, &clientSlot{
			client:    client,
			maskedKey: maskedKey,
		})
	}

	return pool, nil
}

// pick selects the next available client and returns nil when every key is cooling down.
func (p *clientPool) pick() *clientSlot {
	n := len(p.slots)
	if n == 0 {
		return nil
	}

	start := int((p.counter.Add(1) - 1) % uint64(n))
	now := time.Now()

	for i := range n {
		slot := p.slots[(start+i)%n]
		if slot.isAvailable(now) {
			return slot
		}
	}

	return nil
}

// count returns the number of clients in the pool.
func (p *clientPool) count() int {
	return len(p.slots)
}

// wait never chooses a cooling key. Cancellation and shutdown interrupt waiting.
func (p *clientPool) wait(ctx context.Context) (*clientSlot, error) {
	for {
		if slot := p.pick(); slot != nil {
			return slot, nil
		}
		until := time.Now().Add(time.Hour)
		for _, slot := range p.slots {
			slot.mu.RLock()
			if slot.cooldownUntil.Before(until) {
				until = slot.cooldownUntil
			}
			slot.mu.RUnlock()
		}
		timer := time.NewTimer(max(time.Until(until), time.Millisecond))
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		}
	}
}
