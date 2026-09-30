package extract

type Job struct {
	NoteID     string `json:"note_id"`
	RevisionID string `json:"revision_id"`
	VaultID    string `json:"vault_id"`
}
