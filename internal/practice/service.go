// Package practice coordinates recall candidates, attempt states, and review analytics.
package practice

import (
	"context"
	"fmt"
	"time"

	"github.com/aleemkin/reka/internal/auth/identity"
	"github.com/aleemkin/reka/internal/persistence"
	repository "github.com/aleemkin/reka/internal/practice/postgres"
)

// Service provides high-level practice candidate selection, summaries, and history retrieval.
type Service struct{ store *store.Store }

// NewService constructs a practice service backed by the application store.
func NewService(st *store.Store) *Service { return &Service{store: st} }

// GetSummary returns queue limits and statistics (due counts, new cards today) for a vault.
func (s *Service) GetSummary(ctx context.Context, vaultID string) (*QueueLimits, error) {
	if err := identity.AuthorizeVault(ctx, s.store.Vaults(), vaultID); err != nil {
		return nil, err
	}
	nowMS := time.Now().UnixMilli()

	filter := repository.CandidateFilter{
		VaultID:    vaultID,
		NowMS:      nowMS,
		CooldownMS: 30 * 60 * 1000,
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

// GetHistory retrieves historical practice review log entries matching the filter.
func (s *Service) GetHistory(ctx context.Context, filter repository.PracticeHistoryFilter) ([]repository.PracticeHistoryEntry, error) {
	if err := identity.AuthorizeVault(ctx, s.store.Vaults(), filter.VaultID); err != nil {
		return nil, err
	}
	return s.store.ReviewLogs().GetPracticeHistory(ctx, filter)
}

// GetAnalytics calculates vault-wide memory stability, retrievability, and review distribution.
func (s *Service) GetAnalytics(ctx context.Context, vaultID string) (*repository.VaultAnalytics, error) {
	if err := identity.AuthorizeVault(ctx, s.store.Vaults(), vaultID); err != nil {
		return nil, err
	}
	return s.store.ReviewLogs().GetVaultAnalytics(ctx, vaultID)
}

// reviewedToday counts the number of practice reviews logged since the vault's local day-start hour.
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
