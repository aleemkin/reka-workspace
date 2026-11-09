package practice

import (
	"sort"

	repository "github.com/aleemkin/reka/internal/practice/postgres"
)

func ComputeQueueLimits(candidates []repository.CandidateRow, nowMS int64, reviewedToday int) QueueLimits {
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

func SelectTopCandidate(candidates []repository.CandidateRow, nowMS int64) *repository.CandidateRow {
	var misconceptions []*repository.CandidateRow
	var due []*repository.CandidateRow
	var newNotes []*repository.CandidateRow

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
