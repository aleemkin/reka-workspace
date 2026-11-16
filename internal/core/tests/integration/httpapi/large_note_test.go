package httpapi_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/core/service/sync"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
)

func TestLargeNoteUploadAndProcessingProgress(t *testing.T) {
	f := newHTTPFixture(t)
	var created struct {
		Vault knowledge.Vault `json:"vault"`
	}
	f.json(t, "POST", "/api/v1/vaults", map[string]string{"name": "Study"}, &created)
	base := "/api/v1/vaults/" + created.Vault.ID
	var uploaded struct {
		Results []sync.NoteUploadResult `json:"results"`
	}
	f.json(t, "POST", base+"/sync/notes", map[string]any{"notes": []sync.NoteUploadItem{{Path: "large.md", Content: strings.Repeat("x", learning.MaxContentBytes), Mtime: 1}}}, &uploaded)
	if len(uploaded.Results) != 1 || uploaded.Results[0].Status != "created" {
		t.Fatalf("large upload: %+v", uploaded)
	}
	progress := `{"stage":"generating","completed":1,"total":2}`
	if _, err := f.repositories.DB().Writer().Exec(`UPDATE note_revisions SET processing_progress=$1 WHERE id=$2`, progress, uploaded.Results[0].RevisionID); err != nil {
		t.Fatal(err)
	}
	var listed struct {
		Notes []knowledge.Note `json:"notes"`
	}
	f.json(t, "GET", base+"/notes", nil, &listed)
	if len(listed.Notes) != 1 || listed.Notes[0].ProcessingProgress != progress {
		t.Fatalf("progress missing: %+v", listed)
	}
	response := f.doRequest("POST", base+"/sync/notes", []byte(`{"notes":[]}`+strings.Repeat(" ", 32<<20)), true)
	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized envelope: %d", response.Code)
	}
}
