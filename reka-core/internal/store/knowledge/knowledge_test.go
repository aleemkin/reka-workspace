// Package knowledge_test tests vault and note storage repositories.
package knowledge_test

import (
	"context"
	"testing"

	"github.com/aleemkin/reka-core/internal/store/auth"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func setupTestDB(t *testing.T) db.Database {
	t.Helper()
	database := testdb.Open(t)
	return database
}

func TestVaultAndSettingsRepo(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()
	vaultRepo := knowledge.NewVaultRepo(db)

	now := int64(1700000000000)
	if err := vaultRepo.UpsertVault(ctx, "vault_1", "Test Vault", now); err != nil {
		t.Fatalf("UpsertVault: %v", err)
	}

	v, err := vaultRepo.GetVault(ctx, "vault_1")
	if err != nil {
		t.Fatalf("GetVault: %v", err)
	}
	if v.Name != "Test Vault" || v.CreatedAt != now {
		t.Fatalf("unexpected vault data: %+v", v)
	}

	settings := &knowledge.VaultSettings{
		VaultID:             "vault_1",
		DesiredRetention:    0.85,
		NewConceptsPerDay:   15,
		NewEveryNReviews:    4,
		ConceptCooldownMin:  20,
		RelearnDelayMin:     15,
		MaxIntervalDays:     180,
		AllowPracticeAhead:  true,
		DayStartHour:        4,
		Timezone:            "UTC",
		Language:            "en",
		DefaultFeedbackMode: "immediate",
		FsrsVersion:         "fsrs6",
		FsrsParams:          "[0.4, 0.9]",
		Extra:               "{}",
	}
	if err := vaultRepo.UpdateSettings(ctx, settings); err != nil {
		t.Fatalf("UpdateSettings: %v", err)
	}

	gotSettings, err := vaultRepo.GetSettings(ctx, "vault_1")
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	if gotSettings.DesiredRetention != 0.85 || !gotSettings.AllowPracticeAhead {
		t.Fatalf("unexpected settings data: %+v", gotSettings)
	}

	// Test user-scoped vault creation and listing
	authRepo := auth.NewAuthRepo(db)
	_, err = authRepo.UpsertGoogleUser(ctx, "u_test", "sub_1", "test@reka.local", "Test User", "", now)
	if err != nil {
		t.Fatalf("UpsertGoogleUser: %v", err)
	}

	if err := vaultRepo.UpsertVaultWithUser(ctx, "vault_u1", "u_test", "User Vault 1", now+10); err != nil {
		t.Fatalf("UpsertVaultWithUser: %v", err)
	}

	userVaults, err := vaultRepo.ListVaultsByUserID(ctx, "u_test")
	if err != nil || len(userVaults) != 1 {
		t.Fatalf("ListVaultsByUserID: %v (len=%d)", err, len(userVaults))
	}
	if userVaults[0].ID != "vault_u1" || userVaults[0].UserID != "u_test" {
		t.Fatalf("unexpected user vault: %+v", userVaults[0])
	}

	// Claim orphan vault_1
	if err := vaultRepo.AssignLegacyVaults(ctx, "u_test", []string{"vault_1"}); err != nil {
		t.Fatalf("ClaimOrphanVaults: %v", err)
	}

	userVaults, err = vaultRepo.ListVaultsByUserID(ctx, "u_test")
	if err != nil || len(userVaults) != 2 {
		t.Fatalf("expected 2 vaults after claiming orphan, got %d (err=%v)", len(userVaults), err)
	}
}

func TestNoteAndRevisionRepo(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()
	vaultRepo := knowledge.NewVaultRepo(db)
	noteRepo := knowledge.NewNoteRepo(db)

	now := int64(1700000000000)
	_ = vaultRepo.UpsertVault(ctx, "vault_1", "Vault 1", now)

	note := &knowledge.Note{
		ID:             "note_1",
		VaultID:        "vault_1",
		Path:           "Physics/Thermodynamics.md",
		Title:          "Thermodynamics",
		Lifecycle:      "active",
		Enrolled:       true,
		KnowledgeState: "unseen",
		Importance:     "core",
		LastSeenAt:     now,
		UpdatedAt:      now,
	}
	if err := noteRepo.UpsertNote(ctx, note); err != nil {
		t.Fatalf("UpsertNote: %v", err)
	}

	rev := &knowledge.NoteRevision{
		ID:              "rev_1",
		NoteID:          "note_1",
		RawHash:         "raw123",
		SemanticHash:    "sem123",
		WordCount:       250,
		Minhash:         []byte{1, 2, 3, 4},
		Sections:        "[]",
		ClientMtime:     now,
		ObservedAt:      now,
		ExtractionState: "pending",
	}
	if err := noteRepo.InsertRevision(ctx, rev); err != nil {
		t.Fatalf("InsertRevision: %v", err)
	}

	if err := noteRepo.UpdateNoteCurrentRevision(ctx, "note_1", "rev_1", now); err != nil {
		t.Fatalf("UpdateNoteCurrentRevision: %v", err)
	}

	gotNote, err := noteRepo.GetNoteByID(ctx, "note_1")
	if err != nil {
		t.Fatalf("GetNoteByID: %v", err)
	}
	if gotNote.Title != "Thermodynamics" || *gotNote.CurrentRevisionID != "rev_1" {
		t.Fatalf("unexpected note: %+v", gotNote)
	}

	latestRev, err := noteRepo.GetLatestRevision(ctx, "note_1")
	if err != nil {
		t.Fatalf("GetLatestRevision: %v", err)
	}
	if latestRev.RawHash != "raw123" {
		t.Fatalf("unexpected revision: %+v", latestRev)
	}
}
