package app

import (
	"context"
	"errors"
	"github.com/aleemkin/reka-core/internal/store/db"
	"sync/atomic"
)

type lifecycleState struct{ started, draining, stopped atomic.Bool }

func (s *lifecycleState) startup(context.Context) error {
	if !s.started.Load() || s.stopped.Load() {
		return errors.New("startup incomplete")
	}
	return nil
}
func (s *lifecycleState) live(context.Context) error {
	if s.stopped.Load() {
		return errors.New("stopped")
	}
	return nil
}

// Health checks reuse the same connections as production requests.
func (s *lifecycleState) readiness(database db.Database, checks []func(context.Context) error) func(context.Context) error {
	return func(ctx context.Context) error {
		if !s.started.Load() || s.draining.Load() {
			return errors.New("not serving")
		}
		if err := database.Reader().PingContext(ctx); err != nil {
			return err
		}
		for _, check := range checks {
			if err := check(ctx); err != nil {
				return err
			}
		}
		return nil
	}
}
