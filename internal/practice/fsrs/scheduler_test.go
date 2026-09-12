package fsrs_test

import (
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/practice/fsrs"
)

var (
	now     = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	params6 = fsrs.DefaultFSRS6()
)

func newSched(p fsrs.Params) *fsrs.Scheduler {
	return &fsrs.Scheduler{P: p, DesiredRetention: 0.9, MaxIntervalDays: 365, RelearnDelay: 10 * time.Minute}
}

func TestStateTransitions(t *testing.T) {
	s := newSched(params6)
	tests := []struct {
		from fsrs.State
		g    fsrs.Rating
		want fsrs.State
	}{
		{fsrs.New, fsrs.Again, fsrs.Learning},
		{fsrs.New, fsrs.Good, fsrs.Review},
		{fsrs.Review, fsrs.Again, fsrs.Relearning},
		{fsrs.Review, fsrs.Good, fsrs.Review},
		{fsrs.Learning, fsrs.Again, fsrs.Learning},
		{fsrs.Learning, fsrs.Good, fsrs.Review},
	}
	for _, tc := range tests {
		c := fsrs.Card{State: tc.from, LastReview: now.Add(-24 * time.Hour)}
		if tc.from == fsrs.New {
			c.LastReview = time.Time{}
		}
		newCard, _ := s.Next(c, tc.g, now, 0)
		if newCard.State != tc.want {
			t.Errorf("(%v + %v) -> %v, want %v", tc.from, tc.g, newCard.State, tc.want)
		}
	}
}
