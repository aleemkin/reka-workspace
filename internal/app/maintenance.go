package app

import (
	"context"
	"log/slog"
	"time"

	"github.com/aleemkin/reka/internal/ai"
	"github.com/aleemkin/reka/internal/ai/tutor"
)

func runAIMaintenance(ctx context.Context, aiService *ai.Service, tutorService *tutor.Service) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if ctx.Err() != nil {
			return
		}
		cleanup, cancel := context.WithTimeout(ctx, 10*time.Second)
		now := time.Now()
		err := tutorService.ExpireThreads(cleanup, now)
		if err == nil {
			err = aiService.ExpireImports(cleanup, now)
		}
		cancel()
		if err != nil && ctx.Err() == nil {
			slog.WarnContext(ctx, "AI expiry cleanup failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
