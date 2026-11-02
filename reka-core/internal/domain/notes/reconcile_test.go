// Package notes implements markdown parsing, text normalization, and MinHash shingling.
//
// File reconcile_test.go tests differential reconciliation algorithms and MinHash similarity relinking.
package notes_test

import (
	"testing"

	"github.com/aleemkin/reka-core/internal/domain/notes"
)

func TestTokenJaccard(t *testing.T) {
	tests := []struct {
		name     string
		a, b     string
		expected float64
	}{
		{"identical", "Photosynthesis is the process by which green plants make food", "Photosynthesis is the process by which green plants make food", 1.0},
		{"disjoint", "Apple banana orange", "Cat dog elephant", 0.0},
		{"both empty", "", "", 1.0},
		{"one empty", "Something", "", 0.0},
		{"half overlap", "quick brown fox jumps", "quick brown wolf runs", 2.0 / 6.0}, // {quick, brown} in common; union: {quick, brown, fox, jumps, wolf, runs} (len 6)
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := notes.TokenJaccard(tc.a, tc.b)
			diff := got - tc.expected
			if diff < -1e-6 || diff > 1e-6 {
				t.Errorf("TokenJaccard(%q, %q) = %v; want %v", tc.a, tc.b, got, tc.expected)
			}
		})
	}
}

func TestSlugify(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"Photosynthesis Process", "photosynthesis-process"},
		{"  Hello, World! 123 ", "hello-world-123"},
		{"---Special@@@Characters---", "special-characters"},
		{"", "concept"},
	}

	for _, tc := range tests {
		got := notes.Slugify(tc.input)
		if got != tc.expected {
			t.Errorf("Slugify(%q) = %q; want %q", tc.input, got, tc.expected)
		}
	}
}

func TestLocateAnchor(t *testing.T) {
	content := "Line one\nLine two has some special text\nLine three\nLine four\n"
	quote := "has some special text"

	start, end, found := notes.LocateAnchor(content, quote)
	if !found {
		t.Fatalf("expected to find exact quote")
	}
	if start != 2 || end != 2 {
		t.Errorf("expected line 2..2, got %d..%d", start, end)
	}

	// Missing quote
	_, _, found = notes.LocateAnchor(content, "nonexistent text in content")
	if found {
		t.Errorf("expected not found for nonexistent text")
	}
}

func TestReconcileConcepts(t *testing.T) {
	existing := []notes.ExistingConceptInfo{
		{
			ID:        "c1",
			Key:       "mitochondria-energy",
			Title:     "Mitochondria Energy Production",
			Statement: "Mitochondria generate most of the chemical energy needed by the cell.",
			Status:    "active",
			Section:   "Cell Biology",
		},
		{
			ID:        "c2",
			Key:       "nucleus-dna",
			Title:     "Cell Nucleus",
			Statement: "The nucleus houses cell DNA and directs protein synthesis.",
			Status:    "active",
			Section:   "Cell Biology",
		},
		{
			ID:        "c3",
			Key:       "ribosome-function",
			Title:     "Ribosomes",
			Statement: "Ribosomes synthesize proteins according to mRNA instructions.",
			Status:    "retired",
			Section:   "Protein Synthesis",
		},
	}

	matchKey1 := "mitochondria-energy"
	matchKey2 := "nucleus-dna"
	matchKey3 := "ribosome-function"
	badKey := "non-existent"

	extracted := []notes.ExtractedConceptInfo{
		// 1. Minor change (high similarity >= 0.70)
		{
			MatchKey:  &matchKey1,
			Title:     "Mitochondria Energy Production",
			Statement: "Mitochondria generate most of the chemical energy needed by eukaryotic cells.",
			Kind:      "mechanism",
			Section:   "Cell Biology",
		},
		// 2. Low similarity (< 0.35 threshold) -> treated as new
		{
			MatchKey:  &matchKey2,
			Title:     "Cell Membrane",
			Statement: "The lipid bilayer separates interior from exterior environment.",
			Kind:      "definition",
			Section:   "Cell Biology",
		},
		// 3. Revive previously retired concept
		{
			MatchKey:  &matchKey3,
			Title:     "Ribosomes",
			Statement: "Ribosomes synthesize proteins according to mRNA instructions.",
			Kind:      "definition",
			Section:   "Protein Synthesis",
		},
		// 4. Bad match_key -> treated as new
		{
			MatchKey:  &badKey,
			Title:     "Golgi Apparatus",
			Statement: "The Golgi apparatus packages proteins into membrane-bound vesicles.",
			Kind:      "mechanism",
			Section:   "Cell Biology",
		},
	}

	res := notes.ReconcileConcepts(extracted, existing, []string{"Cell Biology"})

	if len(res.Items) != 4 {
		t.Fatalf("expected 4 reconciled items, got %d", len(res.Items))
	}

	// Item 1: minor update
	if res.Items[0].Action != notes.ActionUpdate || res.Items[0].ChangeKind != "minor" {
		t.Errorf("item 0: expected ActionUpdate / minor, got %v / %v", res.Items[0].Action, res.Items[0].ChangeKind)
	}

	// Item 2: rejected match_key -> new
	if res.Items[1].Action != notes.ActionCreateNew || res.Items[1].Key != "cell-membrane" {
		t.Errorf("item 1: expected ActionCreateNew / cell-membrane, got %v / %v", res.Items[1].Action, res.Items[1].Key)
	}

	// Item 3: revived concept, identical statement -> ActionNoChange
	if res.Items[2].Action != notes.ActionNoChange {
		t.Errorf("item 2: expected ActionNoChange, got %v", res.Items[2].Action)
	}
	if len(res.RevivedIDs) != 1 || res.RevivedIDs[0] != "c3" {
		t.Errorf("expected c3 revived, got %v", res.RevivedIDs)
	}

	// Item 4: new
	if res.Items[3].Action != notes.ActionCreateNew || res.Items[3].Key != "golgi-apparatus" {
		t.Errorf("item 3: expected ActionCreateNew / golgi-apparatus, got %v / %v", res.Items[3].Action, res.Items[3].Key)
	}

	// Retired concepts: c2 was active in "Cell Biology", but was not matched by any item
	if len(res.RetiredIDs) != 1 || res.RetiredIDs[0] != "c2" {
		t.Errorf("expected c2 retired, got %v", res.RetiredIDs)
	}
}
