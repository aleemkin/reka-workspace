package ai

import (
	"context"
	"log/slog"
	"time"
)

func (s *Service) Maintenance(ctx context.Context) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		cleanup, cancel := context.WithTimeout(ctx, 10*time.Second)
		err := s.expire(cleanup)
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

func (s *Service) expire(ctx context.Context) error {
	now := time.Now().UnixMilli()
	if _, err := s.DB.Writer().ExecContext(ctx, `DELETE FROM chat_threads WHERE expires_at<=$1`, now); err != nil {
		return err
	}
	_, err := s.DB.Writer().ExecContext(ctx, `DELETE FROM ai_imports WHERE expires_at<=$1`, now)
	return err
}
