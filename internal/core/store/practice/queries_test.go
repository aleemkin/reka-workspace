package practice_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/store/practice"
	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/core/testkit"
)

func TestCandidatesFilterAndTransactionBinding(t *testing.T) {
	database := testdb.Open(t)
	first := testkit.NewLearning(t, database).BuildQuestion()
	second := testkit.NewLearning(t, database).InVault(first.Vault.ID).BuildQuestion()
	testkit.NewLearning(t, database).BuildQuestion() // Another tenant must stay outside the result.
	ctx := first.Context
	filter := practice.CandidateFilter{VaultID: first.Vault.ID, NowMS: time.Now().UnixMilli()}
	repo := first.Store.Practice()
	rows, err := repo.LoadCandidates(ctx, filter)
	if err != nil || len(rows) != 2 {
		t.Fatalf("unfiltered candidates=%+v err=%v", rows, err)
	}
	filter.NoteIDs = []string{second.Note.ID, "missing' OR true--"}
	rows, err = repo.LoadCandidates(ctx, filter)
	if err != nil || len(rows) != 1 || rows[0].NoteID != second.Note.ID {
		t.Fatalf("filtered candidates=%+v err=%v", rows, err)
	}
	rollback := errors.New("rollback fixture mutation")
	err = database.WriteTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, "UPDATE concepts SET status='retired' WHERE id=$1", second.Concept.ID); err != nil {
			return err
		}
		rows, err := repo.WithTx(tx).LoadCandidates(ctx, filter)
		if err != nil {
			return err
		}
		if len(rows) != 0 {
			t.Errorf("transaction read escaped to pool: %+v", rows)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	rows, err = repo.LoadCandidates(ctx, filter)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rollback candidates=%+v err=%v", rows, err)
	}
}

func TestPracticeHistoryAndAnalytics(t *testing.T) {
	database := testdb.Open(t)
	f := testkit.NewLearning(t, database).BuildAttempt()
	ctx, repo := f.Context, f.Store.ReviewLogs()
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	for i, reviewed := range []int64{today.AddDate(0, 0, -1).UnixMilli(), now.UnixMilli()} {
		entry := &practice.ReviewLog{
			ID: []string{"yesterday", "today"}[i], ConceptID: f.Concept.ID,
			Rating: 3, Source: "import", ReviewedAt: reviewed, StateBefore: "new", ParamsVersion: "fsrs6",
		}
		if i == 1 {
			entry.AttemptID = &f.Attempt.ID
		}
		if err := repo.InsertReviewLog(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}
	history, err := repo.GetPracticeHistory(ctx, practice.PracticeHistoryFilter{VaultID: f.Vault.ID})
	if err != nil || len(history) != 2 || history[0].AttemptID == nil || history[1].AttemptID != nil {
		t.Fatalf("history=%+v err=%v", history, err)
	}
	history, err = repo.GetPracticeHistory(ctx, practice.PracticeHistoryFilter{VaultID: f.Vault.ID, Since: today.UnixMilli(), Until: now.UnixMilli(), Limit: 1})
	if err != nil || len(history) != 1 || history[0].ReviewLogID != "today" {
		t.Fatalf("filtered history=%+v err=%v", history, err)
	}
	analytics, err := repo.GetVaultAnalytics(ctx, f.Vault.ID)
	if err != nil || analytics.TotalReviews != 2 || analytics.ReviewsToday != 1 || analytics.StreakDays != 2 || analytics.RetentionRate != 1 || len(analytics.Forecast7D) != 7 || analytics.VolatileCount != 1 {
		t.Fatalf("analytics=%+v err=%v", analytics, err)
	}
	empty := testkit.NewLearning(t, database).BuildVault()
	analytics, err = repo.GetVaultAnalytics(ctx, empty.Vault.ID)
	if err != nil || analytics.TotalReviews != 0 || analytics.StreakDays != 0 || len(analytics.Forecast7D) != 7 || analytics.TopStrugglingConcepts == nil {
		t.Fatalf("empty analytics=%+v err=%v", analytics, err)
	}
}
