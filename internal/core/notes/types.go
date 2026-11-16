package notes

import "time"

// ManifestNote describes a client-side note entry in a sync manifest.
type ManifestNote struct {
	Path     string `json:"path"`               // Relative file path within the note vault
	RawHash  string `json:"raw_hash"`           // SHA-256 digest of raw file bytes on disk
	Mtime    int64  `json:"mtime"`              // File modification timestamp (Unix milliseconds)
	Size     int64  `json:"size,omitempty"`     // Optional file size in bytes
	Enrolled *bool  `json:"enrolled,omitempty"` // Optional explicit practice enrollment change; nil preserves the server choice
}

// ManifestRequest holds the parameters for client vault manifest synchronization.
type ManifestRequest struct {
	Full  bool           `json:"full"`  // True if full snapshot; unlisted notes will be archived
	Notes []ManifestNote `json:"notes"` // Current client note inventory
}

// ManifestResponse is the result of manifest comparison between client and server.
type ManifestResponse struct {
	PreservesEnrollment bool     `json:"preserves_enrollment"` // Omitted enrollment leaves existing practice preferences unchanged
	NeedUpload          []string `json:"need_upload"`          // Paths that need to be uploaded
	Unchanged           int      `json:"unchanged"`            // Count of notes whose raw hash matched
	EnrollmentChanged   []string `json:"enrollment_changed"`   // Notes whose enrollment flag differed
	MissingOnClient     []string `json:"missing_on_client"`    // Notes archived on server due to absence
}

// NoteUploadItem is an individual note file in an upload batch.
type NoteUploadItem struct {
	Path     string `json:"path"`               // Relative path within vault
	Content  string `json:"content"`            // Original UTF-8 content (plain text or Markdown)
	RawHash  string `json:"raw_hash,omitempty"` // Client-computed SHA-256 (optional)
	Mtime    int64  `json:"mtime"`              // Client file modification timestamp
	Enrolled *bool  `json:"enrolled,omitempty"` // Explicit enrollment override
}

// NoteUploadResult describes the server disposition of an uploaded note.
type NoteUploadResult struct {
	Status     string `json:"status"`                // "created", "updated", "unchanged", "ignored", or "failed"
	Path       string `json:"path"`                  // Note path
	NoteID     string `json:"note_id"`               // Assigned or existing note ID
	RevisionID string `json:"revision_id,omitempty"` // ID of newly created revision
	Error      string `json:"error,omitempty"`       // Error message if processing failed
}

// ExtractionQuietPeriod delays extraction of an uploaded revision. Clients
// publish while a note is being written; a revision replaced within this
// window is skipped before any model call, so only a note that has stopped
// changing is extracted and paid for.
const ExtractionQuietPeriod = 10 * time.Second

// ExtractNoteJobPayload is the JSON payload for the asynchronous `extract_note` job.
type ExtractNoteJobPayload struct {
	NoteID     string `json:"note_id"`     // Note primary key
	RevisionID string `json:"revision_id"` // Revision to extract concepts from
	VaultID    string `json:"vault_id"`    // Vault containing the note
}

// RenameResponse holds the result of renaming or moving a note.
type RenameResponse struct {
	NoteID   string `json:"note_id"`  // Note ID whose path was updated
	Path     string `json:"path"`     // New note path
	Relinked bool   `json:"relinked"` // True if relinked from an archived note via MinHash
}

// NotePatch holds optional fields for updating note metadata.
type NotePatch struct {
	Importance      *string `json:"importance,omitempty"`        // "core", "supporting", or "detail"
	Enrolled        *bool   `json:"enrolled,omitempty"`          // Enrolled for spaced repetition
	MarkedForReview *bool   `json:"marked_for_review,omitempty"` // Flagged for manual attention
	Lifecycle       *string `json:"lifecycle,omitempty"`         // "active", "excluded", "archived"
}
