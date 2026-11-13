package practice

import (
	"context"
	"fmt"

	"github.com/aleemkin/reka/internal/core/store/base"
	"github.com/aleemkin/reka/internal/core/store/db"
	practicequeries "github.com/aleemkin/reka/internal/core/store/practice/queries"
)

// PracticeRepo provides data access for practice item ranking and candidate selection.
type PracticeRepo struct{ base.DBTXBase }

func NewPracticeRepo(database db.Database) *PracticeRepo {
	return &PracticeRepo{DBTXBase: base.NewDBTXBase(database)}
}

func (r *PracticeRepo) WithTx(tx db.DBTX) *PracticeRepo {
	return &PracticeRepo{DBTXBase: base.NewTxDBTXBase(r.DB(), tx)}
}

// LoadCandidates retrieves eligible concepts through the current transaction or reader pool.
func (r *PracticeRepo) LoadCandidates(ctx context.Context, filter CandidateFilter) ([]CandidateRow, error) {
	rows, err := practicequeries.New(r.Reader()).ListPracticeCandidates(ctx, practicequeries.ListPracticeCandidatesParams{
		VaultID: filter.VaultID, CooldownThreshold: filter.NowMS - filter.CooldownMS,
		FilterNotes: len(filter.NoteIDs) > 0, NoteIDs: filter.NoteIDs,
	})
	if err != nil {
		return nil, fmt.Errorf("querying candidates: %w", err)
	}
	var result []CandidateRow
	for _, row := range rows {
		if filter.ConceptID != "" && row.ConceptID != filter.ConceptID {
			continue
		}
		result = append(result, CandidateRow{
			ConceptID: row.ConceptID, NoteID: row.NoteID, Position: int(row.Position),
			Stability: row.Stability, Difficulty: row.Difficulty, DueAtMS: row.DueAt,
			LastReviewedAtMS: row.LastReviewedAt, Reps: int(row.Reps), State: row.State,
			ActiveMisconception: row.ActiveMisconception, Importance: row.Importance,
			MarkedForReview: row.MarkedForReview, ConceptVersionID: row.ConceptVersionID,
			Title: row.Title, Statement: row.Statement, KeyTermsJSON: row.KeyTerms,
			AnchorsJSON: row.Anchors, NoteTitle: row.NoteTitle, NotePath: row.NotePath,
			InCooldown: row.InCooldown,
		})
	}
	return result, nil
}
