// Package practice coordinates oral practice review sessions and candidate queue scheduling.
package practice

import (
	"context"
	"fmt"
	"time"

	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/store"
	storepractice "github.com/aleemkin/reka/internal/core/store/practice"
)

// Service coordinates oral practice session start, next item delivery, and resolution.
type Service struct{ store *store.Store }

// NewService constructs practice sessions from the shared store.
func NewService(st *store.Store) *Service { return &Service{store: st} }

// GetSummary retrieves real-time queue limits for a vault without popping a question.
func (s *Service) GetSummary(ctx context.Context, vaultID string) (*QueueLimits, error) {
	if err := identity.AuthorizeVault(ctx, s.store.Vaults(), vaultID); err != nil {
		return nil, err
	}
	nowMS := time.Now().UnixMilli()

	filter := storepractice.CandidateFilter{
		VaultID:    vaultID,
		NowMS:      nowMS,
		CooldownMS: 30 * 60 * 1000, // 30 min cooldown
	}

	candidates, err := s.store.Practice().LoadCandidates(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("loading candidates: %w", err)
	}

	reviewedToday, err := s.reviewedToday(ctx, vaultID)
	if err != nil {
		return nil, err
	}

	limits := ComputeQueueLimits(candidates, nowMS, reviewedToday)
	return &limits, nil
}

// GetHistory retrieves timestamped practice review logs for client-driven session clustering.
func (s *Service) GetHistory(ctx context.Context, filter storepractice.PracticeHistoryFilter) ([]storepractice.PracticeHistoryEntry, error) {
	if err := identity.AuthorizeVault(ctx, s.store.Vaults(), filter.VaultID); err != nil {
		return nil, err
	}
	return s.store.ReviewLogs().GetPracticeHistory(ctx, filter)
}

// GetAnalytics computes cognitive analytics, retention metrics, and forecasts for a vault.
func (s *Service) GetAnalytics(ctx context.Context, vaultID string) (*storepractice.VaultAnalytics, error) {
	if err := identity.AuthorizeVault(ctx, s.store.Vaults(), vaultID); err != nil {
		return nil, err
	}
	return s.store.ReviewLogs().GetVaultAnalytics(ctx, vaultID)
}

// reviewedToday uses the vault's configured local study-day boundary.
func (s *Service) reviewedToday(ctx context.Context, vault string) (int, error) {
	settings, err := s.store.Vaults().GetSettings(ctx, vault)
	if err != nil {
		return 0, err
	}
	location := time.UTC
	hour := 0
	if settings != nil {
		hour = settings.DayStartHour
		if settings.Timezone != "" {
			location, err = time.LoadLocation(settings.Timezone)
			if err != nil {
				return 0, err
			}
		}
	}
	now := time.Now().In(location)
	start := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, location)
	if now.Before(start) {
		start = start.AddDate(0, 0, -1)
	}
	return s.store.ReviewLogs().CountReviewsSince(ctx, vault, start.UnixMilli())
}
