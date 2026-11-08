package practice

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

// GetVaultAnalytics aggregates review performance, retention rate, streaks, stability distribution,
// and 7-day due forecast for a vault.
func (r *ReviewLogRepo) GetVaultAnalytics(ctx context.Context, vaultID string) (*VaultAnalytics, error) {
	now := time.Now().UTC()
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).UnixMilli()

	res := &VaultAnalytics{
		VaultID:               vaultID,
		Forecast7D:            make([]DailyForecast, 0, 7),
		TopStrugglingConcepts: make([]StrugglingConcept, 0, 5),
	}

	// 1. Total Reviews, Passed Reviews, Reviews Today
	queryReviews := `
		SELECT 
			COUNT(*),
			COALESCE(SUM(CASE WHEN rl.rating >= 2 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN rl.reviewed_at >= ? THEN 1 ELSE 0 END), 0)
		FROM review_log rl
		JOIN concepts c ON c.id = rl.concept_id
		JOIN notes note ON note.id = c.note_id
		WHERE note.vault_id = ? AND rl.voided_at IS NULL
	`
	err := r.Reader().QueryRowContext(ctx, queryReviews, startOfDay, vaultID).Scan(
		&res.TotalReviews,
		&res.PassedReviews,
		&res.ReviewsToday,
	)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("aggregating reviews: %w", err)
	}

	if res.TotalReviews > 0 {
		res.RetentionRate = float64(res.PassedReviews) / float64(res.TotalReviews)
	}

	// 2. Streak calculation (consecutive calendar dates)
	queryDates := `
		SELECT DISTINCT to_char(to_timestamp(rl.reviewed_at / 1000.0) AT TIME ZONE 'UTC', 'YYYY-MM-DD') as rev_date
		FROM review_log rl
		JOIN concepts c ON c.id = rl.concept_id
		JOIN notes note ON note.id = c.note_id
		WHERE note.vault_id = ? AND rl.voided_at IS NULL
		ORDER BY rev_date DESC
		LIMIT 365
	`
	dateRows, err := r.Reader().QueryContext(ctx, queryDates, vaultID)
	if err != nil {
		return nil, fmt.Errorf("loading review dates: %w", err)
	}
	{
		var dates []string
		for dateRows.Next() {
			var d string
			if err := dateRows.Scan(&d); err != nil {
				dateRows.Close()
				return nil, fmt.Errorf("reading review date: %w", err)
			}
			dates = append(dates, d)
		}

		if err := dateRows.Err(); err != nil {
			dateRows.Close()
			return nil, err
		}
		if err := dateRows.Close(); err != nil {
			return nil, err
		}
		todayStr := now.Format("2006-01-02")
		yesterdayStr := now.AddDate(0, 0, -1).Format("2006-01-02")

		streak := 0
		if len(dates) > 0 {
			expected := now
			if dates[0] == todayStr {
				streak++
				expected = expected.AddDate(0, 0, -1)
			} else if dates[0] == yesterdayStr {
				expected = expected.AddDate(0, 0, -1)
			} else {
				expected = time.Time{}
			}

			if !expected.IsZero() {
				startIdx := 0
				if dates[0] == todayStr {
					startIdx = 1
				}
				for i := startIdx; i < len(dates); i++ {
					checkStr := expected.Format("2006-01-02")
					if dates[i] == checkStr {
						streak++
						expected = expected.AddDate(0, 0, -1)
					} else {
						break
					}
				}
			}
		}
		res.StreakDays = streak
	}

	// 3. Stability distribution & Active Misconceptions
	queryStability := `
		SELECT 
			COALESCE(AVG(cs.stability), 0),
			COALESCE(SUM(CASE WHEN cs.stability < 3.0 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN cs.stability >= 3.0 AND cs.stability <= 30.0 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN cs.stability > 30.0 THEN 1 ELSE 0 END), 0),
			COALESCE(SUM(CASE WHEN cs.active_misconception = 1 THEN 1 ELSE 0 END), 0)
		FROM concept_schedule cs
		JOIN concepts c ON c.id = cs.concept_id
		JOIN notes note ON note.id = c.note_id
		WHERE note.vault_id = ? AND note.lifecycle='active' AND c.status='active'
	`
	err = r.Reader().QueryRowContext(ctx, queryStability, vaultID).Scan(
		&res.AvgStabilityDays,
		&res.VolatileCount,
		&res.ConsolidatingCount,
		&res.CrystallizedCount,
		&res.MisconceptionsCount,
	)

	if err != nil {
		return nil, fmt.Errorf("aggregating stability: %w", err)
	}
	// 4. 7-Day Due Forecast
	for i := 0; i < 7; i++ {
		targetDay := now.AddDate(0, 0, i)
		dayStart := time.Date(targetDay.Year(), targetDay.Month(), targetDay.Day(), 0, 0, 0, 0, targetDay.Location()).UnixMilli()
		dayEnd := time.Date(targetDay.Year(), targetDay.Month(), targetDay.Day(), 23, 59, 59, 999999999, targetDay.Location()).UnixMilli()

		var count int
		queryForecast := `
			SELECT COUNT(*)
			FROM concept_schedule cs
			JOIN concepts c ON c.id = cs.concept_id
			JOIN notes note ON note.id = c.note_id
			WHERE note.vault_id = ? AND note.lifecycle='active' AND note.enrolled=1 AND c.status='active' AND cs.reps>0 AND cs.due_at >= ? AND cs.due_at <= ?
		`
		if err := r.Reader().QueryRowContext(ctx, queryForecast, vaultID, dayStart, dayEnd).Scan(&count); err != nil {
			return nil, fmt.Errorf("loading review forecast: %w", err)
		}
		res.Forecast7D = append(res.Forecast7D, DailyForecast{
			Date:     targetDay.Format("2006-01-02"),
			DueCount: count,
		})
	}

	// 5. Top Struggling Concepts
	queryStruggling := `
		SELECT c.id, COALESCE(cv.title, ''), note.title, cs.lapses, cs.stability
		FROM concept_schedule cs
		JOIN concepts c ON c.id = cs.concept_id
		JOIN notes note ON note.id = c.note_id
		LEFT JOIN concept_versions cv ON cv.id = c.current_version_id
		WHERE note.vault_id = ? AND note.lifecycle='active' AND note.enrolled=1 AND c.status='active' AND (cs.lapses > 0 OR cs.active_misconception = 1)
		ORDER BY cs.lapses DESC, cs.stability ASC
		LIMIT 5
	`
	strugRows, err := r.Reader().QueryContext(ctx, queryStruggling, vaultID)
	if err != nil {
		return nil, fmt.Errorf("loading struggling concepts: %w", err)
	}
	defer strugRows.Close()
	for strugRows.Next() {
		var sc StrugglingConcept
		if err := strugRows.Scan(&sc.ConceptID, &sc.ConceptTitle, &sc.NoteTitle, &sc.Lapses, &sc.Stability); err != nil {
			return nil, err
		}
		res.TopStrugglingConcepts = append(res.TopStrugglingConcepts, sc)
	}
	if err := strugRows.Err(); err != nil {
		return nil, err
	}
	return res, nil
}
