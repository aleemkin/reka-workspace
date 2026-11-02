package sync_test

import (
	"context"
	"errors"

	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/service/sync"
	"github.com/aleemkin/reka-core/internal/service/vault"
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"
	storedb "github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func TestSyncServicesRequireOwnerPrincipal(t *testing.T) {
	env := setupSyncTestEnv(t)
	owner := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "sync-owner"})
	if err := env.vaultSvc.UpsertVault(owner, "owned", "Original"); err != nil {
		t.Fatal(err)
	}
	results, err := env.syncSvc.UploadNotes(owner, "owned", []sync.NoteUploadItem{{Path: "private.md", Content: "Private knowledge"}})
	if err != nil || len(results) != 1 {
		t.Fatalf("seed note: %+v %v", results, err)
	}
	cards, _, err := env.syncSvc.ListCards(owner, "owned", "active", nil, 10, "")
	if err != nil || len(cards) != 1 {
		t.Fatalf("seed card: %+v %v", cards, err)
	}
	foreign := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "other"})
	if _, err := env.syncSvc.GetCard(foreign, cards[0].ID); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("foreign card read: %v", err)
	}
	if _, err := env.syncSvc.PatchCard(foreign, cards[0].ID, sync.CardPatch{}); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("foreign card patch: %v", err)
	}
	if _, err := env.syncSvc.GetCard(foreign, "missing"); !errors.Is(err, identity.ErrNotFound) {
		t.Fatalf("missing card: %v", err)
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
	if err := env.vaultSvc.UpsertVault(ctx, "owned", "Notes"); err != nil {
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
	for _, table := range []string{"cards", "card_revisions", "jobs"} {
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
	db        storedb.Database
	vaultRepo *knowledge.VaultRepo
	cardRepo  *knowledge.CardRepo
	jobRepo   *system.JobRepo
	jobQueue  *jobs.JobQueue
	clock     *model.FakeClock
	idGen     *model.FakeIDGen
	vaultSvc  *vault.Service
	syncSvc   *sync.Service
}

func setupSyncTestEnv(t *testing.T) *testSyncEnv {
	t.Helper()

	db := testdb.Open(t)

	if err := storeAuth.NewAuthRepo(db).CreateUser(context.Background(), &storeAuth.User{ID: "sync-owner", GoogleID: "sync-owner", Email: "sync@local"}); err != nil {
		t.Fatal(err)
	}
	vaultRepo := knowledge.NewVaultRepo(db)
	cardRepo := knowledge.NewCardRepo(db)
	jobRepo := system.NewJobRepo(db)
	jobQueue := jobs.NewJobQueue(jobRepo)
	clock := model.NewFakeClock(time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC))
	idGen := model.NewFakeIDGen("test-sync-")

	vaultSvc := vault.NewService(vaultRepo, clock)
	syncSvc := sync.NewService(db, vaultRepo, cardRepo, jobQueue, idGen, clock, nil)

	return &testSyncEnv{
		db:        db,
		vaultRepo: vaultRepo,
		cardRepo:  cardRepo,
		jobRepo:   jobRepo,
		jobQueue:  jobQueue,
		clock:     clock,
		idGen:     idGen,
		vaultSvc:  vaultSvc,
		syncSvc:   syncSvc,
	}
}

func TestSyncManifest_NewNote(t *testing.T) {
	env := setupSyncTestEnv(t)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "sync-owner"})

	vaultID := "v1"
	_ = env.vaultSvc.UpsertVault(ctx, vaultID, "My Vault")

	req := sync.ManifestRequest{
		Full: true,
		Notes: []sync.ManifestNote{
			{Path: "physics.md", RawHash: "hash1", Mtime: 1000, Enrolled: true},
		},
	}

	resp, err := env.syncSvc.SyncManifest(ctx, vaultID, req)
	if err != nil {
		t.Fatalf("SyncManifest: %v", err)
	}
	if len(resp.NeedUpload) != 1 || resp.NeedUpload[0] != "physics.md" {
		t.Errorf("NeedUpload = %v, want ['physics.md']", resp.NeedUpload)
	}
}

func TestSyncUploadNotes_Lifecycle(t *testing.T) {
	env := setupSyncTestEnv(t)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "sync-owner"})

	vaultID := "v1"
	_ = env.vaultSvc.UpsertVault(ctx, vaultID, "My Vault")

	items := []sync.NoteUploadItem{
		{
			Path:    "entropy.md",
			Content: "# Entropy\n\nEntropy is a measure of disorder in a system.",
			Mtime:   1000,
		},
	}

	results, err := env.syncSvc.UploadNotes(ctx, vaultID, items)
	if err != nil {
		t.Fatalf("UploadNotes: %v", err)
	}
	if len(results) != 1 {
		t.Fatalf("results count = %d, want 1", len(results))
	}
	if results[0].Status != "created" {
		t.Errorf("status = %q, want 'created'", results[0].Status)
	}

	// Rename note
	renameResp, err := env.syncSvc.RenameNote(ctx, vaultID, "entropy.md", "physics/entropy.md")
	if err != nil {
		t.Fatalf("RenameNote: %v", err)
	}
	if renameResp.Path != "physics/entropy.md" {
		t.Errorf("renamed path = %q, want 'physics/entropy.md'", renameResp.Path)
	}

	// Delete note
	if err := env.syncSvc.DeleteNote(ctx, vaultID, "physics/entropy.md"); err != nil {
		t.Fatalf("DeleteNote: %v", err)
	}
}
