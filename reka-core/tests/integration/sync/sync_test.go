package sync_test

import (
	"context"
	"errors"
	"github.com/aleemkin/reka-contracts/learning"
	"strings"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/service/sync"
	"github.com/aleemkin/reka-core/internal/service/vault"
	storedb "github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/store/testdb"
	"github.com/aleemkin/reka-core/internal/testkit"
	"github.com/aleemkin/reka-core/internal/testkit/fakes"
)

func TestSyncServicesRequireOwnerPrincipal(t *testing.T) {
	env := setupSyncTestEnv(t)
	owner := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "sync-owner"})
	if err := env.vaultSvc.UpsertVaultWithUser(owner, "owned", "sync-owner", "Original"); err != nil {
		t.Fatal(err)
	}
	results, err := env.syncSvc.UploadNotes(owner, "owned", []sync.NoteUploadItem{{Path: "private.md", Content: "Private knowledge"}})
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
	if _, err := env.syncSvc.PatchNote(foreign, notes[0].ID, sync.NotePatch{}); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("foreign note patch: %v", err)
	}
	if _, err := env.syncSvc.AuthorizeNote(foreign, "missing"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("missing note: %v", err)
	}
	if _, err := env.syncSvc.SyncManifest(context.Background(), "owned", sync.ManifestRequest{}); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatalf("manifest without principal: %v", err)
	}
	if _, err := env.syncSvc.UploadNotes(foreign, "owned", []sync.NoteUploadItem{{Path: "private.md", Content: "Replaced"}}); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("foreign upload: %v", err)
	}
}

func TestUploadPersistsRequiredJobAtomicallyAndSnapshotsMode(t *testing.T) {
	env := setupSyncTestEnv(t)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "sync-owner"})
	if err := env.vaultSvc.UpsertVaultWithUser(ctx, "owned", "sync-owner", "Notes"); err != nil {
		t.Fatal(err)
	}
	env.jobQueue.SetModelProfiles(map[string]string{"balanced": "model-balanced", "flagship": "model-flagship"})
	if _, err := env.db.Writer().Exec(`CREATE FUNCTION fail_extract_enqueue_fn() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'test enqueue failure'; END $$; CREATE TRIGGER fail_extract_enqueue BEFORE INSERT ON jobs FOR EACH ROW EXECUTE FUNCTION fail_extract_enqueue_fn()`); err != nil {
		t.Fatal(err)
	}
	items := []sync.NoteUploadItem{{Path: "atomic.md", Content: "First revision", Mtime: 1}}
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
	mode := "flagship"
	if _, err := env.vaultSvc.UpdateSettings(ctx, "owned", vault.SettingsPatch{ModelMode: &mode}); err != nil {
		t.Fatal(err)
	}
	var storedMode, storedModel string
	if err := env.db.Reader().QueryRow(`SELECT mode, model FROM jobs`).Scan(&storedMode, &storedModel); err != nil {
		t.Fatal(err)
	}
	if storedMode != "balanced" || storedModel != "model-balanced" {
		t.Fatalf("queued model changed with settings: %s/%s", storedMode, storedModel)
	}
	mode = "unsupported"
	if _, err := env.vaultSvc.UpdateSettings(ctx, "owned", vault.SettingsPatch{ModelMode: &mode}); err == nil {
		t.Fatal("unsupported model mode accepted")
	}
}

type testSyncEnv struct {
	db       storedb.Database
	jobQueue *jobs.JobQueue
	vaultSvc *vault.Service
	syncSvc  *sync.Service
}

func setupSyncTestEnv(t *testing.T) *testSyncEnv {
	t.Helper()

	db := testdb.Open(t)

	owner := testkit.NewLearning(t, db)
	owner.User.ID = "sync-owner"
	owner.BuildUser()
	vaultRepo := knowledge.NewVaultRepo(db)
	noteRepo := knowledge.NewNoteRepo(db)
	jobRepo := system.NewJobRepo(db)
	jobQueue := jobs.NewJobQueue(jobRepo)
	clock := fakes.NewFakeClock(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	idGen := fakes.NewFakeIDGen("test-sync-")

	vaultSvc := vault.NewService(vaultRepo, clock)
	syncSvc := sync.NewService(db, vaultRepo, noteRepo, jobQueue, idGen, clock, nil)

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
		result, err := env.syncSvc.UploadNotes(ctx, "owned", []sync.NoteUploadItem{{Path: path, Content: strings.Repeat("🙂", 8193)}})
		if err != nil || result[0].Status != "failed" || !strings.Contains(result[0].Error, "32768") || !strings.Contains(result[0].Error, "32772") {
			t.Fatalf("admission: %+v %v", result, err)
		}
	}
	for _, table := range []string{"notes", "note_revisions", "jobs"} {
		var count int
		if err := env.db.Reader().QueryRow("SELECT COUNT(*) FROM " + table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("rejected content wrote %s: %d %v", table, count, err)
		}
	}
	results, err := env.syncSvc.UploadNotes(ctx, "owned", []sync.NoteUploadItem{{Path: "boundary.txt", Content: strings.Repeat("x", learning.MaxContentBytes), Mtime: 1}, {Path: "cells.txt", Content: "Cells produce ATP.", Mtime: 1}})
	if err != nil || results[0].Status != "created" || results[1].Status != "created" {
		t.Fatalf("valid upload: %+v %v", results, err)
	}
	// Reformatting before extraction completes must not orphan the pending work.
	next, err := env.syncSvc.UploadNotes(ctx, "owned", []sync.NoteUploadItem{{Path: "cells.txt", Content: "Cells\tproduce\nATP.", Mtime: 2}})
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
