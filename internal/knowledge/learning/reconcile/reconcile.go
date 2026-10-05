package reconcile

import (
	"fmt"

	"github.com/aleemkin/reka/internal/knowledge/notes/document"
)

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

			normOld := document.Normalize(matched.Statement)
			normNew := document.Normalize(ext.Statement)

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

	var retiredIDs []string
	for _, ex := range existing {
		if ex.Status == "active" && !matchedExistingIDs[ex.ID] {
			retiredIDs = append(retiredIDs, ex.ID)
		}
	}

	return ReconcileResult{Items: items, RetiredIDs: retiredIDs, RevivedIDs: revivedIDs}
}
