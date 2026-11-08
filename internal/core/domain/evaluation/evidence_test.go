// Package evaluation implements deterministic answer grading and rubric scoring.
//
// File evidence_test.go tests transcript normalization and literal quote verification
// against varied speech transcripts and potential LLM hallucinations.
package evaluation_test

import (
	"testing"

	"github.com/aleemkin/reka/internal/core/domain/evaluation"
)

func TestNormalizeText(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"Hello, World!", "hello world"},
		{"  ATP   (chemical energy)  ", "atp chemical energy"},
		{"multi\nline\ttext with punctuation: ;?!", "multi line text with punctuation"},
		{"", ""},
	}

	for _, tt := range tests {
		got := evaluation.NormalizeText(tt.input)
		if got != tt.expected {
			t.Errorf("NormalizeText(%q) = %q, want %q", tt.input, got, tt.expected)
		}
	}
}

func TestLevenshteinDistance(t *testing.T) {
	tests := []struct {
		a, b     string
		expected int
	}{
		{"", "", 0},
		{"a", "", 1},
		{"", "abc", 3},
		{"kitten", "sitting", 3},
		{"rosettacode", "raisethysword", 8},
		{"same", "same", 0},
	}

	for _, tt := range tests {
		got := evaluation.LevenshteinDistance(tt.a, tt.b)
		if got != tt.expected {
			t.Errorf("LevenshteinDistance(%q, %q) = %d, want %d", tt.a, tt.b, got, tt.expected)
		}
	}
}

func TestStringSimilarity(t *testing.T) {
	if sim := evaluation.StringSimilarity("hello", "hello"); sim != 1.0 {
		t.Errorf("expected 1.0 for identical strings, got %f", sim)
	}
	if sim := evaluation.StringSimilarity("", "abc"); sim != 0.0 {
		t.Errorf("expected 0.0 for empty comparison, got %f", sim)
	}
	if sim := evaluation.StringSimilarity("atp", "atp energy"); sim <= 0.0 || sim >= 1.0 {
		t.Errorf("expected similarity between 0 and 1, got %f", sim)
	}
}

func TestValidateEvidence(t *testing.T) {
	transcript := "in cell biology mitochondria produce atp chemical energy through respiration"

	// 1. Exact match
	if !evaluation.ValidateEvidence("mitochondria produce atp", transcript, 0.85) {
		t.Error("expected exact substring to validate")
	}

	// 2. Minor phonetic / fuzzy match
	if !evaluation.ValidateEvidence("mitochondria produces atp", transcript, 0.85) {
		t.Error("expected minor morphological variation to validate under fuzzy check")
	}

	// 3. Fabricated quote (not in transcript)
	if evaluation.ValidateEvidence("chloroplasts capture sunlight", transcript, 0.85) {
		t.Error("expected fabricated quote to fail validation")
	}

	// 4. Empty edge cases
	if !evaluation.ValidateEvidence("", transcript, 0.85) {
		t.Error("empty evidence quote should vacuously pass")
	}
	if evaluation.ValidateEvidence("something", "", 0.85) {
		t.Error("evidence quote against empty transcript must fail")
	}
}
