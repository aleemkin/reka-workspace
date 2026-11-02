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
//     - If similarity < 0.70: ActionUpdate ("major"), resets schedule to new.
//     - If existing concept was retired, marks it for revival (RevivedIDs).
//     - Otherwise: treats candidate as new concept (ActionCreateNew, generates unique collision-free slug key).
//  3. Identifies retired concepts:
//     - Any active existing concept that resided in a changed section but was NOT matched
//     in the new extraction is appended to RetiredIDs.
//     - Unchanged sections are never retired, protecting unaffected concepts from inadvertent deletion.
func ReconcileConcepts(
	extracted []ExtractedConceptInfo,
	existing []ExistingConceptInfo,
	changedSections []string,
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

	// Determine retired concepts:
	// Existing active concepts whose section was modified, but were not matched
	changedSet := make(map[string]bool, len(changedSections))
	for _, sec := range changedSections {
		changedSet[sec] = true
	}

	var retiredIDs []string
	for _, ex := range existing {
		if ex.Status == "active" && !matchedExistingIDs[ex.ID] {
			// If changedSections is empty, concept has no section anchor, or matches the concept's section, retire it
			if len(changedSections) == 0 || ex.Section == "" || changedSet[ex.Section] {
				retiredIDs = append(retiredIDs, ex.ID)
			}
		}
	}

	return ReconcileResult{
		Items:      items,
		RetiredIDs: retiredIDs,
		RevivedIDs: revivedIDs,
	}
}
