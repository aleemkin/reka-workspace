// Package fsrs defines the default parameter sets and decay properties for FSRS models.
package fsrs

// Params holds the configuration weights vector and version specifier for FSRS.
type Params struct {
	// W is the vector of trained weights (21 floats for FSRS-6, 19 floats for FSRS-5).
	W []float64
	// Version identifies the model specification (FSRS5 or FSRS6).
	Version Version
}

// DefaultFSRS6 returns the standard default 21-parameter weight vector for FSRS-6.
func DefaultFSRS6() Params {
	return Params{
		Version: FSRS6,
		W: []float64{
			0.212,
			1.2931,
			2.3065,
			8.2956,
			6.4133,
			0.8334,
			3.0194,
			0.001,
			1.8722,
			0.1666,
			0.796,
			1.4835,
			0.0614,
			0.2629,
			1.6483,
			0.6014,
			1.8729,
			0.5425,
			0.0912,
			0.0658,
			0.1542,
		},
	}
}

// DefaultFSRS5 returns the standard default 19-parameter weight vector for FSRS-5.
func DefaultFSRS5() Params {
	return Params{
		Version: FSRS5,
		W: []float64{
			0.40255,
			1.18385,
			3.173,
			15.69105,
			7.1949,
			0.5345,
			1.4604,
			0.0046,
			1.54575,
			0.1192,
			1.01925,
			1.9395,
			0.11,
			0.29605,
			2.2698,
			0.2315,
			2.9898,
			0.51655,
			0.6621,
		},
	}
}

// Power returns the retention decay power exponent for the active version.
func (p Params) Power() float64 {
	if p.Version == FSRS6 {
		return p.W[20]
	}
	return 0.5
}

// Factor calculates the scaling factor used in the retention decay power-law formula.
func (p Params) Factor() float64 {
	power := p.Power()
	return pow(0.9, -1.0/power) - 1.0
}
