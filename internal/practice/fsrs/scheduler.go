// Package fsrs implements the core scheduling transition engine for FSRS.
package fsrs

import (
	"math"
	"time"
)

// minIntervalDays represents the minimum allowable scheduling interval (10 minutes in days).
const minIntervalDays = 10.0 / 1440.0

// Scheduler coordinates the calculation of memory decay, stability updates,
// and interval determinations based on configured retention targets.
type Scheduler struct {
	// P contains the model parameters and weights.
	P Params
	// DesiredRetention is the target recall probability (between 0.70 and 0.97, usually 0.90).
	DesiredRetention float64
	// MaxIntervalDays is the upper clamp on scheduled review interval (e.g. 365 days).
	MaxIntervalDays float64
	// Fuzz controls whether randomized interval jitter is applied to prevent clustering.
	Fuzz bool
	// RelearnDelay is the minimum interval penalty when an item lapses (rated Again).
	RelearnDelay time.Duration
}

// Retrievability computes the estimated probability of successful recall (0 to 1)
// at the specified evaluation timestamp given the card's current stability.
func (s *Scheduler) Retrievability(c Card, now time.Time) float64 {
	if c.State == New || c.State == "" || c.Reps == 0 || c.Stability <= 0 {
		return 0
	}
	t := now.Sub(c.LastReview).Hours() / 24.0
	if t < 0 {
		t = 0
	}
	return s.retrievability(t, c.Stability)
}

// retrievability evaluates the power-law forgetting curve R = (1 + factor * t / S)^(-power).
func (s *Scheduler) retrievability(t, stability float64) float64 {
	if stability <= 0 {
		return 0
	}
	r := pow(1.0+s.P.Factor()*t/stability, -s.P.Power())
	return clamp(r, 0, 1)
}

// Next transitions a Card to its next state based on the review Rating and timestamp.
// seed provides deterministic pseudo-random entropy for interval fuzzing.
func (s *Scheduler) Next(c Card, g Rating, now time.Time, seed uint64) (Card, Info) {
	w := s.P.W
	power := s.P.Power()
	factor := s.P.Factor()

	isInitial := c.State == New || c.State == "" || c.Reps == 0

	var elapsed float64
	if !isInitial && !c.LastReview.IsZero() {
		elapsed = now.Sub(c.LastReview).Hours() / 24.0
		if elapsed < 0 {
			elapsed = 0
		}
	}

	R := s.Retrievability(c, now)
	sBefore := c.Stability
	dBefore := c.Difficulty

	var sAfter, dAfter float64

	if isInitial {
		sAfter = s.initialStability(g, w)
		dAfter = s.initialDifficulty(g, w)
	} else if elapsed < 1.0 {
		sAfter = s.sameDayStability(c.Stability, c.Difficulty, R, g, w)
		dAfter = s.updateDifficulty(c.Difficulty, g, w)
	} else if g == Again {
		sAfter = s.lapseStability(c.Stability, c.Difficulty, R, w)
		sAfter = min2(sAfter, c.Stability)
		dAfter = s.updateDifficulty(c.Difficulty, g, w)
	} else {
		sAfter = s.recallStability(c.Stability, c.Difficulty, R, g, w)
		dAfter = s.updateDifficulty(c.Difficulty, g, w)
	}

	sAfter = math.Max(sAfter, StabilityMin)
	dAfter = clamp(dAfter, MinDifficulty, MaxDifficulty)

	var intervalDays float64
	if g == Again {
		fsrsInterval := s.interval(s.DesiredRetention, sAfter, factor, power)
		relearnDays := s.RelearnDelay.Hours() / 24.0
		intervalDays = math.Max(fsrsInterval, relearnDays)
	} else {
		intervalDays = s.interval(s.DesiredRetention, sAfter, factor, power)
	}

	intervalDays = math.Max(intervalDays, minIntervalDays)
	intervalDays = math.Min(intervalDays, math.Min(s.MaxIntervalDays, 30))

	// Fuzz intervals of 2.5 days or more to prevent review clumping
	if s.Fuzz && intervalDays >= 2.5 {
		intervalDays = applyFuzz(intervalDays, seed)
	}

	nextState := nextState(c.State, g)
	nextReps := c.Reps + 1
	nextLapses := c.Lapses
	if g == Again {
		nextLapses++
	}

	nextCard := Card{
		Stability:  sAfter,
		Difficulty: dAfter,
		State:      nextState,
		LastReview: now,
		Reps:       nextReps,
		Lapses:     nextLapses,
	}

	due := now.Add(daysToDuration(intervalDays))

	info := Info{
		Interval: intervalDays,
		Due:      due,
		R:        R,
		SBefore:  sBefore,
		SAfter:   sAfter,
		DBefore:  dBefore,
		DAfter:   dAfter,
		Elapsed:  elapsed,
	}

	return nextCard, info
}

func (s *Scheduler) initialStability(g Rating, w []float64) float64 {
	return math.Max(w[int(g)-1], StabilityMin)
}

func (s *Scheduler) initialDifficulty(g Rating, w []float64) float64 {
	d := w[4] - expf(w[5]*float64(int(g)-1)) + 1.0
	return clamp(d, MinDifficulty, MaxDifficulty)
}

func (s *Scheduler) updateDifficulty(d float64, g Rating, w []float64) float64 {
	d0_4 := w[4] - expf(w[5]*3.0) + 1.0
	delta := -w[6] * float64(int(g)-3)
	dPrime := d + delta*(10.0-d)/9.0
	dDoublePrime := w[7]*d0_4 + (1.0-w[7])*dPrime
	return clamp(dDoublePrime, MinDifficulty, MaxDifficulty)
}

func (s *Scheduler) recallStability(stability, difficulty, R float64, g Rating, w []float64) float64 {
	hard := 1.0
	if g == Hard {
		hard = w[15]
	}
	easy := 1.0
	if g == Easy {
		easy = w[16]
	}
	sNew := stability * (1.0 +
		expf(w[8])*(11.0-difficulty)*
			pow(stability, -w[9])*
			(expf(w[10]*(1.0-R))-1.0)*
			hard*easy)
	return math.Max(sNew, StabilityMin)
}

func (s *Scheduler) lapseStability(stability, difficulty, R float64, w []float64) float64 {
	sLong := w[11] *
		pow(difficulty, -w[12]) *
		(pow(stability+1.0, w[13]) - 1.0) *
		expf(w[14]*(1.0-R))
	sShort := stability / expf(w[17]*w[18])
	sNew := math.Min(sLong, sShort)
	return math.Max(sNew, StabilityMin)
}

func (s *Scheduler) sameDayStability(stability, difficulty, R float64, g Rating, w []float64) float64 {
	var sNew float64
	if s.P.Version == FSRS6 {
		sNew = stability * expf(w[17]*(float64(int(g)-3)+w[18])) * pow(stability, -w[19])
	} else {
		sNew = stability * expf(w[17]*(float64(int(g)-3)+w[18]))
	}
	if g >= Good {
		sNew = math.Max(sNew, stability)
	}
	return math.Max(sNew, StabilityMin)
}

func (s *Scheduler) interval(r, stability, factor, power float64) float64 {
	if factor <= 0 || stability <= 0 {
		return minIntervalDays
	}
	return stability / factor * (pow(r, -1.0/power) - 1.0)
}

func nextState(current State, g Rating) State {
	switch current {
	case New, "":
		if g == Again {
			return Learning
		}
		return Review
	case Learning, Relearning:
		if g == Again {
			return current
		}
		return Review
	case Review:
		if g == Again {
			return Relearning
		}
		return Review
	default:
		return Review
	}
}

func daysToDuration(days float64) time.Duration {
	return time.Duration(days * 24.0 * float64(time.Hour))
}



func pow(base, exp float64) float64 { return math.Pow(base, exp) }
func expf(x float64) float64        { return math.Exp(x) }

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func min2(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
