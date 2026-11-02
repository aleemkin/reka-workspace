package evaluation

import "github.com/aleemkin/reka-core/internal/domain/model"

// determineOverall resolves the overall grade according to rubric coverage,
// required point fulfillment, and contradiction gating.
func determineOverall(
	coverage float64,
	cfg PolicyConfig,
	missedRequired bool,
	hasContradiction bool,
	missedRequiredContradiction bool,
) model.Overall {
	switch {
	case coverage >= cfg.CorrectMinCoverage && !missedRequired && !hasContradiction:
		return model.OverallCorrect
	case hasContradiction && missedRequiredContradiction:
		return model.OverallIncorrect
	case coverage >= cfg.PartialMinCoverage && !(hasContradiction && missedRequired):
		if hasContradiction {
			// A factual contradiction caps the maximum possible grade at partially_correct
			return model.OverallPartiallyCorrect
		} else if missedRequired {
			return model.OverallIncorrect
		}
		return model.OverallPartiallyCorrect
	default:
		return model.OverallIncorrect
	}
}

// determineRating maps the overall qualitative grade to a discrete FSRS Rating (1-4).
//
// Calibration Boost:
// A learner who scores 100% coverage with "Sure" confidence and zero contradictions
// receives an Easy (4) grade rather than Good (3).
func determineRating(
	overall model.Overall,
	confidence model.Confidence,
	coverage float64,
	hasContradiction bool,
) model.Rating {
	switch overall {
	case model.OverallCorrect:
		if confidence == model.ConfidenceSure && coverage >= 0.999 && !hasContradiction {
			return model.Easy
		}
		return model.Good
	case model.OverallPartiallyCorrect:
		return model.Hard
	case model.OverallIncorrect, model.OverallNoAnswer:
		return model.Again
	default:
		return model.Again
	}
}
