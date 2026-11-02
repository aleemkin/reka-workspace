// Package gemini implements the upstream Google Gemini provider with multi-key pooling and rate limiting.
package gemini

import (
	"sync/atomic"
	"testing"
	"time"
)

func TestClientPoolRotationAndCooldown(t *testing.T) {
	s1 := &clientSlot{maskedKey: "...key1"}
	s2 := &clientSlot{maskedKey: "...key2"}
	s3 := &clientSlot{maskedKey: "...key3"}

	pool := &clientPool{
		slots:   []*clientSlot{s1, s2, s3},
		counter: atomic.Uint64{},
	}

	// 1. Verify standard round-robin distribution
	first := pool.pick()
	if first.maskedKey != "...key1" {
		t.Errorf("expected key1, got %s", first.maskedKey)
	}

	second := pool.pick()
	if second.maskedKey != "...key2" {
		t.Errorf("expected key2, got %s", second.maskedKey)
	}

	third := pool.pick()
	if third.maskedKey != "...key3" {
		t.Errorf("expected key3, got %s", third.maskedKey)
	}

	fourth := pool.pick()
	if fourth.maskedKey != "...key1" {
		t.Errorf("expected round-robin wrap to key1, got %s", fourth.maskedKey)
	}

	// 2. Put key2 on cooldown and verify failover
	s2.markCooldown(10 * time.Minute)

	// Next pick should be key2, but key2 is in cooldown, so it must failover to key3!
	picked := pool.pick()
	if picked.maskedKey != "...key3" {
		t.Errorf("expected failover to key3 when key2 is on cooldown, got %s", picked.maskedKey)
	}
}
