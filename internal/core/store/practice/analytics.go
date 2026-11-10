package practice

import (
	"context"
	"fmt"
	"time"

	practicequeries "github.com/aleemkin/reka/internal/core/store/practice/queries"
)

// GetVaultAnalytics aggregates review performance, retention, streaks, stability, and due forecasts.
func (r *ReviewLogRepo) GetVaultAnalytics(ctx context.Context, vaultID string) (*VaultAnalytics, error) {
	now := time.Now().UTC()
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).UnixMilli()
	queries := practicequeries.New(r.Reader())
	res := &VaultAnalytics{
		VaultID: vaultID, Forecast7D: make([]DailyForecast, 0, 7),
		TopStrugglingConcepts: make([]StrugglingConcept, 0, 5),
	}
	totals, err := queries.GetReviewTotals(ctx, practicequeries.GetReviewTotalsParams{VaultID: vaultID, StartOfDay: startOfDay})
	if err != nil {
		return nil, fmt.Errorf("aggregating reviews: %w", err)
	}
	res.TotalReviews, res.PassedReviews, res.ReviewsToday = int(totals.TotalReviews), int(totals.PassedReviews), int(totals.ReviewsToday)
	if res.TotalReviews > 0 {
		res.RetentionRate = float64(res.PassedReviews) / float64(res.TotalReviews)
	}

	dates, err := queries.ListReviewDates(ctx, vaultID)
	if err != nil {
		return nil, fmt.Errorf("loading review dates: %w", err)
	}
	expected := now
	if len(dates) > 0 && dates[0] == now.AddDate(0, 0, -1).Format("2006-01-02") {
		expected = expected.AddDate(0, 0, -1)
	}
	for _, date := range dates {
		if date != expected.Format("2006-01-02") {
			break
		}
		res.StreakDays++
		expected = expected.AddDate(0, 0, -1)
	}

	stability, err := queries.GetStabilityTotals(ctx, vaultID)
	if err != nil {
		return nil, fmt.Errorf("aggregating stability: %w", err)
	}
	res.AvgStabilityDays = stability.AverageStability
	res.VolatileCount, res.ConsolidatingCount = int(stability.VolatileCount), int(stability.ConsolidatingCount)
	res.CrystallizedCount, res.MisconceptionsCount = int(stability.CrystallizedCount), int(stability.MisconceptionsCount)
	for i := 0; i < 7; i++ {
		targetDay := now.AddDate(0, 0, i)
		start := time.Date(targetDay.Year(), targetDay.Month(), targetDay.Day(), 0, 0, 0, 0, time.UTC)
		count, err := queries.CountForecastReviews(ctx, practicequeries.CountForecastReviewsParams{
			VaultID: vaultID, DayStart: start.UnixMilli(), DayEnd: start.AddDate(0, 0, 1).UnixMilli() - 1,
		})
		if err != nil {
			return nil, fmt.Errorf("loading review forecast: %w", err)
		}
		res.Forecast7D = append(res.Forecast7D, DailyForecast{Date: targetDay.Format("2006-01-02"), DueCount: int(count)})
	}
	struggling, err := queries.ListStrugglingConcepts(ctx, vaultID)
	if err != nil {
		return nil, fmt.Errorf("loading struggling concepts: %w", err)
	}
	for _, row := range struggling {
		res.TopStrugglingConcepts = append(res.TopStrugglingConcepts, StrugglingConcept{
			ConceptID: row.ConceptID, ConceptTitle: row.ConceptTitle, NoteTitle: row.NoteTitle,
			Lapses: int(row.Lapses), Stability: row.Stability,
		})
	}
	return res, nil
}
