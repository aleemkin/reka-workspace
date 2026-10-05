// Package reconcile defines the data structures for concept reconciliation across note revisions.
package reconcile

import learning "github.com/aleemkin/reka/internal/knowledge/learning/content"

// ExistingConceptInfo represents an already persisted concept in the database.
type ExistingConceptInfo struct {
	ID        string
	Key       string
	Title     string
	Statement string
	Status    string
}

// ExtractedConceptInfo represents a concept newly returned by the LLM extraction task.
type ExtractedConceptInfo struct {
	Generation           learning.GenerationMetadata
	InitialQuestion      *learning.QuestionResponse
	MissingPrerequisites []string
	MatchKey             *string
	Key                  string
	Title                string
	Statement            string
	Kind                 string
	Importance           string
	KeyTerms             string
	Anchors              string
	SourceRevisionID     string
}

// MatchAction defines the reconciliation action to take for an extracted concept.
type MatchAction string

const (
	// ActionCreateNew indicates the concept is newly introduced and needs a new database record.
	ActionCreateNew MatchAction = "create_new"

	// ActionUpdate indicates the concept statement has evolved and requires a new version.
	ActionUpdate MatchAction = "update"

	// ActionNoChange indicates the concept is semantically unchanged; preserves current version.
	ActionNoChange MatchAction = "no_change"
)

// ReconciledItem pairs an extracted concept with its matched existing ID and resolved action.
type ReconciledItem struct {
	Extracted  ExtractedConceptInfo
	Action     MatchAction
	MatchedID  string
	Key        string
	ChangeKind string
	Similarity float64
}

// ReconcileResult is the comprehensive output of reconciling a note's extracted concepts against existing ones.
type ReconcileResult struct {
	Items      []ReconciledItem
	RetiredIDs []string
	RevivedIDs []string
}
