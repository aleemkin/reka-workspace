// Package cognitive manages persistence for atomic concepts, versioned definitions, and FSRS spaced repetition schedules.
package cognitive

// Concept is a distinct, atomic learning element extracted from a note note.
type Concept struct {
	ID               string `json:"id"`                                                          // Unique concept ULID
	NoteID           string `json:"note_id"`                                                     // Parent note note ULID
	Key              string `json:"key"`                                                         // Human-readable slug unique within note (e.g. "calvin-cycle")
	Status           string `json:"status"`                                                      // "active", "suspended", or "retired"
	CurrentVersionID string `gorm:"default:null" json:"current_version_id"`                      // FK to active concept_version
	Position         int    `json:"position"`                                                    // Reading order index inside parent note
	CreatedAt        int64  `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"created_at"` // Creation timestamp
	UpdatedAt        int64  `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"updated_at"` // Last update timestamp
}

// ConceptVersion represents an immutable historical revision of a concept's statement and anchors.
type ConceptVersion struct {
	GenerationMetadata   string `json:"generation_metadata,omitempty"`
	MissingPrerequisites string `json:"missing_prerequisites"`
	ID                   string `json:"id"`                                                          // Unique version ULID
	ConceptID            string `json:"concept_id"`                                                  // Parent concept ULID
	Version              int    `json:"version"`                                                     // 1-based sequential version integer
	Title                string `json:"title"`                                                       // Descriptive concept title
	Statement            string `json:"statement"`                                                   // Atomic, speakable knowledge statement (<= 60 words)
	Kind                 string `json:"kind"`                                                        // "definition", "mechanism", "rule", or "fact"
	Importance           string `json:"importance"`                                                  // "core", "supporting", or "detail"
	KeyTerms             string `json:"key_terms"`                                                   // JSON array of required terminology strings
	Anchors              string `json:"anchors"`                                                     // JSON array of verbatim source quotes
	ChangeKind           string `json:"change_kind"`                                                 // "initial", "minor", or "major"
	SourceRevisionID     string `gorm:"default:null" json:"source_revision_id"`                      // Note revision ULID that introduced this change
	CreatedAt            int64  `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"created_at"` // Creation timestamp
}

// ConceptWithVersion holds a concept joined with its active version.
type ConceptWithVersion struct {
	Concept Concept         `gorm:"embedded"`
	Version *ConceptVersion `gorm:"embedded;embeddedPrefix:version_"`
}

// ConceptSchedule maintains the active FSRS spaced repetition state and retrievability for a concept.
type ConceptSchedule struct {
	ConceptID                string  `json:"concept_id"`                                                  // Target concept ULID
	Stability                float64 `json:"stability"`                                                   // Memory stability in days (interval to 90% retrievability)
	Difficulty               float64 `json:"difficulty"`                                                  // Intrinsic concept difficulty in [1.0, 10.0]
	DueAt                    int64   `json:"due_at"`                                                      // Millisecond timestamp when due for review
	LastReviewedAt           *int64  `json:"last_reviewed_at"`                                            // Timestamp of last review (nil if never)
	Reps                     int     `json:"reps"`                                                        // Total completed review repetitions
	Lapses                   int     `json:"lapses"`                                                      // Total review failures (rated Again after mastery)
	State                    string  `json:"state"`                                                       // FSRS state: "new", "learning", "review", "relearning"
	ActiveMisconception      bool    `gorm:"serializer:flag" json:"active_misconception"`                 // True if learner holds an uncorrected misconception
	MisconceptionClearStreak int     `json:"misconception_clear_streak"`                                  // Consecutive Good reviews (2 needed to clear)
	UpdatedAt                int64   `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"updated_at"` // Timestamp of last schedule update
}
