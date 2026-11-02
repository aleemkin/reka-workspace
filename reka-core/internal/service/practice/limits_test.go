// Package practice_test tests candidate ranking algorithms and queue inventory bounds calculation.
package practice_test

import (
	"testing"

	"github.com/aleemkin/reka-core/internal/service/practice"
	storepractice "github.com/aleemkin/reka-core/internal/store/practice"
)

func TestComputeQueueLimits(t *testing.T) {
	nowMS := int64(1000000)

	candidates := []storepractice.CandidateRow{
		// 1. Overdue card
		{
			ConceptID: "c_due", Reps: 5, DueAtMS: nowMS - 5000,
			ActiveMisconception: false, InCooldown: false,
		},
		// 2. Another overdue card
		{
			ConceptID: "c_due2", Reps: 3, DueAtMS: nowMS - 10000,
			ActiveMisconception: false, InCooldown: false,
		},
		// 3. Misconception card
		{
			ConceptID: "c_miscon", Reps: 2, DueAtMS: nowMS - 1000,
			ActiveMisconception: true, InCooldown: false,
		},
		// 4. New card
		{
			ConceptID: "c_new", Reps: 0, DueAtMS: nowMS + 9999,
			ActiveMisconception: false, InCooldown: false,
		},
		// 5. Card in cooldown
		{
			ConceptID: "c_cooldown", Reps: 1, DueAtMS: nowMS - 2000,
			ActiveMisconception: false, InCooldown: true,
		},
		// 6. Future scheduled card (not due yet)
		{
			ConceptID: "c_future", Reps: 4, DueAtMS: nowMS + 40000,
			ActiveMisconception: false, InCooldown: false,
		},
		// 7. Another future card with earlier due date
		{
			ConceptID: "c_future2", Reps: 2, DueAtMS: nowMS + 20000,
			ActiveMisconception: false, InCooldown: false,
		},
	}

	limits := practice.ComputeQueueLimits(candidates, nowMS, 8)

	if limits.DueCount != 2 {
		t.Fatalf("expected 2 due cards, got %d", limits.DueCount)
	}
	if limits.MisconceptionCount != 1 {
		t.Fatalf("expected 1 misconception, got %d", limits.MisconceptionCount)
	}
	if limits.NewCount != 1 {
		t.Fatalf("expected 1 new card, got %d", limits.NewCount)
	}
	if limits.TotalAvailable != 4 { // 2 due + 1 miscon + 1 new
		t.Fatalf("expected 4 total available, got %d", limits.TotalAvailable)
	}
	if limits.CooldownCount != 1 {
		t.Fatalf("expected 1 in cooldown, got %d", limits.CooldownCount)
	}
	if limits.ReviewedToday != 8 {
		t.Fatalf("expected 8 reviewed today, got %d", limits.ReviewedToday)
	}
	if limits.NextDueAtMS != nowMS+9999 { // min of future due dates: new card has DueAtMS = nowMS + 9999, c_future2 has nowMS + 20000
		t.Fatalf("expected next due at %d, got %d", nowMS+9999, limits.NextDueAtMS)
	}
}

func TestSelectTopCandidatePriority(t *testing.T) {
	nowMS := int64(1000000)

	// Scenario 1: Misconception beats overdue reviews
	pool1 := []storepractice.CandidateRow{
		{ConceptID: "c_due", Reps: 5, DueAtMS: nowMS - 50000},
		{ConceptID: "c_miscon", Reps: 2, DueAtMS: nowMS - 1000, ActiveMisconception: true},
		{ConceptID: "c_new", Reps: 0},
	}
	top1 := practice.SelectTopCandidate(pool1, nowMS)
	if top1 == nil || top1.ConceptID != "c_miscon" {
		t.Fatalf("expected misconception to be picked first, got %+v", top1)
	}

	// Scenario 2: Overdue sorted by urgency (most overdue first)
	pool2 := []storepractice.CandidateRow{
		{ConceptID: "c_due_recent", Reps: 5, DueAtMS: nowMS - 1000},
		{ConceptID: "c_due_urgent", Reps: 3, DueAtMS: nowMS - 50000},
		{ConceptID: "c_new", Reps: 0},
	}
	top2 := practice.SelectTopCandidate(pool2, nowMS)
	if top2 == nil || top2.ConceptID != "c_due_urgent" {
		t.Fatalf("expected most overdue card to be picked, got %+v", top2)
	}

	// Scenario 3: New card picked when no due or misconceptions
	pool3 := []storepractice.CandidateRow{
		{ConceptID: "c_cooldown", Reps: 1, DueAtMS: nowMS - 10000, InCooldown: true},
		{ConceptID: "c_new", Reps: 0},
	}
	top3 := practice.SelectTopCandidate(pool3, nowMS)
	if top3 == nil || top3.ConceptID != "c_new" {
		t.Fatalf("expected new card to be picked, got %+v", top3)
	}

	// Scenario 4: Nothing eligible (all in cooldown or future)
	pool4 := []storepractice.CandidateRow{
		{ConceptID: "c_cd", Reps: 1, DueAtMS: nowMS - 1000, InCooldown: true},
		{ConceptID: "c_future", Reps: 2, DueAtMS: nowMS + 10000},
	}
	top4 := practice.SelectTopCandidate(pool4, nowMS)
	if top4 != nil {
		t.Fatalf("expected nil when no candidates eligible, got %+v", top4)
	}
}
