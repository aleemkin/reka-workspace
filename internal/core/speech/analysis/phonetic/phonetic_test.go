package phonetic_test

import (
	"testing"

	"github.com/aleemkin/reka/internal/core/speech/analysis/phonetic"
)

func TestDamerauLevenshtein(t *testing.T) {
	tests := []struct {
		a, b     string
		expected int
	}{
		{"", "", 0},
		{"a", "", 1},
		{"", "b", 1},
		{"kitten", "sitting", 3},
		{"rosettacode", "raisethysword", 8},
		// Transposition of adjacent characters costs 1 in optimal string alignment
		{"ab", "ba", 1},
		{"ca", "ac", 1},
	}

	for _, tt := range tests {
		got := phonetic.DamerauLevenshtein(tt.a, tt.b)
		if got != tt.expected {
			t.Errorf("DamerauLevenshtein(%q, %q) = %d; want %d", tt.a, tt.b, got, tt.expected)
		}
	}
}

func TestDoubleMetaphone(t *testing.T) {
	tests := []struct {
		input       string
		wantPrimary string
	}{
		{"Smith", "SM0"},
		{"Schmidt", "SXMT"},
		{"Thompson", "0MPS"},
		{"Physics", "FSKS"},
		{"Euler", "ALR"},
		{"Oiler", "ALR"},
	}

	for _, tt := range tests {
		p, _ := phonetic.DoubleMetaphone(tt.input)
		if p != tt.wantPrimary {
			t.Errorf("DoubleMetaphone(%q) primary = %q; want %q", tt.input, p, tt.wantPrimary)
		}
	}
}
