package practice

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"time"

	"github.com/aleemkin/reka-core/internal/store/base"
	"github.com/aleemkin/reka-core/internal/store/db"
)

// ReviewLogRepo provides data access for the append-only review log and practice history.
type ReviewLogRepo struct {
	base.DBTXBase
}

// NewReviewLogRepo creates a new ReviewLogRepo.
func NewReviewLogRepo(db db.Database) *ReviewLogRepo {
	return &ReviewLogRepo{DBTXBase: base.NewDBTXBase(db)}
}

// WithTx returns a ReviewLogRepo operating within an active transaction.
func (r *ReviewLogRepo) WithTx(tx db.DBTX) *ReviewLogRepo {
	return &ReviewLogRepo{DBTXBase: base.NewTxDBTXBase(r.DB(), tx)}
}

// InsertReviewLog appends a new review record to the log.
func (r *ReviewLogRepo) InsertReviewLog(ctx context.Context, rl *ReviewLog) error {
	query := `
		INSERT INTO review_log (
			id, concept_id, attempt_id, rating, source,
			reviewed_at, elapsed_days, state_before, stability_before, difficulty_before,
			retrievability, stability_after, difficulty_after, interval_days,
			params_version, voided_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`
	_, err := r.Writer().ExecContext(ctx, query,
		rl.ID, rl.ConceptID, rl.AttemptID, rl.Rating, rl.Source,
		rl.ReviewedAt, rl.ElapsedDays, rl.StateBefore, rl.StabilityBefore, rl.DifficultyBefore,
		rl.Retrievability, rl.StabilityAfter, rl.DifficultyAfter, rl.IntervalDays,
		rl.ParamsVersion, rl.VoidedAt,
	)
	if err != nil {
		return fmt.Errorf("inserting review log: %w", err)
	}
	return nil
}

// VoidReviewLogByAttemptID marks the active review log for an attempt as voided.
func (r *ReviewLogRepo) VoidReviewLogByAttemptID(ctx context.Context, attemptID string, voidedAt int64) (*ReviewLog, error) {
	active, err := r.GetActiveReviewLogByAttemptID(ctx, attemptID)
	if err != nil || active == nil {
		return nil, err
	}

	query := `UPDATE review_log SET voided_at = ? WHERE id = ?`
	if _, err := r.Writer().ExecContext(ctx, query, voidedAt, active.ID); err != nil {
		return nil, fmt.Errorf("voiding review log: %w", err)
	}
	active.VoidedAt = &voidedAt
	return active, nil
}

// GetActiveReviewLogByAttemptID finds an active (non-voided) review log for an attempt.
func (r *ReviewLogRepo) GetActiveReviewLogByAttemptID(ctx context.Context, attemptID string) (*ReviewLog, error) {
	query := `
		SELECT id, concept_id, attempt_id, rating, source,
		       reviewed_at, elapsed_days, state_before, stability_before, difficulty_before,
		       retrievability, stability_after, difficulty_after, interval_days,
		       params_version, voided_at
		FROM review_log
		WHERE attempt_id = ? AND voided_at IS NULL
		LIMIT 1
	`
	row := r.Reader().QueryRowContext(ctx, query, attemptID)
	var rl ReviewLog
	var attID sql.NullString
	var retrievability sql.NullFloat64
	var vAt sql.NullInt64

	err := row.Scan(
		&rl.ID, &rl.ConceptID, &attID, &rl.Rating, &rl.Source,
		&rl.ReviewedAt, &rl.ElapsedDays, &rl.StateBefore, &rl.StabilityBefore, &rl.DifficultyBefore,
		&retrievability, &rl.StabilityAfter, &rl.DifficultyAfter, &rl.IntervalDays,
		&rl.ParamsVersion, &vAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("finding review log: %w", err)
	}
	if attID.Valid {
		rl.AttemptID = &attID.String
	}
	if retrievability.Valid {
		rl.Retrievability = &retrievability.Float64
	}
	if vAt.Valid {
		rl.VoidedAt = &vAt.Int64
	}
	return &rl, nil
}

// GetPracticeHistory retrieves chronological review entries for a vault with question and concept metadata.
func (r *ReviewLogRepo) GetPracticeHistory(ctx context.Context, filter PracticeHistoryFilter) ([]PracticeHistoryEntry, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	query := `
		SELECT 
			rl.id, rl.attempt_id, rl.concept_id, cv.title, c.card_id, card.title,
			COALESCE(qv.prompt_text, ''), COALESCE(q.qtype, ''),
			rl.rating, rl.state_before, rl.stability_after, rl.interval_days, rl.reviewed_at
		FROM review_log rl
		JOIN concepts c ON c.id = rl.concept_id
		JOIN cards card ON card.id = c.card_id
		JOIN concept_versions cv ON cv.id = c.current_version_id
		LEFT JOIN attempts a ON a.id = rl.attempt_id
		LEFT JOIN question_versions qv ON qv.id = a.question_version_id
		LEFT JOIN questions q ON q.id = qv.question_id
		WHERE card.vault_id = ?
	`
	args := []any{filter.VaultID}

	if filter.Since > 0 {
		query += " AND rl.reviewed_at >= ?"
		args = append(args, filter.Since)
	}
	if filter.Until > 0 {
		query += " AND rl.reviewed_at <= ?"
		args = append(args, filter.Until)
	}

	query += " ORDER BY rl.reviewed_at DESC LIMIT ?"
	args = append(args, limit)

	rows, err := r.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("querying practice history: %w", err)
	}
	defer rows.Close()

	var entries []PracticeHistoryEntry
	for rows.Next() {
		var entry PracticeHistoryEntry
		var attID sql.NullString
		err := rows.Scan(
			&entry.ReviewLogID, &attID, &entry.ConceptID, &entry.ConceptTitle, &entry.CardID, &entry.CardTitle,
			&entry.QuestionPrompt, &entry.QType,
			&entry.Rating, &entry.StateBefore, &entry.StabilityAfter, &entry.IntervalDays, &entry.ReviewedAt,
		)
		if err != nil {
			return nil, fmt.Errorf("scanning practice history entry: %w", err)
		}
		if attID.Valid {
			entry.AttemptID = &attID.String
		}
		entries = append(entries, entry)
	}
	return entries, rows.Err()
}

// CountReviewsSince returns the count of non-voided reviews for a vault since a given timestamp.
func (r *ReviewLogRepo) CountReviewsSince(ctx context.Context, vaultID string, sinceMS int64) (int, error) {
	query := `
		SELECT COUNT(*)
		FROM review_log rl
		JOIN concepts c ON c.id = rl.concept_id
		JOIN cards card ON card.id = c.card_id
		WHERE card.vault_id = ? AND rl.reviewed_at >= ? AND rl.voided_at IS NULL
	`
	var count int
	err := r.Reader().QueryRowContext(ctx, query, vaultID, sinceMS).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("counting reviews since: %w", err)
	}
	return count, nil
}

// GetVaultAnalytics aggregates review performance, retention rate, streaks, stability distribution,
// and 7-day due forecast for a vault.
func (r *ReviewLogRepo) GetVaultAnalytics(ctx context.Context, vaultID string) (*VaultAnalytics, error) {
	now := time.Now()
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
		JOIN cards card ON card.id = c.card_id
		WHERE card.vault_id = ? AND rl.voided_at IS NULL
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
		JOIN cards card ON card.id = c.card_id
		WHERE card.vault_id = ? AND rl.voided_at IS NULL
		ORDER BY rev_date DESC
		LIMIT 365
	`
	dateRows, err := r.Reader().QueryContext(ctx, queryDates, vaultID)
	if err == nil {
		defer dateRows.Close()
		var dates []string
		for dateRows.Next() {
			var d string
			if err := dateRows.Scan(&d); err == nil {
				dates = append(dates, d)
			}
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
		FROM concept_schedules cs
		JOIN concepts c ON c.id = cs.concept_id
		JOIN cards card ON card.id = c.card_id
		WHERE card.vault_id = ?
	`
	_ = r.Reader().QueryRowContext(ctx, queryStability, vaultID).Scan(
		&res.AvgStabilityDays,
		&res.VolatileCount,
		&res.ConsolidatingCount,
		&res.CrystallizedCount,
		&res.MisconceptionsCount,
	)

	// 4. 7-Day Due Forecast
	for i := 0; i < 7; i++ {
		targetDay := now.AddDate(0, 0, i)
		dayStart := time.Date(targetDay.Year(), targetDay.Month(), targetDay.Day(), 0, 0, 0, 0, targetDay.Location()).UnixMilli()
		dayEnd := time.Date(targetDay.Year(), targetDay.Month(), targetDay.Day(), 23, 59, 59, 999999999, targetDay.Location()).UnixMilli()

		var count int
		queryForecast := `
			SELECT COUNT(*)
			FROM concept_schedules cs
			JOIN concepts c ON c.id = cs.concept_id
			JOIN cards card ON card.id = c.card_id
			WHERE card.vault_id = ? AND cs.due_at >= ? AND cs.due_at <= ?
		`
		_ = r.Reader().QueryRowContext(ctx, queryForecast, vaultID, dayStart, dayEnd).Scan(&count)
		res.Forecast7D = append(res.Forecast7D, DailyForecast{
			Date:     targetDay.Format("2006-01-02"),
			DueCount: count,
		})
	}

	// 5. Top Struggling Concepts
	queryStruggling := `
		SELECT c.id, COALESCE(cv.title, ''), card.title, cs.lapses, cs.stability
		FROM concept_schedules cs
		JOIN concepts c ON c.id = cs.concept_id
		JOIN cards card ON card.id = c.card_id
		LEFT JOIN concept_versions cv ON cv.id = c.current_version_id
		WHERE card.vault_id = ? AND (cs.lapses > 0 OR cs.active_misconception = 1)
		ORDER BY cs.lapses DESC, cs.stability ASC
		LIMIT 5
	`
	strugRows, err := r.Reader().QueryContext(ctx, queryStruggling, vaultID)
	if err == nil {
		defer strugRows.Close()
		for strugRows.Next() {
			var sc StrugglingConcept
			if err := strugRows.Scan(&sc.ConceptID, &sc.ConceptTitle, &sc.CardTitle, &sc.Lapses, &sc.Stability); err == nil {
				res.TopStrugglingConcepts = append(res.TopStrugglingConcepts, sc)
			}
		}
	}

	return res, nil
}
