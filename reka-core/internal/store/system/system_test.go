// Package system_test tests jobs and flags repositories.
package system_test

import (
	"context"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func setupTestDB(t *testing.T) db.Database {
	t.Helper()
	database := testdb.Open(t)
	return database
}

func TestJobRepo(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()
	jobRepo := system.NewJobRepo(db)

	job := &system.Job{
		ID:          "job1",
		Kind:        "extract_card",
		Priority:    1,
		Payload:     []byte(`{"card_id":"c1"}`),
		Status:      "queued",
		Attempts:    0,
		MaxAttempts: 3,
		RunAfter:    1000,
		CreatedAt:   1000,
		UpdatedAt:   1000,
	}
	if err := jobRepo.Enqueue(ctx, job); err != nil {
		t.Fatalf("Enqueue: %v", err)
	}

	claimed, err := jobRepo.Claim(ctx, system.ClaimOptions{WorkerID: "w1", Now: time.UnixMilli(2000), Lease: 30 * time.Second, Priority: 1})
	if err != nil {
		t.Fatalf("Claim: %v", err)
	}
	if claimed == nil || claimed.ID != "job1" || claimed.Status != "running" {
		t.Fatalf("unexpected claimed job: %+v", claimed)
	}

	if err := jobRepo.Complete(ctx, "job1", claimed.ClaimToken, 3000); err != nil {
		t.Fatalf("Complete: %v", err)
	}
}

func TestFlagRepo(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()
	flagRepo := system.NewFlagRepo(db)

	flag := &system.FlaggedItem{
		ID:        "fl1",
		Reason:    "wrong_evaluation",
		Status:    "open",
		CreatedAt: 1000,
	}
	if err := flagRepo.InsertFlag(ctx, flag); err != nil {
		t.Fatalf("InsertFlag: %v", err)
	}

	gotFlag, err := flagRepo.GetFlagByID(ctx, "fl1")
	if err != nil || gotFlag == nil {
		t.Fatalf("GetFlagByID: %v", err)
	}
	if gotFlag.Reason != "wrong_evaluation" {
		t.Fatalf("unexpected flag: %+v", gotFlag)
	}

	resAt := int64(2000)
	if err := flagRepo.UpdateFlagStatus(ctx, "fl1", "resolved", &resAt); err != nil {
		t.Fatalf("UpdateFlagStatus: %v", err)
	}

	gotFlag, _ = flagRepo.GetFlagByID(ctx, "fl1")
	if gotFlag.Status != "resolved" || gotFlag.ResolvedAt == nil || *gotFlag.ResolvedAt != 2000 {
		t.Fatalf("unexpected updated flag: %+v", gotFlag)
	}
}
