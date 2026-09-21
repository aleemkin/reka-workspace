package grading_test

import (
	"testing"

	evaluation "github.com/aleemkin/reka/internal/practice/grading"
)

func TestValidateEvidence(t *testing.T) {
	transcript := "in cell biology mitochondria produce atp chemical energy through respiration"

	if !evaluation.ValidateEvidence("mitochondria produces atp", transcript, 0.85) {
		t.Error("expected minor morphological variation to validate under fuzzy check")
	}

}
