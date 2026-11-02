package fsrs

import "fmt"

// Params holds the FSRS model weights and version configuration.
type Params struct {
	W       []float64
	Version Version
}

// DefaultFSRS6 returns the FSRS-6 default parameters (21 weights).
func DefaultFSRS6() Params {
	return Params{
		Version: FSRS6,
		W: []float64{
			0.212,  // w[0]  S0(Again)
			1.2931, // w[1]  S0(Hard)
			2.3065, // w[2]  S0(Good)
			8.2956, // w[3]  S0(Easy)
			6.4133, // w[4]  D0 base
			0.8334, // w[5]  D0 exponent
			3.0194, // w[6]  DeltaD scaling
			0.001,  // w[7]  mean-revert weight
			1.8722, // w[8]  stability increase exponent
			0.1666, // w[9]  stability increase S exponent
			0.796,  // w[10] stability increase R exponent
			1.4835, // w[11] lapse stability base
			0.0614, // w[12] lapse D exponent
			0.2629, // w[13] lapse S exponent
			1.6483, // w[14] lapse R factor
			0.6014, // w[15] hard penalty
			1.8729, // w[16] easy bonus
			0.5425, // w[17] same-day stability base
			0.0912, // w[18] same-day rating offset
			0.0658, // w[19] same-day S exponent
			0.1542, // w[20] decay (power)
		},
	}
}

// DefaultFSRS5 returns the FSRS-5 default parameters (19 weights).
func DefaultFSRS5() Params {
	return Params{
		Version: FSRS5,
		W: []float64{
			0.40255,  // w[0]
			1.18385,  // w[1]
			3.173,    // w[2]
			15.69105, // w[3]
			7.1949,   // w[4]
			0.5345,   // w[5]
			1.4604,   // w[6]
			0.0046,   // w[7]
			1.54575,  // w[8]
			0.1192,   // w[9]
			1.01925,  // w[10]
			1.9395,   // w[11]
			0.11,     // w[12]
			0.29605,  // w[13]
			2.2698,   // w[14]
			0.2315,   // w[15]
			2.9898,   // w[16]
			0.51655,  // w[17]
			0.6621,   // w[18]
		},
	}
}

// Power returns the power (decay) exponent.
func (p Params) Power() float64 {
	if p.Version == FSRS6 {
		return p.W[20]
	}
	return 0.5
}

// Factor returns the pre-computed factor = 0.9^(-1/power) - 1.
func (p Params) Factor() float64 {
	power := p.Power()
	return pow(0.9, -1.0/power) - 1.0
}

// Validate checks parameter consistency.
func (p Params) Validate() error {
	switch p.Version {
	case FSRS6:
		if len(p.W) != 21 {
			return fmt.Errorf("FSRS-6 requires 21 weights, got %d", len(p.W))
		}
		if p.W[20] < 0.1 || p.W[20] > 0.8 {
			return fmt.Errorf("w[20] decay power out of bounds: %v", p.W[20])
		}
	case FSRS5:
		if len(p.W) != 19 {
			return fmt.Errorf("FSRS-5 requires 19 weights, got %d", len(p.W))
		}
	default:
		return fmt.Errorf("unknown FSRS version: %q", p.Version)
	}
	return nil
}

// ParamsForVersion returns the default Params for a version string.
func ParamsForVersion(v string) (Params, error) {
	switch Version(v) {
	case FSRS6, "":
		return DefaultFSRS6(), nil
	case FSRS5:
		return DefaultFSRS5(), nil
	default:
		return Params{}, fmt.Errorf("unknown FSRS version: %q", v)
	}
}
