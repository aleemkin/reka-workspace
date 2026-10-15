package postgres

type Concept struct {
	ID               string `json:"id"`
	NoteID           string `json:"note_id"`
	Key              string `json:"key"`
	Status           string `json:"status"`
	CurrentVersionID string `gorm:"default:null" json:"current_version_id"`
	Position         int    `json:"position"`
	CreatedAt        int64  `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"created_at"`
	UpdatedAt        int64  `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"updated_at"`
}

type ConceptVersion struct {
	GenerationMetadata   string `json:"generation_metadata,omitempty"`
	MissingPrerequisites string `json:"missing_prerequisites"`
	ID                   string `json:"id"`
	ConceptID            string `json:"concept_id"`
	Version              int    `json:"version"`
	Title                string `json:"title"`
	Statement            string `json:"statement"`
	Kind                 string `json:"kind"`
	Importance           string `json:"importance"`
	KeyTerms             string `json:"key_terms"`
	Anchors              string `json:"anchors"`
	ChangeKind           string `json:"change_kind"`
	SourceRevisionID     string `gorm:"default:null" json:"source_revision_id"`
	CreatedAt            int64  `gorm:"autoCreateTime:false;autoUpdateTime:false" json:"created_at"`
}

type ConceptWithVersion struct {
	Concept Concept         `gorm:"embedded"`
	Version *ConceptVersion `gorm:"embedded;embeddedPrefix:version_"`
}
