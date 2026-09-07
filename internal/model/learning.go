package model

type Rating int

const (
	Again Rating = 1

	Hard Rating = 2

	Good Rating = 3

	Easy Rating = 4
)

type State string

const (
	StateNew State = "new"
)

type Lifecycle string

const (
	LifecycleActive Lifecycle = "active"

	LifecycleArchived Lifecycle = "archived"

	LifecycleExcluded Lifecycle = "excluded"
)

type KnowledgeState string

const (
	KnowledgeUnseen KnowledgeState = "unseen"

	KnowledgeLearning KnowledgeState = "learning"

	KnowledgeFamiliar KnowledgeState = "familiar"

	KnowledgeMastered KnowledgeState = "mastered"
)

type Importance string

const (
	ImportanceSupporting Importance = "supporting"
)

type ConceptStatus string

const (
	ConceptActive ConceptStatus = "active"

	ConceptRetired ConceptStatus = "retired"
)

type ChangeKind string

const (
	ChangeInitial ChangeKind = "initial"
)
