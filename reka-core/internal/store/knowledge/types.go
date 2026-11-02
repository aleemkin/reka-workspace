// Package knowledge manages persistence for vaults, markdown notes/cards, revisions, and lifecycle status.
package knowledge

// Vault represents a user-managed knowledge repository (such as an Obsidian vault).
type Vault struct {
	ID        string `json:"id"`                // Unique vault ULID
	UserID    string `json:"user_id,omitempty"` // Owning user ULID
	Name      string `json:"name"`              // User-facing vault name
	CreatedAt int64  `json:"created_at"`        // Registration timestamp in Unix milliseconds
}

// VaultSettings encapsulates user-configurable learning parameters and algorithm options.
type VaultSettings struct {
	ModelMode           string  `json:"model_mode"`            // starter, balanced, or flagship
	VaultID             string  `json:"vault_id"`              // Primary key, references vaults(id)
	DesiredRetention    float64 `json:"desired_retention"`     // Target recall probability (default 0.90, range 0.70-0.97)
	NewConceptsPerDay   int     `json:"new_concepts_per_day"`  // Cap on new concepts per day (0 for unlimited)
	NewEveryNReviews    int     `json:"new_every_n_reviews"`   // Pacing ratio: 1 new card every N reviews (0 for unrestricted)
	ConceptCooldownMin  int     `json:"concept_cooldown_min"`  // Minutes before a concept can be reviewed again (0 for immediate)
	RelearnDelayMin     int     `json:"relearn_delay_min"`     // Wait time (minutes) after rating Again in same session
	MaxIntervalDays     int     `json:"max_interval_days"`     // Ceiling on projected interval (default 365)
	AllowPracticeAhead  bool    `json:"allow_practice_ahead"`  // If true, future due items can be served early
	DayStartHour        int     `json:"day_start_hour"`        // Cutover hour for new study day (e.g. 4 for 04:00 AM)
	Timezone            string  `json:"timezone"`              // IANA timezone identifier (e.g. "UTC" or "America/New_York")
	Language            string  `json:"language"`              // Primary language code (e.g. "en" or "auto")
	DefaultFeedbackMode string  `json:"default_feedback_mode"` // "deferred" (rapid-fire), "confirm", or "immediate"
	FsrsVersion         string  `json:"fsrs_version"`          // "fsrs6" (21 weights) or "fsrs5" (19 weights)
	FsrsParams          string  `json:"fsrs_params"`           // Custom parameter weights JSON (or empty for defaults)
	Extra               string  `json:"extra"`                 // Arbitrary extension JSON metadata for client features
}

// Card represents a single markdown note synchronized into a vault.
// A Card serves as the parent container for 1 to N atomic Concepts.
type Card struct {
	ID                string  `json:"id"`                   // Unique card ULID
	VaultID           string  `json:"vault_id"`             // Parent vault ULID
	Path              string  `json:"path"`                 // Note path relative to vault root (e.g. "Biology/Mitosis.md")
	Title             string  `json:"title"`                // Note title extracted from H1 header or filename
	Lifecycle         string  `json:"lifecycle"`            // "active", "archived" (deleted on client), or "excluded"
	Enrolled          bool    `json:"enrolled"`             // True if card is enrolled in active oral practice
	KnowledgeState    string  `json:"knowledge_state"`      // Roll-up mastery: "unseen", "learning", "familiar", "mastered"
	Importance        string  `json:"importance"`           // Pedagogical importance: "core", "supporting", "detail"
	MarkedForReviewAt *int64  `json:"marked_for_review_at"` // Timestamp if manually marked for urgent review
	CurrentRevisionID *string `json:"current_revision_id"`  // Active card_revisions record pointer
	LastSeenAt        int64   `json:"last_seen_at"`         // Timestamp when last seen in client sync manifest
	UpdatedAt         int64   `json:"updated_at"`           // Timestamp of last card mutation
	ArchivedAt        *int64  `json:"archived_at"`          // Timestamp when note was archived/deleted
}

// Note is the domain-aligned alias for Card.
type Note = Card

// CardRevision represents an immutable snapshot of note content at a specific version.
type CardRevision struct {
	ID              string `json:"id"`               // Unique revision ULID
	CardID          string `json:"card_id"`          // Parent card ULID
	RawHash         string `json:"raw_hash"`         // SHA-256 of raw file content for fast sync detection
	SemanticHash    string `json:"semantic_hash"`    // SHA-256 of normalized text (ignores cosmetic whitespace)
	WordCount       int    `json:"word_count"`       // Word count of the note text
	Minhash         []byte `json:"minhash"`          // 256-byte MinHash locality-sensitive fingerprint
	Sections        string `json:"sections"`         // JSON array of parsed Markdown sections and headings
	Content         []byte `json:"content"`          // Compressed raw text content for diff reconciliation
	ClientMtime     int64  `json:"client_mtime"`     // Client file modification time
	ObservedAt      int64  `json:"observed_at"`      // Server observation timestamp
	ExtractionState string `json:"extraction_state"` // "pending", "running", "done", "failed", "skipped"
}

// NoteRevision is the domain-aligned alias for CardRevision.
type NoteRevision = CardRevision
