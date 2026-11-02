// Package fsrs implements the Free Spaced Repetition Scheduler (FSRS-6 and FSRS-5)
// memory consolidation algorithms.
//
// FSRS is a modern power-law spaced repetition model developed to replace
// legacy exponential forgetting models (such as SM-2). It models memory retention
// along three core dimensions:
//
//   - Retrievability (R): The probability that a learner can successfully recall
//     a concept at elapsed time t after the most recent review (0 < R <= 1.0).
//   - Stability (S): The time duration (in fractional days) required for
//     retrievability to decay from 100% down to 90%. Higher stability indicates
//     a more resilient memory trace.
//   - Difficulty (D): The intrinsic cognitive complexity of the item (1.0 <= D <= 10.0).
//     Higher difficulty results in faster forgetting and diminished stability gains.
//
// # Mathematical Formulation
//
// Retrievability is modeled using a generalized power-law decay curve:
//
//	R(t, S) = (1 + FACTOR * (t / S))^(-w)
//
// where FACTOR is derived analytically such that R(S, S) = 0.90:
//
//	FACTOR = (0.9^(-1/w) - 1)
//
// In FSRS-6, decay exponent w is parameterized as weight w[20] (defaulting to 0.1542,
// yielding FACTOR ≈ 0.2345679 when normalized).
//
// The optimal review interval I(r, S) for a target retention r (typically 0.90) is:
//
//	I(r, S) = (S / FACTOR) * (r^(-1/w) - 1)
//
// When desired retention r = 0.90, the interval simplifies exactly to I = S.
//
// # State Transitions
//
// When a concept is reviewed, the learner receives an integer grade G in {1, 2, 3, 4}:
//   - 1 (Again): Memory lapse, total recall failure, or contradiction.
//   - 2 (Hard): Recalled with significant hesitation or partial rubric coverage.
//   - 3 (Good): Clean, accurate recall with solid rubric coverage.
//   - 4 (Easy): Fluent, effortless recall with complete rubric coverage and high confidence.
//
// Initial review (Reps = 0):
//
//	S_0(G) = w[G-1]
//	D_0(G) = clamp(w[4] - exp(w[5] * (G - 1)) + 1, 1.0, 10.0)
//
// Subsequent review (Reps > 0):
//
//	D'     = clamp(D - w[6] * (G - 3), 1.0, 10.0)
//	D_mean = clamp(w[7] * D_0(3) + (1 - w[7]) * D', 1.0, 10.0)
//
// On successful recall (G in {2, 3, 4}):
//
//	S' = S * (1 + exp(w[8]) * (11 - D') * S^(-w[9]) * (exp(w[10] * (1 - R)) - 1) * penalty_or_bonus)
//
// On memory lapse (G = 1):
//
//	S' = min(w[11] * (D')^(-w[12]) * ((S + 1)^w[13] - 1) * exp(w[14] * (1 - R)), S)
//
// # Design Guarantees
//
// This package is pure domain logic: zero external dependencies, zero I/O,
// and safe for concurrent use across multiple goroutines (immutable math computations).
package fsrs
