// Package notes implements markdown parsing, text normalization, and MinHash shingling.
//
// File notes_test.go tests frontmatter removal, section partitioning, and markdown normalization.
package notes_test

import (
	"strings"
	"testing"

	"github.com/aleemkin/reka-core/internal/domain/notes"
)

func TestNormalizeStripsFrontmatter(t *testing.T) {
	content := `---
title: Test
tags: [foo]
---

# Heading

Some content here.`
	norm := notes.Normalize(content)
	if strings.Contains(norm, "title:") {
		t.Error("frontmatter should be stripped")
	}
	if !strings.Contains(strings.ToLower(norm), "some content here") {
		t.Errorf("content should remain after normalization, got: %q", norm)
	}
}

func TestNormalizeStripsWikilinks(t *testing.T) {
	content := "See [[Note Title]] and [[Other|alias here]]"
	norm := notes.Normalize(content)
	if strings.Contains(norm, "[[") {
		t.Error("wikilinks should be stripped")
	}
	if !strings.Contains(strings.ToLower(norm), "note title") {
		t.Error("wikilink target should remain")
	}
	if !strings.Contains(strings.ToLower(norm), "alias here") {
		t.Error("wikilink alias should remain")
	}
}

func TestNormalizeStripsMarkdown(t *testing.T) {
	content := `# Big Heading
## Sub Heading

**bold text** and *italic* and ` + "`code`" + ` here.

- list item one
- list item two

> blockquote line`
	norm := notes.Normalize(content)
	if strings.Contains(norm, "#") {
		t.Error("heading markers should be stripped")
	}
	if strings.Contains(norm, "**") {
		t.Error("bold markers should be stripped")
	}
	if !strings.Contains(norm, "bold text") {
		t.Error("bold text content should remain")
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

func TestSemanticHashStableOnFormatting(t *testing.T) {
	h1 := notes.SemanticHash("**bold** text")
	h2 := notes.SemanticHash("bold text")
	if h1 != h2 {
		t.Errorf("formatting differences should not change semantic hash: %q vs %q",
			notes.Normalize("**bold** text"), notes.Normalize("bold text"))
	}
}

func TestParseSectionsBasic(t *testing.T) {
	content := `# Introduction

Some intro text.

## Background

Background content here.

## Conclusion

Conclusion text.`

	sections := notes.ParseSections(content)
	if len(sections) < 2 {
		t.Errorf("expected at least 2 sections, got %d", len(sections))
	}

	for _, s := range sections {
		if len(s.HeadingPath) == 0 && s.Words > 0 {
			t.Logf("section with no heading path: %q", s.Content[:min(50, len(s.Content))])
		}
	}
}

func TestParseSectionsOrdering(t *testing.T) {
	content := `# A

Text A.

# B

Text B.

# C

Text C.`

	sections := notes.ParseSections(content)
	for i, s := range sections {
		if s.Ord != i {
			t.Errorf("section[%d].Ord = %d, want %d", i, s.Ord, i)
		}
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
		{"# Heading\n\nSome words here.", 4},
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
	tests := []struct {
		content string
		path    string
		want    string
	}{
		{"# Explicit Title\nContent", "notes/doc.md", "Explicit Title"},
		{"No heading here\nContent", "notes/doc.md", "doc"},
		{"No heading\nContent", "Biology/Cell Structure.md", "Cell Structure"},
	}

	for _, tc := range tests {
		got := notes.ExtractTitle(tc.content, tc.path)
		if got != tc.want {
			t.Errorf("ExtractTitle(%q, %q) = %q, want %q", tc.content, tc.path, got, tc.want)
		}
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
