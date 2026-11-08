package judge

import (
	"sort"
	"strings"

	taskmodels "github.com/aleemkin/reka/internal/contracts/learning"
)

// Validate checks and normalizes LLM judge responses:
//   - Ensures returned point IDs match expected rubric IDs.
//   - Maps unknown IDs to missing expected IDs or generates fallback misses.
//   - Normalizes verdicts to "hit", "partial", or "miss".
//   - Normalizes contradiction kind to "source" or "self".
//   - Truncates feedback_spoken to at most 60 words for clear text-to-speech output.
func Validate(resp *taskmodels.JudgeResponse, expectedPointIDs map[string]bool) []string {
	var errs []string
	expectedIDs := make([]string, 0, len(expectedPointIDs))
	for id := range expectedPointIDs {
		expectedIDs = append(expectedIDs, id)
	}
	sort.Strings(expectedIDs)

	// Single-point question handling (e.g. quick template)
	if len(expectedPointIDs) == 1 && len(resp.Points) >= 1 {
		for _, id := range expectedIDs {
			resp.Points[0].ID = id
		}
	}

	pointSeen := make(map[string]bool)
	for i, pv := range resp.Points {
		if !expectedPointIDs[pv.ID] {
			for _, expectedID := range expectedIDs {
				if !pointSeen[expectedID] {
					resp.Points[i].ID = expectedID
					pv.ID = expectedID
					break
				}
			}
		}
		if expectedPointIDs[pv.ID] {
			pointSeen[pv.ID] = true
		}
		pv.Verdict = strings.ToLower(pv.Verdict)
		resp.Points[i].Verdict = pv.Verdict
		switch pv.Verdict {
		case "hit", "partial", "miss":
		default:
			pv.Verdict = "miss"
			resp.Points[i].Verdict = "miss"
		}
	}

	// Backfill any expected rubric points that the model omitted
	for _, id := range expectedIDs {
		if !pointSeen[id] {
			resp.Points = append(resp.Points, taskmodels.PointVerdict{
				ID:      id,
				Verdict: "miss",
				Note:    "not evaluated",
			})
			pointSeen[id] = true
		}
	}

	for i, c := range resp.Contradictions {
		c.Kind = strings.ToLower(c.Kind)
		resp.Contradictions[i].Kind = c.Kind
		switch c.Kind {
		case "source", "self":
		default:
			resp.Contradictions[i].Kind = "source"
		}
	}

	words := strings.Fields(resp.FeedbackSpoken)
	if len(words) > 60 {
		resp.FeedbackSpoken = strings.Join(words[:60], " ")
	}

	return errs
}
