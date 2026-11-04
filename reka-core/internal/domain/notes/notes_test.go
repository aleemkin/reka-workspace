package notes_test

import (
	"strings"
	"testing"

	"github.com/aleemkin/reka-core/internal/domain/notes"
)

func TestNormalizePreservesSourceCharacters(t *testing.T) {
	for _, text := range []string{"**bold**", "# Title", "[[target|alias]]", "x_y", "```x := 2```", "<!-- comment -->", "---\ntitle: Test\n---"} {
		want := strings.Join(strings.Fields(text), " ")
		if got := notes.Normalize(text); got != want {
			t.Errorf("Normalize(%q) = %q; want %q", text, got, want)
		}
	}
}

func TestSemanticHashWhitespaceOnly(t *testing.T) {
	plain := "ATP stores energy"
	spaced := " \tATP\u00a0stores\r\n\nenergy\u2003"
	if notes.SemanticHash(plain) != notes.SemanticHash(spaced) {
		t.Fatal("Unicode whitespace should collapse")
	}
	if notes.RawHash(plain) == notes.RawHash(spaced) {
		t.Fatal("raw hash must preserve whitespace")
	}
	for _, pair := range [][2]string{{"**bold**", "bold"}, {"a b", "ab"}, {"ATP", "atp"}, {"x := 1", "x := 2"}, {"[[a|b]]", "b"}} {
		if notes.SemanticHash(pair[0]) == notes.SemanticHash(pair[1]) {
			t.Errorf("distinct content hashed equally: %q and %q", pair[0], pair[1])
		}
	}
}

func TestSemanticHashDeterministic(t *testing.T) {
	content := "# Hello\n\nSome content."
	h1 := notes.SemanticHash(content)
	h2 := notes.SemanticHash(content)
	if h1 != h2 {
		t.Error("SemanticHash should be deterministic")
	}
	if len(h1) != 64 {
		t.Errorf("SemanticHash should be 64 hex chars, got %d", len(h1))
	}
}

func TestSemanticHashChangesOnContent(t *testing.T) {
	h1 := notes.SemanticHash("Hello world")
	h2 := notes.SemanticHash("Hello world!")
	if h1 == h2 {
		t.Error("different content should produce different hashes")
	}
}

func TestMinHashSimilar(t *testing.T) {
	a := "The quick brown fox jumps over the lazy dog and then runs away"
	b := "The quick brown fox jumps over the lazy dog and then runs fast"

	mhA := notes.MinHash(a)
	mhB := notes.MinHash(b)

	sim := notes.JaccardSimilarity(mhA, mhB)
	if sim < 0.5 {
		t.Errorf("similar texts should have high Jaccard similarity, got %v", sim)
	}
}

func TestMinHashDifferent(t *testing.T) {
	a := "The quick brown fox jumps over the lazy dog"
	b := "Python is a programming language with simple syntax"

	mhA := notes.MinHash(a)
	mhB := notes.MinHash(b)

	sim := notes.JaccardSimilarity(mhA, mhB)
	if sim > 0.3 {
		t.Errorf("different texts should have low Jaccard similarity, got %v", sim)
	}
}

func TestMinHashSize(t *testing.T) {
	mh := notes.MinHash("some content")
	if len(mh) != notes.MinHashSize*4 {
		t.Errorf("MinHash size = %d, want %d", len(mh), notes.MinHashSize*4)
	}
}

func TestMinHashRenameDetection(t *testing.T) {
	content := `# FSRS Algorithm\n\nThe Free Spaced Repetition Scheduler uses a power function ` +
		`to model memory retention over time. It calculates stability, difficulty, ` +
		`and retrievability for each concept. The algorithm is designed to minimize ` +
		`the total number of reviews needed to maintain a desired retention rate.`

	contentEdited := strings.Replace(content, "minimize", "minimise", 1)

	mhOrig := notes.MinHash(content)
	mhEdit := notes.MinHash(contentEdited)

	sim := notes.JaccardSimilarity(mhOrig, mhEdit)
	if sim < 0.8 {
		t.Errorf("near-identical content should have Jaccard >= 0.8, got %v", sim)
	}
}

func TestWordCount(t *testing.T) {
	tests := []struct {
		input string
		want  int
	}{
		{"", 0},
		{"one two three", 3},
		{"# Heading\n\nSome words here.", 5},
		{"**bold** and *italic*", 3},
	}
	for _, tc := range tests {
		got := notes.WordCount(tc.input)
		if got != tc.want {
			t.Errorf("WordCount(%q) = %d, want %d (normalized: %q)",
				tc.input, got, tc.want, notes.Normalize(tc.input))
		}
	}
}

func TestShouldIgnore(t *testing.T) {
	tests := []struct {
		content string
		ignore  bool
	}{
		{"# Normal Note\nSome content.", false},
		{"---\ntags: [review]\n---\nNote content", false},
		{"---\nreka: false\n---\nIgnored content via reka: false", true},
		{"---\nvoice-recall: false\n---\nIgnored content via legacy", true},
		{"# Note with modern tag\nThis has #reka/ignore in the body", true},
		{"# Note with legacy tag\nThis has #vr/ignore in the body", true},
		{"Normal text with #reka/ignored tag but not exact", false},
	}

	for _, tc := range tests {
		got := notes.ShouldIgnore(tc.content)
		if got != tc.ignore {
			t.Errorf("ShouldIgnore(%q) = %v, want %v", tc.content, got, tc.ignore)
		}
	}
}

func TestExtractTitle(t *testing.T) {
	for _, test := range []struct{ path, want string }{
		{"notes/doc.md", "doc"}, {"Biology/Cell Structure.txt", "Cell Structure"}, {"history.TXT", "history"}, {"notes/no extension", "no extension"},
	} {
		if got := notes.ExtractTitle(test.path); got != test.want {
			t.Errorf("ExtractTitle(%q) = %q; want %q", test.path, got, test.want)
		}
	}
}
