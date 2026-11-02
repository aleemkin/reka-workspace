// Package practice_test tests practice candidates, attempts, evaluations, and review logs.
package practice_test

import (
	"context"
	"testing"

	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/testdb"
	"github.com/aleemkin/reka-core/internal/testkit"
)

func setupTestDB(t *testing.T) db.Database {
	t.Helper()
	database := testdb.Open(t)
	return database
}

func TestAttemptTakeAndConfidencePersistence(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()

	fixture := testkit.NewLearning(t, db)
	fixture.Attempt.ID = "att1"
	fixture.BuildAttempt()
	attRepo := fixture.Store.Attempts()
	takePath := "/tmp/audio.wav"
	dur := 1500
	if err := attRepo.AddTake(ctx, &practice.AttemptTake{
		AttemptID: "att1", TakeNo: 1, AudioPath: &takePath, DurationMS: &dur, CreatedAt: 1000,
	}); err != nil {
		t.Fatalf("AddTake: %v", err)
	}

	takes, err := attRepo.GetTakesByAttemptID(ctx, "att1")
	if err != nil || len(takes) != 1 {
		t.Fatalf("expected 1 take: %v", err)
	}

	if err := attRepo.SaveConfidenceRecord(ctx, &practice.ConfidenceRecord{
		AttemptID: "att1", Value: 3, Phase: "before", RecordedAt: 1000,
	}); err != nil {
		t.Fatalf("SaveConfidenceRecord: %v", err)
	}
	cr, err := attRepo.GetConfidenceRecord(ctx, "att1")
	if err != nil || cr == nil || cr.Value != 3 {
		t.Fatalf("unexpected confidence record: %+v", cr)
	}
}

func TestReviewLogVoiding(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()

	fixture := testkit.NewLearning(t, db)
	fixture.Attempt.ID, fixture.Concept.ID = "att1", "cp1"
	fixture.BuildAttempt()
	rlRepo := fixture.Store.ReviewLogs()

	rl := &practice.ReviewLog{
		ID: "rl1", ConceptID: "cp1", AttemptID: strPtr("att1"),
		Rating: 3, Source: "attempt", ReviewedAt: 1000, ElapsedDays: 1.0,
		StateBefore: "learning", StabilityBefore: 2.0, DifficultyBefore: 5.0,
		StabilityAfter: 5.0, DifficultyAfter: 4.8, IntervalDays: 5.0,
		ParamsVersion: "fsrs6",
	}
	if err := rlRepo.InsertReviewLog(ctx, rl); err != nil {
		t.Fatalf("InsertReviewLog: %v", err)
	}

	activeRL, err := rlRepo.GetActiveReviewLogByAttemptID(ctx, "att1")
	if err != nil || activeRL == nil {
		t.Fatalf("GetActiveReviewLogByAttemptID: %v", err)
	}
	if activeRL.Rating != 3 {
		t.Fatalf("unexpected active review log: %+v", activeRL)
	}

	voided, err := rlRepo.VoidReviewLogByAttemptID(ctx, "att1", 2000)
	if err != nil || voided == nil || voided.VoidedAt == nil || *voided.VoidedAt != 2000 {
		t.Fatalf("failed to void review log: %v", err)
	}
}

func strPtr(s string) *string {
	return &s
}
