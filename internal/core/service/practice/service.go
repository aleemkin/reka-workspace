// Package practice coordinates oral practice review sessions and candidate queue scheduling.
package practice

import (
	"context"
	"fmt"
	"time"

	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/store"
	"github.com/aleemkin/reka/internal/core/store/curriculum"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
	storepractice "github.com/aleemkin/reka/internal/core/store/practice"
)

// Service coordinates oral practice session start, next item delivery, and resolution.
type Service struct {
	practiceRepo *storepractice.PracticeRepo
	questionRepo *curriculum.QuestionRepo
	attemptRepo  *storepractice.AttemptRepo
	vaultRepo    *knowledge.VaultRepo
	reviewRepo   *storepractice.ReviewLogRepo
}

// NewService constructs the practice service from its repositories.
func NewService(st store.Store) *Service {
	return &Service{
		practiceRepo: st.Practice(),
		questionRepo: st.Questions(),
		attemptRepo:  st.Attempts(),
		vaultRepo:    st.Vaults(),
		reviewRepo:   st.ReviewLogs(),
	}
}

// StartSession initializes a session identifier and returns real-time queue limits.
func (s *Service) StartSession(ctx context.Context, req StartPracticeRequest) (*StartPracticeResponse, error) {
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, req.VaultID); err != nil {
		return nil, err
	}
	nowMS := time.Now().UnixMilli()

	filter := storepractice.CandidateFilter{
		VaultID:    req.VaultID,
		NoteIDs:    req.NoteIDs,
		ConceptID:  req.ConceptID,
		NowMS:      nowMS,
		CooldownMS: 30 * 60 * 1000,
	}

	candidates, err := s.practiceRepo.LoadCandidates(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("loading candidates: %w", err)
	}

	var reviewedToday int
	if s.reviewRepo != nil {
		now := time.Now()
		startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		reviewedToday, _ = s.reviewRepo.CountReviewsSince(ctx, req.VaultID, startOfDay.UnixMilli())
	}

	limits := ComputeQueueLimits(candidates, nowMS, reviewedToday)
	return &StartPracticeResponse{
		SessionID: model.NewULIDGen().NewID(),
		Limits:    limits,
	}, nil
}

// GetSummary retrieves real-time queue limits for a vault without popping a question.
func (s *Service) GetSummary(ctx context.Context, vaultID string) (*QueueLimits, error) {
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, vaultID); err != nil {
		return nil, err
	}
	nowMS := time.Now().UnixMilli()

	filter := storepractice.CandidateFilter{
		VaultID:    vaultID,
		NowMS:      nowMS,
		CooldownMS: 30 * 60 * 1000, // 30 min cooldown
	}

	candidates, err := s.practiceRepo.LoadCandidates(ctx, filter)
	if err != nil {
		return nil, fmt.Errorf("loading candidates: %w", err)
	}

	var reviewedToday int
	if s.reviewRepo != nil {
		now := time.Now()
		startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
		reviewedToday, _ = s.reviewRepo.CountReviewsSince(ctx, vaultID, startOfDay.UnixMilli())
	}

	limits := ComputeQueueLimits(candidates, nowMS, reviewedToday)
	return &limits, nil
}

// GetHistory retrieves timestamped practice review logs for client-driven session clustering.
func (s *Service) GetHistory(ctx context.Context, filter storepractice.PracticeHistoryFilter) ([]storepractice.PracticeHistoryEntry, error) {
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, filter.VaultID); err != nil {
		return nil, err
	}
	if s.reviewRepo == nil {
		return nil, nil
	}
	return s.reviewRepo.GetPracticeHistory(ctx, filter)
}

// GetAnalytics computes cognitive analytics, retention metrics, and forecasts for a vault.
func (s *Service) GetAnalytics(ctx context.Context, vaultID string) (*storepractice.VaultAnalytics, error) {
	if err := identity.AuthorizeVault(ctx, s.vaultRepo, vaultID); err != nil {
		return nil, err
	}
	if s.reviewRepo == nil {
		return &storepractice.VaultAnalytics{VaultID: vaultID}, nil
	}
	return s.reviewRepo.GetVaultAnalytics(ctx, vaultID)
}
