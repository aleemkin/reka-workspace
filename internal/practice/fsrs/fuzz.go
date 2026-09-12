// Package fsrs provides interval fuzzing algorithms to avoid card review clustering.
package fsrs

// FuzzRange defines a scheduling interval bracket and its associated jitter factor.
type FuzzRange struct {
	Start  float64
	End    float64
	Factor float64
}

// fuzzRanges defines tiered jitter percentage based on interval length.
var fuzzRanges = []FuzzRange{
	{Start: 2.5, End: 7.0, Factor: 0.15},
	{Start: 7.0, End: 20.0, Factor: 0.10},
	{Start: 20.0, End: 1<<31 - 1, Factor: 0.05},
}

// applyFuzz adds pseudo-random deterministic jitter to intervals >= 2.5 days.
func applyFuzz(intervalDays float64, seed uint64) float64 {
	var factor float64
	for _, r := range fuzzRanges {
		if intervalDays >= r.Start && intervalDays < r.End {
			factor = r.Factor
			break
		}
	}
	if factor == 0 {
		factor = 0.05
	}

	rand := lcg(seed)
	fuzz := (rand - 0.5) * 2.0 * factor
	return intervalDays * (1.0 + fuzz)
}

// lcg implements a standard 64-bit Linear Congruential Generator returning [0, 1).
func lcg(seed uint64) float64 {
	hash := seed*6364136223846793005 + 1442695040888963407
	return float64(hash>>11) / float64(1<<53)
}
