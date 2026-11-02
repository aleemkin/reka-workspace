package fsrs

import (
	"math"
	"time"
)

const minIntervalDays = 10.0 / 1440.0 // 10 minutes floor in fractional days

// Scheduler calculates retention probabilities and projects future intervals using FSRS.
type Scheduler struct {
	P                Params        // Model parameter weights (e.g. DefaultFSRS6)
	DesiredRetention float64       // Target retention probability r (default 0.90)
	MaxIntervalDays  float64       // Upper ceiling for scheduled interval in days (default 365.0)
	Fuzz             bool          // When true, applies pseudo-random interval jittering to avoid review clustering
	RelearnDelay     time.Duration // Time delay before re-presenting an item that lapsed (rated Again)
}

// NewScheduler creates an FSRS Scheduler configured with model parameters and retention targets.
func NewScheduler(p Params, desiredRetention, maxIntervalDays float64, fuzz bool, relearnDelay time.Duration) *Scheduler {
	if maxIntervalDays <= 0 {
		maxIntervalDays = 365
	}
	if desiredRetention <= 0 {
		desiredRetention = 0.9
	}
	return &Scheduler{
		P:                p,
		DesiredRetention: desiredRetention,
		MaxIntervalDays:  maxIntervalDays,
		Fuzz:             fuzz,
		RelearnDelay:     relearnDelay,
	}
}

// Retrievability computes recall probability R(t, S) at time now.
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

func (s *Scheduler) retrievability(t, stability float64) float64 {
	if stability <= 0 {
		return 0
	}
	r := pow(1.0+s.P.Factor()*t/stability, -s.P.Power())
	return clamp(r, 0, 1)
}

// Next computes the updated Card state and detailed scheduling Info for a review with grade g.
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
		sAfter = min2(sAfter, c.Stability) // S' <= S on lapse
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
	intervalDays = math.Min(intervalDays, s.MaxIntervalDays)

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

// Preview computes projected Info for all four ratings without mutating card state.
func (s *Scheduler) Preview(c Card, now time.Time, seed uint64) map[Rating]Info {
	result := make(map[Rating]Info, 4)
	for _, g := range []Rating{Again, Hard, Good, Easy} {
		_, info := s.Next(c, g, now, seed)
		result[g] = info
	}
	return result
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
