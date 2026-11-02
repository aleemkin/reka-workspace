// Package fsrs implements the Free Spaced Repetition Scheduler (FSRS-6 and FSRS-5).
//
// File vectors_test.go verifies the Go FSRS implementation against standardized golden test
// vectors from the official py-fsrs reference library.
package fsrs_test

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/fsrs"
)

type VectorFile struct {
	Version string       `json:"version"`
	Weights []float64    `json:"weights"`
	Vectors []TestVector `json:"vectors"`
}

type TestVector struct {
	Step         int     `json:"step"`
	Rating       int     `json:"rating"`
	ElapsedDays  float64 `json:"elapsed_days"`
	RBefore      float64 `json:"r_before"`
	SBefore      float64 `json:"s_before"`
	DBefore      float64 `json:"d_before"`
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

	path := filepath.Join("..", "..", "..", "testdata", "fsrs", filename)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("reading %s: %v", path, err)
	}

	var vf VectorFile
	if err := json.Unmarshal(data, &vf); err != nil {
		t.Fatalf("parsing %s: %v", path, err)
	}

	sched := fsrs.NewScheduler(params, 0.9, 365, false, 10*time.Minute)
	var card fsrs.Card
	currentTime := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)

	const relTolerance = 1e-6

	for _, v := range vf.Vectors {
		currentTime = currentTime.Add(time.Duration(v.ElapsedDays * 24 * float64(time.Hour)))
		rating := fsrs.Rating(v.Rating)

		nextCard, info := sched.Next(card, rating, currentTime, 0)

		// Assert stability agreement to 1e-6 relative
		assertRelDiff(t, filename, v.Step, "s_after", nextCard.Stability, v.SAfter, relTolerance)
		// Assert difficulty agreement to 1e-6 relative
		assertRelDiff(t, filename, v.Step, "d_after", nextCard.Difficulty, v.DAfter, relTolerance)
		// Assert interval agreement to 1e-6 relative
		assertRelDiff(t, filename, v.Step, "interval_days", info.Interval, v.IntervalDays, relTolerance)

		card = nextCard
	}
}

func assertRelDiff(t *testing.T, file string, step int, name string, got, want, tol float64) {
	t.Helper()
	diff := math.Abs(got - want)
	denom := math.Max(math.Abs(got), math.Abs(want))
	if denom == 0 {
		return
	}
	rel := diff / denom
	if rel > tol {
		t.Errorf("[%s step %d] %s mismatch: got %.8f, want %.8f (rel diff: %.2e > tol: %.2e)",
			file, step, name, got, want, rel, tol)
	}
}
