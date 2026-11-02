package sync

// ManifestNote describes a client-side note entry in a sync manifest.
type ManifestNote struct {
	Path     string `json:"path"`           // Relative file path within the note vault
	RawHash  string `json:"raw_hash"`       // SHA-256 digest of raw file bytes on disk
	Mtime    int64  `json:"mtime"`          // File modification timestamp (Unix milliseconds)
	Size     int64  `json:"size,omitempty"` // Optional file size in bytes
	Enrolled bool   `json:"enrolled"`       // True if note is enrolled for active spaced repetition
}

// ManifestRequest holds the parameters for client vault manifest synchronization.
type ManifestRequest struct {
	Full  bool           `json:"full"`  // True if full snapshot; unlisted cards will be archived
	Notes []ManifestNote `json:"notes"` // Current client note inventory
}

// ManifestResponse is the result of manifest comparison between client and server.
type ManifestResponse struct {
	NeedUpload        []string `json:"need_upload"`        // Paths that need to be uploaded
	Unchanged         int      `json:"unchanged"`          // Count of notes whose raw hash matched
	EnrollmentChanged []string `json:"enrollment_changed"` // Notes whose enrollment flag differed
	MissingOnClient   []string `json:"missing_on_client"`  // Notes archived on server due to absence
}

// NoteUploadItem is an individual note file in an upload batch.
type NoteUploadItem struct {
	Path     string `json:"path"`               // Relative path within vault
	Content  string `json:"content"`            // Full markdown content
	RawHash  string `json:"raw_hash,omitempty"` // Client-computed SHA-256 (optional)
	Mtime    int64  `json:"mtime"`              // Client file modification timestamp
	Enrolled *bool  `json:"enrolled,omitempty"` // Explicit enrollment override
}

// NoteUploadResult describes the server disposition of an uploaded note.
type NoteUploadResult struct {
	Status     string `json:"status"`                // "created", "updated", "unchanged", or "ignored"
	Path       string `json:"path"`                  // Note path
	CardID     string `json:"card_id"`               // Assigned or existing card ID
	RevisionID string `json:"revision_id,omitempty"` // ID of newly created revision
	Error      string `json:"error,omitempty"`       // Error message if processing failed
}

// ExtractCardJobPayload is the JSON payload for the asynchronous `extract_card` job.
type ExtractCardJobPayload struct {
	CardID     string `json:"card_id"`     // Card primary key
	RevisionID string `json:"revision_id"` // Revision to extract concepts from
	VaultID    string `json:"vault_id"`    // Vault containing the card
}

// IngestNoteJobPayload is a domain-aligned alias for ExtractCardJobPayload.
type IngestNoteJobPayload = ExtractCardJobPayload

// RenameResponse holds the result of renaming or moving a note.
type RenameResponse struct {
	CardID   string `json:"card_id"`  // Card ID whose path was updated
	Path     string `json:"path"`     // New note path
	Relinked bool   `json:"relinked"` // True if relinked from an archived card via MinHash
}

// CardPatch holds optional fields for updating card metadata.
type CardPatch struct {
	Importance      *string `json:"importance,omitempty"`        // "core", "supporting", or "detail"
	Enrolled        *bool   `json:"enrolled,omitempty"`          // Enrolled for spaced repetition
	MarkedForReview *bool   `json:"marked_for_review,omitempty"` // Flagged for manual attention
	Lifecycle       *string `json:"lifecycle,omitempty"`         // "active", "excluded", "archived"
}

// NotePatch is a domain-aligned alias for CardPatch.
type NotePatch = CardPatch
