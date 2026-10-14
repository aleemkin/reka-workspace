package postgres

type Note struct {
	ID                 string  `json:"id"`
	VaultID            string  `json:"vault_id"`
	Path               string  `json:"path"`
	Title              string  `json:"title"`
	Lifecycle          string  `json:"lifecycle"`
	Enrolled           bool    `gorm:"serializer:flag" json:"enrolled"`
	KnowledgeState     string  `json:"knowledge_state"`
	Importance         string  `json:"importance"`
	MarkedForReviewAt  *int64  `json:"marked_for_review_at"`
	CurrentRevisionID  *string `json:"current_revision_id"`
	LastSeenAt         int64   `json:"last_seen_at"`
	UpdatedAt          int64   `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"updated_at"`
	ArchivedAt         *int64  `json:"archived_at"`
	ProcessingProgress string  `gorm:"->" json:"processing_progress,omitempty"`
	ExtractionState    string  `gorm:"->" json:"extraction_state,omitempty"`
}

type NoteRevision struct {
	ProcessingProgress string `json:"processing_progress,omitempty"`
	ID                 string `json:"id"`
	NoteID             string `json:"note_id"`
	RawHash            string `json:"raw_hash"`
	SemanticHash       string `json:"semantic_hash"`
	WordCount          int    `json:"word_count"`
	Content            []byte `json:"content"`
	ObservedAt         int64  `json:"observed_at"`
	ExtractionState    string `json:"extraction_state"`
}

func (n *Note) SameRevision(other *Note) bool {
	left, right := n.CurrentRevisionID, other.CurrentRevisionID
	if left == nil || right == nil {
		return left == nil && right == nil
	}
	return *left == *right
}
