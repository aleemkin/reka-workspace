package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/store"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/core/testkit"
)

func TestGORMPreservesZeroValuesAndExistingFlagColumns(t *testing.T) {
	database := testdb.Open(t)
	f := testkit.NewLearning(t, database).BuildQuestion()
	notes, concepts, vaults := f.Store.Notes(), f.Store.Concepts(), f.Store.Vaults()
	f.Note.Enrolled, f.Note.UpdatedAt = false, 0
	if err := notes.UpsertNote(f.Context, &f.Note); err != nil {
		t.Fatal(err)
	}
	note, err := notes.GetNoteByID(f.Context, f.Note.ID)
	if err != nil || note.Enrolled || note.UpdatedAt != 0 {
		t.Fatalf("zero note fields: %+v %v", note, err)
	}
	var flag, updated int64
	if err := database.Reader().QueryRow("SELECT enrolled,updated_at FROM notes WHERE id=$1", f.Note.ID).Scan(&flag, &updated); err != nil || flag != 0 || updated != 0 {
		t.Fatalf("existing BIGINT/millisecond columns: %d %d %v", flag, updated, err)
	}
	schedule, err := concepts.GetSchedule(f.Context, f.Concept.ID)
	if err != nil {
		t.Fatal(err)
	}
	schedule.Stability, schedule.Reps, schedule.ActiveMisconception = 8, 3, true
	if err := concepts.UpsertSchedule(f.Context, schedule); err != nil {
		t.Fatal(err)
	}
	schedule.Stability, schedule.Reps, schedule.Lapses, schedule.ActiveMisconception = 0, 0, 0, false
	schedule.LastReviewedAt = nil
	if err := concepts.UpsertSchedule(f.Context, schedule); err != nil {
		t.Fatal(err)
	}
	schedule, err = concepts.GetSchedule(f.Context, f.Concept.ID)
	if err != nil || schedule.Stability != 0 || schedule.Reps != 0 || schedule.ActiveMisconception || schedule.LastReviewedAt != nil {
		t.Fatalf("zero/nullable schedule fields: %+v %v", schedule, err)
	}
	settings, err := vaults.GetSettings(f.Context, f.Vault.ID)
	if err != nil {
		t.Fatal(err)
	}
	settings.AllowPracticeAhead, settings.DayStartHour, settings.NewConceptsPerDay = false, 0, 0
	if err := vaults.UpdateSettings(f.Context, settings); err != nil {
		t.Fatal(err)
	}
	settings, err = vaults.GetSettings(f.Context, f.Vault.ID)
	if err != nil || settings.AllowPracticeAhead || settings.DayStartHour != 0 || settings.NewConceptsPerDay != 0 {
		t.Fatalf("zero settings: %+v %v", settings, err)
	}
}

func TestGORMAndExplicitSQLShareOneTransactionConnection(t *testing.T) {
	database := testdb.Open(t)
	database.Writer().SetMaxOpenConns(1)
	st := store.New(database)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	rollback := errors.New("rollback both access paths")
	err := st.WriteTx(ctx, func(tx *store.Store) error {
		if err := tx.Vaults().UpsertVault(ctx, "one-connection", "Fixture", 0); err != nil {
			return err
		}
		if err := tx.Notes().UpsertNote(ctx, &knowledge.Note{ID: "note", VaultID: "one-connection", Path: "Test.md", Lifecycle: "active", KnowledgeState: "unseen", Importance: "core"}); err != nil {
			return err
		}
		if _, err := tx.Notes().GetNoteByID(ctx, "note"); err != nil {
			return err
		}
		var count int
		if err := tx.Tx().QueryRowContext(ctx, "SELECT count(*) FROM notes WHERE vault_id=?", "one-connection").Scan(&count); err != nil {
			return err
		}
		if count != 1 {
			return errors.New("explicit SQL cannot see ORM insert")
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	if note, err := st.Notes().GetNoteByID(ctx, "note"); err == nil || note != nil {
		t.Fatalf("ORM insert escaped rollback: %+v %v", note, err)
	}
	err = st.ReadTx(ctx, func(tx *store.Store) error { return tx.Vaults().UpsertVault(ctx, "read-only", "Fixture", 0) })
	if err == nil {
		t.Fatal("ORM write bypassed read-only transaction")
	}
}
