package keyterms_test

import (
	"testing"

	"github.com/aleemkin/reka/internal/core/speech/analysis/keyterms"
	"github.com/aleemkin/reka/internal/core/speech/asr"
)

func TestSpot_Exact(t *testing.T) {
	tx := &asr.Transcript{
		Text: "polymorphism allows multiple implementations",
	}
	terms := []keyterms.KeyTerm{
		{Term: "polymorphism"},
	}

	matches := keyterms.Spot(tx, terms)
	if len(matches) != 1 {
		t.Fatalf("expected 1 match, got %d", len(matches))
	}
	if matches[0].Kind != "exact" {
		t.Errorf("kind = %q, want exact", matches[0].Kind)
	}
	if matches[0].Score != 1.0 {
		t.Errorf("score = %f, want 1.0", matches[0].Score)
	}
}

func TestSpot_Fuzzy(t *testing.T) {
	tx := &asr.Transcript{
		Text: "polymorfism allows multiple forms", // 1 char edit distance
	}
	terms := []keyterms.KeyTerm{
		{Term: "polymorphism"},
	}

	matches := keyterms.Spot(tx, terms)
	if len(matches) != 1 {
		t.Fatalf("expected 1 match, got %d", len(matches))
	}
	if matches[0].Kind != "fuzzy" {
		t.Errorf("kind = %q, want fuzzy", matches[0].Kind)
	}
}

func TestSpot_Phonetic(t *testing.T) {
	tx := &asr.Transcript{
		Text: "Leonhard Euler developed graph theory", // "Euler" sounds like "Oiler"
	}
	terms := []keyterms.KeyTerm{
		{Term: "Oiler"},
	}

	matches := keyterms.Spot(tx, terms)
	if len(matches) != 1 {
		t.Fatalf("expected 1 match, got %d", len(matches))
	}
	if matches[0].Kind != "phonetic" {
		t.Errorf("kind = %q, want phonetic", matches[0].Kind)
	}
}
