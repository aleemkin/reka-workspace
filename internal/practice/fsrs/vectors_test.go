package fsrs_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/practice/fsrs"
)

type TestVector struct {
	Step         int     `json:"step"`
	Rating       int     `json:"rating"`
	ElapsedDays  float64 `json:"elapsed_days"`
	SAfter       float64 `json:"s_after"`
	DAfter       float64 `json:"d_after"`
	IntervalDays float64 `json:"interval_days"`
}

func TestGoldenVectorsFSRS6(t *testing.T) {
	testVectors(t, "vectors_fsrs6.json", fsrs.DefaultFSRS6())
}

func TestGoldenVectorsFSRS5(t *testing.T) {
	testVectors(t, "vectors_fsrs5.json", fsrs.DefaultFSRS5())
}

func testVectors(t *testing.T, filename string, params fsrs.Params) {
	t.Helper()

	path := filepath.Join("testdata", filename)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}

	var vf struct {
		Vectors []TestVector `json:"vectors"`
	}
	if err := json.Unmarshal(data, &vf); err != nil {
		t.Fatalf("parsing %s: %v", path, err)
	}

	sched := newSched(params)
	var card fsrs.Card
	currentTime := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

	const relTolerance = 1e-6

	for _, v := range vf.Vectors {
		currentTime = currentTime.Add(time.Duration(v.ElapsedDays * 24 * float64(time.Hour)))
		rating := fsrs.Rating(v.Rating)

		nextCard, info := sched.Next(card, rating, currentTime, 0)

		assertRelDiff(t, filename, v.Step, "s_after", nextCard.Stability, v.SAfter, relTolerance)
		assertRelDiff(t, filename, v.Step, "d_after", nextCard.Difficulty, v.DAfter, relTolerance)
		assertRelDiff(t, filename, v.Step, "interval_days", info.Interval, v.IntervalDays, relTolerance)

		sched.Fuzz = true
		first, firstInfo := sched.Next(card, rating, currentTime, 42)
		second, secondInfo := sched.Next(card, rating, currentTime, 42)
		if first != second || firstInfo != secondInfo {
			t.Fatalf("step %d: seeded review changed", v.Step)
		}
		sched.Fuzz = false
		card = nextCard
	}
}

func assertRelDiff(t *testing.T, file string, step int, name string, got, want, tol float64) {
	t.Helper()
	diff := math.Abs(got - want)
	if diff > tol*math.Max(math.Abs(got), math.Abs(want)) {
		t.Errorf("%s step %d %s: got %.8f, want %.8f", file, step, name, got, want)
	}
}
