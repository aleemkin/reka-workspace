package app

import (
	"context"
	"errors"

	"sync/atomic"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/store/testdb"
)

func TestLifecycleReadinessFollowsRequiredDependenciesAndDrain(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	database := testdb.Open(t)
	dependency := func() (func(context.Context) error, *atomic.Bool) {
		available := &atomic.Bool{}
		available.Store(true)
		return func(context.Context) error {
			if !available.Load() {
				return errors.New("unavailable")
			}
			return nil
		}, available
	}
	llmCheck, llmAvailable := dependency()
	whisperCheck, whisperAvailable := dependency()
	state := &lifecycleState{}
	ready := state.readiness(database, []func(context.Context) error{llmCheck, whisperCheck})
	if state.startup(ctx) == nil || ready(ctx) == nil || state.live(ctx) != nil {
		t.Fatal("initialization must be live but not started or ready")
	}
	state.started.Store(true)
	if err := ready(ctx); err != nil {
		t.Fatal(err)
	}
	if err := state.startup(ctx); err != nil {
		t.Fatal(err)
	}
	for _, dependency := range []*atomic.Bool{llmAvailable, whisperAvailable} {
		dependency.Store(false)
		if ready(ctx) == nil || state.live(ctx) != nil {
			t.Fatal("RPC dependency outage must withdraw readiness without restarting Core")
		}
		dependency.Store(true)
	}
	// An injected LLM provider requires no LLM RPC health check, while ASR remains required.
	if err := state.readiness(database, []func(context.Context) error{whisperCheck})(ctx); err != nil {
		t.Fatal(err)
	}
	state.draining.Store(true)
	if ready(ctx) == nil || state.live(ctx) != nil || state.startup(ctx) != nil {
		t.Fatal("draining must withdraw readiness while retaining process liveness")
	}
	state.draining.Store(false)
	if err := database.Close(); err != nil {
		t.Fatal(err)
	}
	if ready(ctx) == nil || state.live(ctx) != nil {
		t.Fatal("database outage must withdraw readiness without restarting Core")
	}
	state.stopped.Store(true)
	if state.live(ctx) == nil || state.startup(ctx) == nil {
		t.Fatal("stopped process still reports live or started")
	}
}
