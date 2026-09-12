package fsrs

import "math"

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
