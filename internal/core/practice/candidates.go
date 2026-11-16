package practice

import (
	"sort"

	storepractice "github.com/aleemkin/reka/internal/core/store/practice"
)

// ComputeQueueLimits calculates real-time inventory bounds and scheduling horizons across all candidates.
func ComputeQueueLimits(candidates []storepractice.CandidateRow, nowMS int64, reviewedToday int) QueueLimits {
	var limits QueueLimits
	limits.ReviewedToday = reviewedToday

	for _, c := range candidates {
		if c.InCooldown {
			limits.CooldownCount++
		} else {
			if c.ActiveMisconception {
				limits.MisconceptionCount++
			} else if c.Reps == 0 {
				limits.NewCount++
			} else if c.DueAtMS <= nowMS {
				limits.DueCount++
			}
		}

		if c.DueAtMS > nowMS {
			if limits.NextDueAtMS == 0 || c.DueAtMS < limits.NextDueAtMS {
				limits.NextDueAtMS = c.DueAtMS
			}
		}
	}

	limits.TotalAvailable = limits.MisconceptionCount + limits.DueCount + limits.NewCount
	return limits
}

// SelectTopCandidate selects the single highest-priority candidate concept for on-demand review.
func SelectTopCandidate(candidates []storepractice.CandidateRow, nowMS int64) *storepractice.CandidateRow {
	var misconceptions []*storepractice.CandidateRow
	var due []*storepractice.CandidateRow
	var newNotes []*storepractice.CandidateRow

	for i := range candidates {
		c := &candidates[i]
		if c.InCooldown {
			continue
		}
		if c.ActiveMisconception {
			misconceptions = append(misconceptions, c)
		} else if c.Reps == 0 {
			newNotes = append(newNotes, c)
		} else if c.DueAtMS <= nowMS {
			due = append(due, c)
		}
	}

	if len(misconceptions) > 0 {
		return misconceptions[0]
	}

	if len(due) > 0 {
		sort.Slice(due, func(i, j int) bool {
			return due[i].DueAtMS < due[j].DueAtMS
		})
		return due[0]
	}

	if len(newNotes) > 0 {
		return newNotes[0]
	}

	return nil
}
