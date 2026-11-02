// Package fsrs implements the Free Spaced Repetition Scheduler (FSRS-6 and FSRS-5).
//
// File scheduler_test.go tests retention decay, state transitions, and interval updates
// across varying review ratings and time deltas.
package fsrs_test

import (
	"math"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/fsrs"
)

var (
	now     = time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	params6 = fsrs.DefaultFSRS6()
)

func newSched(p fsrs.Params) *fsrs.Scheduler {
	return &fsrs.Scheduler{P: p, DesiredRetention: 0.9, MaxIntervalDays: 365, RelearnDelay: 10 * time.Minute}
}

func TestInitialStability(t *testing.T) {
	s := newSched(params6)
	w := params6.W

	cases := []struct {
		g    fsrs.Rating
		want float64
	}{
		{fsrs.Again, w[0]},
		{fsrs.Hard, w[1]},
		{fsrs.Good, w[2]},
		{fsrs.Easy, w[3]},
	}

	for _, tc := range cases {
		newCard, _ := s.Next(fsrs.Card{}, tc.g, now, 0)
		if math.Abs(newCard.Stability-tc.want) > 1e-9 {
			t.Errorf("S0(%v) = %v, want %v", tc.g, newCard.Stability, tc.want)
		}
	}
}

func TestRetrievabilityNewCard(t *testing.T) {
	s := newSched(params6)
	c := fsrs.Card{}
	R := s.Retrievability(c, now)
	if R != 0 {
		t.Errorf("Retrievability(new) = %v, want 0", R)
	}
}

func TestRetrievabilityAtDue(t *testing.T) {
	s := newSched(params6)
	c := fsrs.Card{}
	newCard, info := s.Next(c, fsrs.Good, now, 0)

	RAtDue := s.Retrievability(newCard, info.Due)
	if math.Abs(RAtDue-s.DesiredRetention) > 1e-4 {
		t.Errorf("R at due = %v, want ~%v", RAtDue, s.DesiredRetention)
	}
}

func TestRetrievabilityDecreasing(t *testing.T) {
	s := newSched(params6)
	c, _ := s.Next(fsrs.Card{}, fsrs.Good, now, 0)

	var prev = 1.0
	for _, days := range []float64{0.1, 1, 5, 10, 30, 100} {
		R := s.Retrievability(c, now.Add(time.Duration(days*24)*time.Hour))
		if R >= prev {
			t.Errorf("R not decreasing at day %v: prev=%v, cur=%v", days, prev, R)
		}
		prev = R
	}
}

func TestDifficultyBounds(t *testing.T) {
	s := newSched(params6)
	c := fsrs.Card{}
	for i := 0; i < 100; i++ {
		g := fsrs.Rating((i%4 + 1))
		newCard, _ := s.Next(c, g, now.Add(time.Duration(i*24)*time.Hour), 0)
		if newCard.Difficulty < 1.0 || newCard.Difficulty > 10.0 {
			t.Errorf("D out of bounds at step %d: %v", i, newCard.Difficulty)
		}
		c = newCard
	}
}

func TestReviewSequenceDeterminism(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		params fsrs.Params
		fuzz   bool
	}{
		{"FSRS5", fsrs.DefaultFSRS5(), false},
		{"FSRS5 with fuzz", fsrs.DefaultFSRS5(), true},
		{"FSRS6", fsrs.DefaultFSRS6(), false},
		{"FSRS6 with fuzz", fsrs.DefaultFSRS6(), true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			scheduler := newSched(scenario.params)
			scheduler.Fuzz = scenario.fuzz
			var card fsrs.Card
			reviewDate := now
			for index, rating := range []fsrs.Rating{fsrs.Good, fsrs.Good, fsrs.Hard, fsrs.Again, fsrs.Good, fsrs.Easy, fsrs.Hard, fsrs.Good, fsrs.Good, fsrs.Again} {
				seed := uint64(12345) ^ uint64(index)
				next, info := scheduler.Next(card, rating, reviewDate, seed)
				repeated, repeatedInfo := scheduler.Next(card, rating, reviewDate, seed)
				if next != repeated || info != repeatedInfo {
					t.Fatalf("review %d changed for the same state, date and seed: %+v / %+v versus %+v / %+v", index, next, info, repeated, repeatedInfo)
				}
				card, reviewDate = next, info.Due
			}
		})
	}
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
