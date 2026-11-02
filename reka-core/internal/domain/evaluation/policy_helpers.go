package evaluation

func countEvidence(points []PointResult) int {
	c := 0
	for _, p := range points {
		if p.Evidence != "" {
			c++
		}
	}
	return c
}

func isNearThreshold(val, target, window float64) bool {
	diff := val - target
	if diff < 0 {
		diff = -diff
	}
	return diff <= window
}

func appendIfMissing(slice []string, item string) []string {
	for _, s := range slice {
		if s == item {
			return slice
		}
	}
	return append(slice, item)
}
