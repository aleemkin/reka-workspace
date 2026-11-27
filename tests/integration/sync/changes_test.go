package sync_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/auth/identity"
	"github.com/aleemkin/reka/internal/knowledge/notes/couchdb"
	"github.com/aleemkin/reka/internal/model"
	"github.com/aleemkin/reka/internal/testkit"
)

func TestTwoLearningReplicasResumeCouchDBAndKeepRenameHistory(t *testing.T) {
	endpoint := os.Getenv("REKA_TEST_COUCHDB_URL")
	if endpoint == "" {
		t.Skip("run scripts/test-couchdb.sh")
	}
	env := setupSyncTestEnv(t)
	ctx, cancel := context.WithCancel(identity.WithPrincipal(context.Background(), identity.Principal{UserID: "sync-owner"}))
	defer cancel()
	vault := "feed-" + model.NewULIDGen().NewID()
	testkit.RequireNoError(t, env.vaultSvc.UpsertVaultWithUser(ctx, vault, "sync-owner", "Feed"))
	client, err := couchdb.New(endpoint, os.Getenv("REKA_TEST_COUCHDB_USER"), os.Getenv("REKA_TEST_COUCHDB_PASSWORD"))
	testkit.RequireNoError(t, err)
	if err = client.Provision(ctx, vault); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{}, 2)
	for range 2 {
		go func() {
			env.syncSvc.Follow(ctx, client)
			done <- struct{}{}
		}()
	}
	t.Cleanup(func() {
		cancel()
		for range 2 {
			select {
			case <-done:
			case <-time.After(5 * time.Second):
				t.Fatal("feed did not stop")
			}
		}
	})
	write := func(path, revision, content string, deleted bool) string {
		t.Helper()
		doc := map[string]any{"_id": path, "note_id": "stable-source", "content": content, "_deleted": deleted}
		if revision != "" {
			doc["_rev"] = revision
		}
		body, _ := json.Marshal(doc)
		response, err := client.Request(ctx, "PUT", "/"+couchdb.Database(vault)+"/"+path, "", strings.NewReader(string(body)))
		testkit.RequireNoError(t, err)
		defer response.Body.Close()
		if response.StatusCode != 201 && response.StatusCode != 200 {
			raw, _ := io.ReadAll(response.Body)
			t.Fatalf("document write %s rev %s: %d %s", path, revision, response.StatusCode, raw)
		}
		var result struct {
			Rev string `json:"rev"`
		}
		if err = json.NewDecoder(response.Body).Decode(&result); err != nil {
			t.Fatal(err)
		}

		return result.Rev
	}
	wait := func(path, lifecycle string) (string, string) {
		t.Helper()
		deadline := time.Now().Add(8 * time.Second)
		for time.Now().Before(deadline) {
			listed, _, err := env.syncSvc.ListNotes(ctx, vault, "", nil, 100, "")
			testkit.RequireNoError(t, err)
			for _, note := range listed {
				if note.Path == path && note.Lifecycle == lifecycle && note.CurrentRevisionID != nil {
					return note.ID, *note.CurrentRevisionID
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("feed did not project %s %s", path, lifecycle)
		return "", ""
	}
	rev := write("one.md", "", "Cells produce ATP.", false)
	id, revision := wait("one.md", "active")
	movedRev := write("renamed.md", "", "Cells produce ATP.", false)
	movedID, movedRevision := wait("renamed.md", "active")
	if movedID != id || movedRevision != revision {
		t.Fatal("rename lost learning identity or re-extracted unchanged content")
	}
	write("one.md", rev, "", true)
	write("renamed.md", movedRev, "", true)
	wait("renamed.md", "archived")
	write("renamed.md", "", "Cells produce ATP.", false)
	if restored, current := wait("renamed.md", "active"); restored != id || current != revision {
		t.Fatal("restoring the same content lost its learning history")
	}
	var revisions, jobs int
	err = env.db.Reader().QueryRow(`SELECT (SELECT count(*) FROM note_revisions WHERE note_id=$1),
		(SELECT count(*) FROM river_job WHERE args->'payload'->>'note_id'=$1)`, id).Scan(&revisions, &jobs)
	if err != nil || revisions != 1 || jobs != 1 {
		t.Fatalf("duplicate feed effects: revisions=%d jobs=%d err=%v", revisions, jobs, err)
	}
}

func TestMoveOntoOccupiedPathKeepsBothLearningRecords(t *testing.T) {
	env := setupSyncTestEnv(t)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "sync-owner"})
	testkit.RequireNoError(t, env.vaultSvc.UpsertVaultWithUser(ctx, "reuse", "sync-owner", "Reuse"))
	previous := testkit.SyncNote(t, ctx, env.syncSvc, "reuse", "reused.md", "First note")
	moving := testkit.SyncNote(t, ctx, env.syncSvc, "reuse", "moving.md", "Second note")
	since, err := env.syncSvc.Checkpoint(ctx, "reuse")
	testkit.RequireNoError(t, err)
	key := sha256.Sum256([]byte("moving.md"))
	batch := couchdb.Changes{LastSeq: []byte(`"reused-path"`), Results: []couchdb.Change{
		{ID: "reused.md", Doc: couchdb.Document{Rev: "2-move", NoteID: hex.EncodeToString(key[:]), Content: "Second note"}},
		{ID: "moving.md", Deleted: true, Doc: couchdb.Document{Rev: "2-delete"}},
	}}
	if err = env.syncSvc.ConsumeChanges(ctx, "reuse", since, batch); err != nil {
		t.Fatal(err)
	}
	moved, err := env.syncSvc.AuthorizeNote(ctx, moving.NoteID)
	testkit.RequireNoError(t, err)
	old, err := env.syncSvc.AuthorizeNote(ctx, previous.NoteID)
	testkit.RequireNoError(t, err)
	if moved.Path != "reused.md" || moved.Lifecycle != "active" || *moved.CurrentRevisionID != moving.RevisionID {
		t.Fatalf("move lost learning record: %+v", moved)
	}
	if old.Lifecycle != "archived" || *old.CurrentRevisionID != previous.RevisionID {
		t.Fatalf("replaced record lost: %+v", old)
	}
}
