package sync_test

import (
	"context"
	"strings"
	"testing"

	"github.com/aleemkin/reka/internal/auth/identity"
	learning "github.com/aleemkin/reka/internal/knowledge/learning/content"
	noteservice "github.com/aleemkin/reka/internal/knowledge/notes"
	"github.com/aleemkin/reka/internal/knowledge/notes/couchdb"
	"github.com/aleemkin/reka/internal/knowledge/vault"
	"github.com/aleemkin/reka/internal/model"
	store "github.com/aleemkin/reka/internal/persistence"
	storedb "github.com/aleemkin/reka/internal/platform/postgres/db"
	"github.com/aleemkin/reka/internal/testkit"
	testdb "github.com/aleemkin/reka/internal/testkit/storetest"
)

func TestFailedEnqueueRollsBackNoteAndCheckpoint(t *testing.T) {
	env := setupSyncTestEnv(t)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "sync-owner"})
	testkit.RequireNoError(t, env.vaultSvc.UpsertVaultWithUser(ctx, "owned", "sync-owner", "Study"))
	if _, err := env.db.Writer().Exec(`CREATE FUNCTION fail_extract_enqueue_fn() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test enqueue failure'; END $$; CREATE TRIGGER fail_extract_enqueue BEFORE INSERT ON river_job FOR EACH ROW EXECUTE FUNCTION fail_extract_enqueue_fn()`); err != nil {
		t.Fatal(err)
	}
	request := couchdb.Changes{LastSeq: []byte(`"1-seq"`), Results: []couchdb.Change{{ID: "atomic.md", Doc: couchdb.Document{ID: "atomic.md", Rev: "1-atomic", NoteID: "atomic", Content: "First revision"}}}}
	if err := env.syncSvc.ConsumeChanges(ctx, "owned", "0", request); err == nil {
		t.Fatal("failed enqueue accepted")
	}

	for _, table := range []string{"notes", "note_revisions", "river_job", "couch_documents", "couch_checkpoints"} {
		var count int
		if err := env.db.Reader().QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("partial %s write: %d %v", table, count, err)
		}
	}

}

func TestChangeContentLimitsAndPendingWhitespaceEdits(t *testing.T) {
	env := setupSyncTestEnv(t)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "sync-owner"})
	testkit.RequireNoError(t, env.vaultSvc.UpsertVaultWithUser(ctx, "owned", "sync-owner", "Study"))
	invalid := couchdb.Changes{LastSeq: []byte(`"1-seq"`), Results: []couchdb.Change{{ID: "large.md", Doc: couchdb.Document{ID: "large.md", Rev: "1-large", NoteID: "large", Content: strings.Repeat("🙂", learning.MaxContentBytes/4+1)}}}}
	if err := env.syncSvc.ConsumeChanges(ctx, "owned", "0", invalid); err == nil {
		t.Fatal("oversized content accepted")
	}

	first := testkit.SyncNote(t, ctx, env.syncSvc, "owned", "cells.md", "Cells produce ATP.")
	next := testkit.SyncNote(t, ctx, env.syncSvc, "owned", "cells.md", "Cells\tproduce\nATP.")
	if first.RevisionID == next.RevisionID {
		t.Fatal("pending extraction was orphaned")
	}
	var count int
	if err := env.db.Reader().QueryRow(`SELECT COUNT(*) FROM river_job WHERE args->>'task'='extract_note'`).Scan(&count); err != nil || count != 2 {
		t.Fatalf("pending extraction jobs: %d %v", count, err)
	}
}

type testSyncEnv struct {
	db       storedb.Database
	vaultSvc *vault.Service
	syncSvc  *noteservice.Service
}

func setupSyncTestEnv(t *testing.T) *testSyncEnv {
	t.Helper()

	db := testdb.Open(t)

	owner := testkit.NewLearning(t, db)
	owner.User.ID = "sync-owner"
	owner.BuildUser()
	repositories := store.New(db)
	jobQueue := repositories.NewJobQueue()
	clock := model.RealClock{}
	idGen := model.NewULIDGen()

	vaultSvc := vault.NewService(repositories, clock)
	syncSvc := noteservice.NewService(repositories, jobQueue, idGen, clock, nil)

	return &testSyncEnv{
		db:       db,
		vaultSvc: vaultSvc,
		syncSvc:  syncSvc,
	}
}
