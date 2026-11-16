package jobs

import (
	"context"
	"testing"
)

func TestBlockedJobsNilDatabase(t *testing.T) {
	ctx := context.Background()
	jobs, err := BlockedJobs(ctx, nil, "user1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(jobs) != 0 {
		t.Fatalf("expected 0 jobs, got %d", len(jobs))
	}

	var q *JobQueue
	jobs, err = q.BlockedJobs(ctx, "user1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(jobs) != 0 {
		t.Fatalf("expected 0 jobs, got %d", len(jobs))
	}
}
