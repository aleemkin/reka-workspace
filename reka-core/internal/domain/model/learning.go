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

	// StateLearning: Concept failed its first review and is undergoing initial acquisition.
	StateLearning State = "learning"

	// StateReview: Concept has achieved initial consolidation and is in standard spaced repetition.
	StateReview State = "review"

	// StateRelearning: Concept was previously consolidated, but user failed a review (lapse).
	StateRelearning State = "relearning"
)

// Lifecycle represents the synchronization and practice eligibility of a parent card note.
type Lifecycle string

const (
	// LifecycleActive: Note is active and eligible for concept extraction and practice.
	LifecycleActive Lifecycle = "active"

	// LifecycleArchived: Note was deleted or moved out of the vault on the client device.
	LifecycleArchived Lifecycle = "archived"

	// LifecycleExcluded: Note was explicitly opted out via `#vr/ignore` tag or frontmatter.
	LifecycleExcluded Lifecycle = "excluded"
)

// KnowledgeState is a high-level roll-up metric reflecting card-wide mastery across all its child concepts.
type KnowledgeState string

const (
	// KnowledgeUnseen: None of the concepts on this card have been reviewed yet.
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
	// ImportanceCore: Foundational core ideas and central mechanisms (weight 1.0).
	ImportanceCore Importance = "core"

	// ImportanceSupporting: Supporting principles, context, and secondary proofs (weight 0.6).
	ImportanceSupporting Importance = "supporting"

	// ImportanceDetail: Formulas, dates, edge cases, and fine minutiae (weight 0.3).
	ImportanceDetail Importance = "detail"
)

// ConceptStatus defines the operational lifecycle status of a concept within a card.
type ConceptStatus string

const (
	// ConceptActive: Concept is actively scheduled in the practice rotation.
	ConceptActive ConceptStatus = "active"

	// ConceptSuspended: Learner temporarily paused practice on this specific concept.
	ConceptRetired ConceptStatus = "retired"

	// ConceptSuspended: Learner temporarily paused practice on this specific concept.
	ConceptSuspended ConceptStatus = "suspended"
)

// ConceptKind classifies the epistemological nature of a concept for question generation.
type ConceptKind string

const (
	// KindDefinition: Nomenclature or terminology definition ("What is X?").
	KindDefinition ConceptKind = "definition"

	// KindMechanism: Causal, procedural, or physiological chain of events ("How does X cause Y?").
	KindMechanism ConceptKind = "mechanism"

	// KindRule: Governing constraint, mathematical law, or theorem.
	KindRule ConceptKind = "rule"

	// KindFact: Discrete empirical, geographical, or historical data point.
	KindFact ConceptKind = "fact"
)

// ChangeKind describes the magnitude of modification between two concept revisions.
type ChangeKind string

const (
	// ChangeInitial: Initial extraction of the concept from a newly synchronized note.
	ChangeInitial ChangeKind = "initial"

	// ChangeMinor: Minor text polish (Jaccard similarity >= 0.70); FSRS schedule is preserved.
	ChangeMinor ChangeKind = "minor"

	// ChangeMajor: Substantive semantic rewrite (Jaccard similarity < 0.70); schedule is reset to new.
	ChangeMajor ChangeKind = "major"
)
