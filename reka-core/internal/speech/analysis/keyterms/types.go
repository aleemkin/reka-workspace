// Package keyterms spots expected concept key terms in ASR transcripts using
// exact, fuzzy (Damerau-Levenshtein), and phonetic (Double Metaphone) matching.
package keyterms

// KeyTerm defines a search target term and its pronunciation/spelling aliases.
type KeyTerm struct {
	Term    string   `json:"term"`
	Aliases []string `json:"aliases,omitempty"`
}

// KeyTermMatch holds details about a detected key term in an ASR transcript.
type KeyTermMatch struct {
	Term    string  `json:"term"`
	Matched string  `json:"matched"`
	Kind    string  `json:"kind"` // "exact", "fuzzy", or "phonetic"
	Score   float64 `json:"score"`
	StartMS int     `json:"start_ms"`
	EndMS   int     `json:"end_ms"`
}
