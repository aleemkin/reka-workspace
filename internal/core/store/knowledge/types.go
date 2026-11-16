// Package knowledge manages persistence for vaults, notes, revisions, and lifecycle status.
package knowledge

// Vault represents a user-managed knowledge repository (such as an Obsidian vault).
type Vault struct {
	ID        string `json:"id"`                                                          // Unique vault ULID
	UserID    string `json:"user_id,omitempty"`                                           // Owning user ULID
	Name      string `json:"name"`                                                        // User-facing vault name
	CreatedAt int64  `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"created_at"` // Registration timestamp in Unix milliseconds
}

// VaultSettings encapsulates user-configurable learning parameters and algorithm options.
type VaultSettings struct {
	VaultID             string  `json:"vault_id"`                                    // Primary key, references vaults(id)
	DesiredRetention    float64 `json:"desired_retention"`                           // Target recall probability (default 0.90, range 0.70-0.97)
	NewConceptsPerDay   int     `json:"new_concepts_per_day"`                        // Cap on new concepts per day (0 for unlimited)
	NewEveryNReviews    int     `json:"new_every_n_reviews"`                         // Pacing ratio: 1 new note every N reviews (0 for unrestricted)
	ConceptCooldownMin  int     `json:"concept_cooldown_min"`                        // Minutes before a concept can be reviewed again (0 for immediate)
	RelearnDelayMin     int     `json:"relearn_delay_min"`                           // Wait time (minutes) after rating Again in same session
	MaxIntervalDays     int     `json:"max_interval_days"`                           // Ceiling on projected interval (default 365)
	AllowPracticeAhead  bool    `gorm:"serializer:flag" json:"allow_practice_ahead"` // If true, future due items can be served early
	DayStartHour        int     `json:"day_start_hour"`                              // Hour at which a new study day starts (e.g. 4 for 04:00)
	Timezone            string  `json:"timezone"`                                    // IANA timezone identifier (e.g. "UTC" or "America/New_York")
	Language            string  `json:"language"`                                    // Primary language code (e.g. "en" or "auto")
	DefaultFeedbackMode string  `json:"default_feedback_mode"`                       // "deferred" (rapid-fire), "confirm", or "immediate"
	FsrsVersion         string  `json:"fsrs_version"`                                // "fsrs6" (21 weights) or "fsrs5" (19 weights)
	FsrsParams          string  `json:"fsrs_params"`                                 // Custom parameter weights JSON (or empty for defaults)
	Extra               string  `json:"extra"`                                       // Arbitrary extension JSON metadata for client features
}

// Note represents a single text document synchronized into a vault.
// A Note serves as the parent container for 1 to N atomic Concepts.
type Note struct {
	ID                string  `json:"id"`                                                          // Unique note ULID
	VaultID           string  `json:"vault_id"`                                                    // Parent vault ULID
	Path              string  `json:"path"`                                                        // Note path relative to vault root (e.g. "Biology/Mitosis.md")
	Title             string  `json:"title"`                                                       // Note title derived from its filename
	Lifecycle         string  `json:"lifecycle"`                                                   // "active", "archived" (deleted on client), or "excluded"
	Enrolled          bool    `gorm:"serializer:flag" json:"enrolled"`                             // True if note is enrolled in active oral practice
	KnowledgeState    string  `json:"knowledge_state"`                                             // Roll-up mastery: "unseen", "learning", "familiar", "mastered"
	Importance        string  `json:"importance"`                                                  // Pedagogical importance: "core", "supporting", "detail"
	MarkedForReviewAt *int64  `json:"marked_for_review_at"`                                        // Timestamp if manually marked for urgent review
	CurrentRevisionID *string `json:"current_revision_id"`                                         // Active note_revisions record pointer
	LastSeenAt        int64   `json:"last_seen_at"`                                                // Timestamp when last seen in client sync manifest
	UpdatedAt         int64   `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"updated_at"` // Timestamp of last note mutation
	ArchivedAt         *int64  `json:"archived_at"`                                                 // Timestamp when note was archived/deleted
	ProcessingProgress string  `gorm:"->" json:"processing_progress,omitempty"`
	ExtractionState    string  `gorm:"->" json:"extraction_state,omitempty"` // Current revision's extraction state; set by note listings
}

// NoteRevision represents an immutable snapshot of note content at a specific version.
type NoteRevision struct {
	ProcessingProgress string `json:"processing_progress,omitempty"`
	ID                 string `json:"id"` // Unique revision ULID
	NoteID          string `json:"note_id"`          // Parent note ULID
	RawHash         string `json:"raw_hash"`         // SHA-256 of raw file content for fast sync detection
	SemanticHash    string `json:"semantic_hash"`    // SHA-256 of normalized text (ignores cosmetic whitespace)
	WordCount       int    `json:"word_count"`       // Word count of the note text
	Minhash         []byte `json:"minhash"`          // 256-byte MinHash locality-sensitive fingerprint
	Content         []byte `json:"content"`          // Original UTF-8 text content for diff reconciliation
	ClientMtime     int64  `json:"client_mtime"`     // Client file modification time
	ObservedAt      int64  `json:"observed_at"`      // Server observation timestamp
	ExtractionState string `json:"extraction_state"` // "pending", "running", "done", "failed", "skipped"
}
