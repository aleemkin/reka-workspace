package sync_test

import (
	"context"
	"testing"

	noterules "github.com/aleemkin/reka/internal/core/domain/notes"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/notes"
)

func TestManifestOmittedEnrollmentPreservesPracticePreferences(t *testing.T) {
	env := setupSyncTestEnv(t)
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "sync-owner"})
	if err := env.vaultSvc.UpsertVaultWithUser(ctx, "owned", "sync-owner", "Study"); err != nil {
		t.Fatal(err)
	}
	enrolled := true
	content := "An existing enrolled note."
	uploads, err := env.syncSvc.UploadNotes(ctx, "owned", []notes.NoteUploadItem{{Path: "Recall.md", Content: content, Mtime: 1, Enrolled: &enrolled}})
	if err != nil || len(uploads) != 1 || uploads[0].Status != "created" {
		t.Fatalf("upload: %+v %v", uploads, err)
	}
	option := func(value bool) *bool { return &value }
	for _, scenario := range []struct {
		name    string
		value   *bool
		want    bool
		changed int
	}{
		{"omission preserves enrollment", nil, true, 0},
		{"explicit opt out", option(false), false, 1},
		{"omission preserves opt out", nil, false, 0},
		{"explicit enrollment", option(true), true, 1},
		{"repeated enrollment is unchanged", option(true), true, 0},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			response, err := env.syncSvc.SyncManifest(ctx, "owned", notes.ManifestRequest{Notes: []notes.ManifestNote{{Path: "Recall.md", RawHash: noterules.RawHash(content), Mtime: 1, Enrolled: scenario.value}}})
			if err != nil {
				t.Fatal(err)
			}
			note, err := env.syncSvc.AuthorizeNote(ctx, uploads[0].NoteID)
			if err != nil || note.Enrolled != scenario.want || !response.PreservesEnrollment || len(response.EnrollmentChanged) != scenario.changed || response.Unchanged != 1 {
				t.Fatalf("preference preservation: note=%+v response=%+v err=%v", note, response, err)
			}
		})
	}
}
