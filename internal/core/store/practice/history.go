package practice

import (
	"context"
	"fmt"

	practicequeries "github.com/aleemkin/reka/internal/core/store/practice/queries"
)

// GetPracticeHistory retrieves chronological review entries for a vault with question and concept metadata.
func (r *ReviewLogRepo) GetPracticeHistory(ctx context.Context, filter PracticeHistoryFilter) ([]PracticeHistoryEntry, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := practicequeries.New(r.Reader()).ListPracticeHistory(ctx, practicequeries.ListPracticeHistoryParams{
		VaultID: filter.VaultID, Since: filter.Since, Until: filter.Until, PageLimit: int64(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("querying practice history: %w", err)
	}
	var entries []PracticeHistoryEntry
	for _, row := range rows {
		entry := PracticeHistoryEntry{
			ReviewLogID: row.ReviewLogID, ConceptID: row.ConceptID, ConceptTitle: row.ConceptTitle,
			NoteID: row.NoteID, NoteTitle: row.NoteTitle, QuestionText: row.QuestionText,
			QType: row.QType, Rating: int(row.Rating), StateBefore: row.StateBefore,
			StabilityAfter: row.StabilityAfter, IntervalDays: row.IntervalDays, ReviewedAt: row.ReviewedAt,
		}
		if row.AttemptID.Valid {
			entry.AttemptID = &row.AttemptID.String
		}
		entries = append(entries, entry)
	}
	return entries, nil
}
