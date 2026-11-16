package sync_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/jobs"
	noteservice "github.com/aleemkin/reka/internal/core/notes"
	"github.com/aleemkin/reka/internal/core/store"
	storedb "github.com/aleemkin/reka/internal/core/store/db"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
	"github.com/aleemkin/reka/internal/core/store/system"
	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/core/testkit"
	"github.com/aleemkin/reka/internal/core/testkit/fakes"
	"github.com/aleemkin/reka/internal/core/vault"
)

func TestSyncServicesRequireOwnerPrincipal(t *testing.T) {
	env := setupSyncTestEnv(t)
	owner := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "sync-owner"})
	if err := env.vaultSvc.UpsertVaultWithUser(owner, "owned", "sync-owner", "Original"); err != nil {
		t.Fatal(err)
	}
	results, err := env.syncSvc.UploadNotes(owner, "owned", []noteservice.NoteUploadItem{{Path: "private.md", Content: "Private knowledge"}})
	if err != nil || len(results) != 1 {
		t.Fatalf("seed note: %+v %v", results, err)
	}
	notes, _, err := env.syncSvc.ListNotes(owner, "owned", "active", nil, 10, "")
	if err != nil || len(notes) != 1 {
		t.Fatalf("seed note: %+v %v", notes, err)
	}
	foreign := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "other"})
	if _, err := env.syncSvc.AuthorizeNote(foreign, notes[0].ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("foreign note read: %v", err)
	}
	if _, err := env.syncSvc.PatchNote(foreign, notes[0].ID, noteservice.NotePatch{}); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("foreign note patch: %v", err)
	}
	if _, err := env.syncSvc.AuthorizeNote(foreign, "missing"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("missing note: %v", err)
	}
	if _, err := env.syncSvc.SyncManifest(context.Background(), "owned", noteservice.ManifestRequest{}); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("manifest without principal: %v", err)
	}
	if _, err := env.syncSvc.UploadNotes(foreign, "owned", []noteservice.NoteUploadItem{{Path: "private.md", Content: "Replaced"}}); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("foreign upload: %v", err)
	}
}

func TestUploadPersistsRequiredJobAtomicallyAndSnapshotsMode(t *testing.T) {
	env := setupSyncTestEnv(t)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "sync-owner"})
	if err := env.vaultSvc.UpsertVaultWithUser(ctx, "owned", "sync-owner", "Notes"); err != nil {
		t.Fatal(err)
	}
	if _, err := env.db.Writer().Exec(`CREATE FUNCTION fail_extract_enqueue_fn() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test enqueue failure'; END $$; CREATE TRIGGER fail_extract_enqueue BEFORE INSERT ON jobs FOR EACH ROW EXECUTE FUNCTION fail_extract_enqueue_fn()`); err != nil {
		t.Fatal(err)
	}
	items := []noteservice.NoteUploadItem{{Path: "atomic.md", Content: "First revision", Mtime: 1}}
	result, err := env.syncSvc.UploadNotes(ctx, "owned", items)
	if err != nil || len(result) != 1 || result[0].Status != "failed" {
		t.Fatalf("enqueue failure not reported: %+v %v", result, err)
	}
	for _, table := range []string{"notes", "note_revisions", "jobs"} {
		var n int
		if err := env.db.Reader().QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&n); err != nil || n != 0 {
			t.Fatalf("partial %s write: %d %v", table, n, err)
		}
	}
	select {
	case <-env.jobQueue.NotifyChannel():
		t.Fatal("worker notified before failed transaction committed")
	default:
	}
	if _, err := env.db.Writer().Exec(`DROP TRIGGER fail_extract_enqueue ON jobs`); err != nil {
		t.Fatal(err)
	}
	result, err = env.syncSvc.UploadNotes(ctx, "owned", items)
	if err != nil || len(result) != 1 || result[0].Status != "created" {
		t.Fatalf("upload: %+v %v", result, err)
	}
	select {
	case <-env.jobQueue.NotifyChannel():
	default:
		t.Fatal("committed job did not notify worker")
	}
}

type testSyncEnv struct {
	db       storedb.Database
	jobQueue *jobs.JobQueue
	vaultSvc *vault.Service
	syncSvc  *noteservice.Service
}

func setupSyncTestEnv(t *testing.T) *testSyncEnv {
	t.Helper()

	db := testdb.Open(t)

	owner := testkit.NewLearning(t, db)
	owner.User.ID = "sync-owner"
	owner.BuildUser()
	vaultRepo := knowledge.NewVaultRepo(db)
	jobRepo := system.NewJobRepo(db)
	jobQueue := jobs.NewJobQueue(jobRepo)
	clock := fakes.NewFakeClock(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	idGen := fakes.NewFakeIDGen("test-sync-")

	vaultSvc := vault.NewService(store.New(vaultRepo.DB()), clock)
	syncSvc := noteservice.NewService(store.New(db), jobQueue, idGen, clock, nil)

	return &testSyncEnv{
		db:       db,
		jobQueue: jobQueue,
		vaultSvc: vaultSvc,
		syncSvc:  syncSvc,
	}
}

func TestUploadContentAdmissionAndWhitespaceEdits(t *testing.T) {
	env := setupSyncTestEnv(t)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "sync-owner"})
	if err := env.vaultSvc.UpsertVaultWithUser(ctx, "owned", "sync-owner", "Documents"); err != nil {
		t.Fatal(err)
	}
	// The same byte limit applies to either extension and counts Unicode bytes.
	for _, path := range []string{"large.md", "large.txt"} {
		result, err := env.syncSvc.UploadNotes(ctx, "owned", []noteservice.NoteUploadItem{{Path: path, Content: strings.Repeat("🙂", learning.MaxContentBytes/4+1)}})
		if err != nil || result[0].Status != "failed" || !strings.Contains(result[0].Error, "5000000") || !strings.Contains(result[0].Error, "5000004") {
			t.Fatalf("admission: %+v %v", result, err)
		}
	}
	for _, table := range []string{"notes", "note_revisions", "jobs"} {
		var count int
		if err := env.db.Reader().QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("rejected content wrote %s: %d %v", table, count, err)
		}
	}
	results, err := env.syncSvc.UploadNotes(ctx, "owned", []noteservice.NoteUploadItem{{Path: "boundary.txt", Content: strings.Repeat("x", learning.MaxContentBytes), Mtime: 1}, {Path: "cells.txt", Content: "Cells produce ATP.", Mtime: 1}})
	if err != nil || results[0].Status != "created" || results[1].Status != "created" {
		t.Fatalf("valid upload: %+v %v", results, err)
	}
	// Reformatting before extraction completes must not orphan the pending work.
	next, err := env.syncSvc.UploadNotes(ctx, "owned", []noteservice.NoteUploadItem{{Path: "cells.txt", Content: "Cells\tproduce\nATP.", Mtime: 2}})
	if err != nil || next[0].Status != "updated" {
		t.Fatalf("pending extraction skipped: %+v %v", next, err)
	}
	note, err := env.syncSvc.AuthorizeNote(ctx, next[0].NoteID)
	if err != nil || note.Title != "cells" {
		t.Fatalf("plain-text title: %+v %v", note, err)
	}
	var count int
	if err := env.db.Reader().QueryRow("SELECT COUNT(*) FROM jobs WHERE kind='extract_note'").Scan(&count); err != nil || count != 3 {
		t.Fatalf("pending extraction jobs: %d %v", count, err)
	}
}
