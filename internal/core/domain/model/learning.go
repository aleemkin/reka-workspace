package model

// Rating represents the FSRS four-point grading scale.
type Rating int

const (
	// Again (1): Complete recall failure, severe hesitation, or critical factual error.
	Again Rating = 1

	// Hard (2): Recalled with notable effort, delay, or incomplete rubric coverage.
	Hard Rating = 2

	// Good (3): Successful recall with normal conversational effort and solid accuracy.
	Good Rating = 3

	// Easy (4): Instantaneous, effortless recall with complete and comprehensive accuracy.
	Easy Rating = 4
)

// State represents the four canonical FSRS memory lifecycle states for an individual concept.
type State string

const (
	// StateNew: Concept has been extracted and introduced, but never practiced yet.
	StateNew State = "new"
)

// Lifecycle represents the synchronization and practice eligibility of a parent note.
type Lifecycle string

const (
	// LifecycleActive: Note is active and eligible for concept extraction and practice.
	LifecycleActive Lifecycle = "active"

	// LifecycleArchived: Note was deleted or moved out of the vault on the client device.
	LifecycleArchived Lifecycle = "archived"

	// LifecycleExcluded: Note was explicitly opted out via the `#reka/ignore` tag or `reka: false` frontmatter.
	LifecycleExcluded Lifecycle = "excluded"
)

// KnowledgeState is a high-level roll-up metric reflecting note-wide mastery across all its child concepts.
type KnowledgeState string

const (
	// KnowledgeUnseen: None of the concepts on this note have been reviewed yet.
	KnowledgeUnseen KnowledgeState = "unseen"

	// KnowledgeLearning: Child concepts are actively in the learning or relearning phases.
	KnowledgeLearning KnowledgeState = "learning"

	// KnowledgeFamiliar: Concepts have achieved basic consolidation with moderate stability.
	KnowledgeFamiliar KnowledgeState = "familiar"

	// KnowledgeMastered: All concepts possess high stability (>30 days) and low lapse rates.
	KnowledgeMastered KnowledgeState = "mastered"
)

// Importance specifies pedagogical significance assigned during LLM extraction or user annotation.
type Importance string

const (
	// ImportanceSupporting: Supporting principles, context, and secondary proofs (weight 0.6).
	ImportanceSupporting Importance = "supporting"
)

// ConceptStatus defines the operational lifecycle status of a concept within a note.
type ConceptStatus string

const (
	// ConceptActive: Concept is actively scheduled in the practice rotation.
	ConceptActive ConceptStatus = "active"

	// ConceptRetired: Concept was removed or superseded by note reconciliation.
	ConceptRetired ConceptStatus = "retired"
)

// ChangeKind describes the magnitude of modification between two concept revisions.
type ChangeKind string

const (
	// ChangeInitial: Initial extraction of the concept from a newly synchronized note.
	ChangeInitial ChangeKind = "initial"
)
