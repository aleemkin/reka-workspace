package practice

import (
	"context"
	"database/sql"
	"time"
)

// GetVaultAnalytics aggregates review performance, retention, streaks, stability, and due forecasts.
func (r *ReviewLogRepo) GetVaultAnalytics(ctx context.Context, vaultID string) (*VaultAnalytics, error) {
	now := time.Now().UTC()
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC).UnixMilli()
	query := r.Query(ctx)
	res := &VaultAnalytics{
		VaultID: vaultID, Forecast7D: make([]DailyForecast, 0, 7),
		TopStrugglingConcepts: make([]StrugglingConcept, 0, 5),
	}
	if err := query.Raw(`SELECT COUNT(*)::bigint AS total_reviews,
       COUNT(*) FILTER (WHERE rl.rating >= 2)::bigint AS passed_reviews,
       COUNT(*) FILTER (WHERE rl.reviewed_at >= CAST(@start_of_day AS bigint))::bigint AS reviews_today
FROM review_log rl
JOIN concepts c ON c.id = rl.concept_id
JOIN notes note ON note.id = c.note_id
WHERE note.vault_id = @vault_id AND rl.voided_at IS NULL`, sql.Named("vault_id", vaultID), sql.Named("start_of_day", startOfDay)).Scan(res).Error; err != nil {
		return nil, err
	}
	if res.TotalReviews > 0 {
		res.RetentionRate = float64(res.PassedReviews) / float64(res.TotalReviews)
	}

	res.VaultID = vaultID
	res.Forecast7D = make([]DailyForecast, 0, 7)
	res.TopStrugglingConcepts = make([]StrugglingConcept, 0, 5)
	var dates []string
	if err := query.Raw(`SELECT DISTINCT to_char(to_timestamp(rl.reviewed_at / 1000.0) AT TIME ZONE 'UTC', 'YYYY-MM-DD')::text AS review_date
FROM review_log rl
JOIN concepts c ON c.id = rl.concept_id
JOIN notes note ON note.id = c.note_id
WHERE note.vault_id = @vault_id AND rl.voided_at IS NULL
ORDER BY review_date DESC LIMIT 365`, sql.Named("vault_id", vaultID)).Scan(&dates).Error; err != nil {
		return nil, err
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

	var stability struct {
		AvgStabilityDays                                                          float64
		VolatileCount, ConsolidatingCount, CrystallizedCount, MisconceptionsCount int
	}
	if err := query.Raw(`SELECT COALESCE(AVG(cs.stability), 0)::double precision AS avg_stability_days,
       COUNT(*) FILTER (WHERE cs.stability < 3.0)::bigint AS volatile_count,
       COUNT(*) FILTER (WHERE cs.stability >= 3.0 AND cs.stability <= 30.0)::bigint AS consolidating_count,
       COUNT(*) FILTER (WHERE cs.stability > 30.0)::bigint AS crystallized_count,
       COUNT(*) FILTER (WHERE cs.active_misconception = 1)::bigint AS misconceptions_count
FROM concept_schedule cs
JOIN concepts c ON c.id = cs.concept_id
JOIN notes note ON note.id = c.note_id
WHERE note.vault_id = @vault_id AND note.lifecycle = 'active' AND c.status = 'active'`, sql.Named("vault_id", vaultID)).Scan(&stability).Error; err != nil {
		return nil, err
	}
	res.AvgStabilityDays = stability.AvgStabilityDays
	res.VolatileCount, res.ConsolidatingCount = stability.VolatileCount, stability.ConsolidatingCount
	res.CrystallizedCount, res.MisconceptionsCount = stability.CrystallizedCount, stability.MisconceptionsCount
	for i := 0; i < 7; i++ {
		targetDay := now.AddDate(0, 0, i)
		start := time.Date(targetDay.Year(), targetDay.Month(), targetDay.Day(), 0, 0, 0, 0, time.UTC)
		var count int
		if err := query.Raw(`SELECT COUNT(*) FROM concept_schedule cs
JOIN concepts c ON c.id = cs.concept_id
JOIN notes note ON note.id = c.note_id
WHERE note.vault_id = @vault_id AND note.lifecycle = 'active'
  AND note.enrolled = 1 AND c.status = 'active' AND cs.reps > 0
  AND cs.due_at >= CAST(@day_start AS bigint) AND cs.due_at <= CAST(@day_end AS bigint)`, sql.Named("vault_id", vaultID), sql.Named("day_start", start.UnixMilli()), sql.Named("day_end", start.AddDate(0, 0, 1).UnixMilli()-1)).Scan(&count).Error; err != nil {
			return nil, err
		}
		res.Forecast7D = append(res.Forecast7D, DailyForecast{Date: targetDay.Format("2006-01-02"), DueCount: int(count)})
	}
	if err := query.Raw(`SELECT c.id AS concept_id, COALESCE(cv.title, '')::text AS concept_title,
       note.title AS note_title, cs.lapses, cs.stability
FROM concept_schedule cs
JOIN concepts c ON c.id = cs.concept_id
JOIN notes note ON note.id = c.note_id
LEFT JOIN concept_versions cv ON cv.id = c.current_version_id
WHERE note.vault_id = @vault_id AND note.lifecycle = 'active' AND note.enrolled = 1
  AND c.status = 'active' AND (cs.lapses > 0 OR cs.active_misconception = 1)
ORDER BY cs.lapses DESC, cs.stability ASC LIMIT 5`, sql.Named("vault_id", vaultID)).Scan(&res.TopStrugglingConcepts).Error; err != nil {
		return nil, err
	}
	return res, nil
}
