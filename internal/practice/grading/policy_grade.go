package grading

import "github.com/aleemkin/reka/internal/model"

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
			return model.OverallPartiallyCorrect
		} else if missedRequired {
			return model.OverallIncorrect
		}
		return model.OverallPartiallyCorrect
	default:
		return model.OverallIncorrect
	}
}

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
