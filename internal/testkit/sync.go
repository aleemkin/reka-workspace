package testkit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/aleemkin/reka/internal/knowledge/notes"
	"github.com/aleemkin/reka/internal/knowledge/notes/couchdb"
	"github.com/aleemkin/reka/internal/model"
)

type SyncedNote struct{ NoteID, Path, Content, RevisionID string }

func SyncNote(t *testing.T, ctx context.Context, service *notes.Service, vault, path, content string) SyncedNote {
	t.Helper()
	since, err := service.Checkpoint(ctx, vault)
	if err != nil {
		t.Fatal(err)
	}
	key := sha256.Sum256([]byte(path))
	id := model.NewULIDGen().NewID()
	sequence, _ := json.Marshal(id)
	doc := couchdb.Document{ID: path, Rev: "1-" + id, NoteID: hex.EncodeToString(key[:]), Content: content}
	if err = service.ConsumeChanges(ctx, vault, since, couchdb.Changes{LastSeq: sequence, Results: []couchdb.Change{{ID: path, Doc: doc}}}); err != nil {
		t.Fatal(err)
	}
	listed, _, err := service.ListNotes(ctx, vault, "", nil, 1000, "")
	if err != nil {
		t.Fatal(err)
	}
	for _, note := range listed {
		if note.Path == path && note.CurrentRevisionID != nil {
			return SyncedNote{NoteID: note.ID, Path: path, Content: content, RevisionID: *note.CurrentRevisionID}
		}
	}
	t.Fatalf("synchronized note %s missing", path)
	return SyncedNote{}
}
