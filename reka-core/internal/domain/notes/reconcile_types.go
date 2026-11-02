package notes

// ExistingConceptInfo encapsulates the minimal snapshot of an existing concept
// required to evaluate identity matches during note revision reconciliation.
type ExistingConceptInfo struct {
	ID        string // Unique concept ID (ULID)
	Key       string // Stable slug key within the card
	Title     string // Current concept title
	Statement string // Current statement text from latest concept_version
	Status    string // Lifecycle status: "active" or "retired"
	Section   string // Heading path or section where the concept was anchored
}

// ExtractedConceptInfo represents an atomic concept parsed from note content by the LLM extraction task.
type ExtractedConceptInfo struct {
	MatchKey         *string // Optional key of an existing concept suggested by LLM as a match
	Key              string  // Optional slug key suggested by LLM extraction
	Title            string  // Concise descriptive title (e.g. "ATP Synthase Function")
	Statement        string  // Atomic, self-contained statement (<= 60 words)
	Kind             string  // "definition", "mechanism", "rule", or "fact"
	Importance       string  // "core", "supporting", or "detail"
	KeyTerms         string  // JSON array of key terminology strings
	Anchors          string  // JSON array of note text quotes and heading paths
	Section          string  // Nearest heading path / section containing this concept
	SourceRevisionID string  // ID of the source note revision
}

// MatchAction defines the persistence action to take for an extracted concept.
type MatchAction string

const (
	// ActionCreateNew assigns a new unique slug key, creates a new concept record, and creates an initial version.
	ActionCreateNew MatchAction = "create_new"

	// ActionUpdate creates a new concept_version and updates the schedule based on change severity.
	ActionUpdate MatchAction = "update"

	// ActionNoChange indicates the statement is identical to the current active version; no database mutation needed.
	ActionNoChange MatchAction = "no_change"
)

// ReconciledItem represents the resolved disposition of an extracted concept candidate.
type ReconciledItem struct {
	Extracted  ExtractedConceptInfo // Original extracted payload
	Action     MatchAction          // Action to perform: create_new, update, or no_change
	MatchedID  string               // ID of the matched existing concept (if Action is update or no_change)
	Key        string               // Stable slug key (either preserved or newly generated)
	ChangeKind string               // Change classification: "initial", "none", "minor", or "major"
	Similarity float64              // Token Jaccard similarity score with previous statement
}

// ReconcileResult encapsulates the full set of concept modifications to commit for a note revision.
type ReconcileResult struct {
	Items      []ReconciledItem // Items to create, update, or keep unchanged
	RetiredIDs []string         // Active concepts that were deleted/removed from changed sections
	RevivedIDs []string         // Previously retired concepts that have reappeared in the note
}
