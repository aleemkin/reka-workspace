package notes

import (
	"fmt"
)

// ReconcileConcepts evaluates candidate concepts produced by LLM extraction against
// the existing concepts currently stored for a note.
//
// Reconciliation Algorithm:
//  1. Builds a lookup index of existing concepts by their stable slug key.
//  2. For each extracted concept:
//     - If MatchKey is provided and matches an existing concept key:
//     - Computes token Jaccard similarity between old and new statements.
//     - If similarity >= StatementSimilarityThreshold (0.35): accepts match.
//     - If normalized statements are identical: ActionNoChange ("none").
//     - If similarity >= MinorChangeSimilarityThreshold (0.70): ActionUpdate ("minor"), preserves schedule.
//     - If similarity < 0.70: ActionUpdate ("major"), makes the concept due for review.
//     - If existing concept was retired, marks it for revival (RevivedIDs).
//     - Otherwise: treats candidate as new concept (ActionCreateNew, generates unique collision-free slug key).
//  3. Identifies retired concepts:
//     - Any unmatched active concept is appended to RetiredIDs after a complete extraction.
func ReconcileConcepts(
	extracted []ExtractedConceptInfo,
	existing []ExistingConceptInfo,
) ReconcileResult {
	existingByKey := make(map[string]ExistingConceptInfo, len(existing))
	usedKeys := make(map[string]bool, len(existing))
	matchedExistingIDs := make(map[string]bool)

	for _, ex := range existing {
		existingByKey[ex.Key] = ex
		usedKeys[ex.Key] = true
	}

	var items []ReconciledItem
	var revivedIDs []string

	for _, ext := range extracted {
		var matched *ExistingConceptInfo
		var sim float64

		if ext.MatchKey != nil && *ext.MatchKey != "" {
			if ex, ok := existingByKey[*ext.MatchKey]; ok {
				s := TokenJaccard(ex.Statement, ext.Statement)
				if s >= StatementSimilarityThreshold {
					matched = &ex
					sim = s
				}
			}
		}

		if matched != nil {
			matchedExistingIDs[matched.ID] = true
			if matched.Status == "retired" {
				revivedIDs = append(revivedIDs, matched.ID)
			}

			normOld := Normalize(matched.Statement)
			normNew := Normalize(ext.Statement)

			if normOld == normNew {
				items = append(items, ReconciledItem{
					Extracted:  ext,
					Action:     ActionNoChange,
					MatchedID:  matched.ID,
					Key:        matched.Key,
					ChangeKind: "none",
					Similarity: 1.0,
				})
			} else {
				changeKind := "minor"
				if sim < MinorChangeSimilarityThreshold {
					changeKind = "major"
				}
				items = append(items, ReconciledItem{
					Extracted:  ext,
					Action:     ActionUpdate,
					MatchedID:  matched.ID,
					Key:        matched.Key,
					ChangeKind: changeKind,
					Similarity: sim,
				})
			}
		} else {
			// Generate unique key for new concept
			baseSlug := ext.Key
			if baseSlug == "" {
				baseSlug = Slugify(ext.Title)
			}
			key := baseSlug
			counter := 2
			for usedKeys[key] {
				key = fmt.Sprintf("%s-%d", baseSlug, counter)
				counter++
			}
			usedKeys[key] = true

			items = append(items, ReconciledItem{
				Extracted:  ext,
				Action:     ActionCreateNew,
				Key:        key,
				ChangeKind: "initial",
				Similarity: 0.0,
			})
		}
	}

	// Extraction covers the entire document. Any unmatched active concept was
	// removed, regardless of where it appeared or whether it had a heading.
	var retiredIDs []string
	for _, ex := range existing {
		if ex.Status == "active" && !matchedExistingIDs[ex.ID] {
			retiredIDs = append(retiredIDs, ex.ID)
		}
	}

	return ReconcileResult{Items: items, RetiredIDs: retiredIDs, RevivedIDs: revivedIDs}
}
