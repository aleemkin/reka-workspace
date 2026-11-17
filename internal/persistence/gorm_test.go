package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	knowledge "github.com/aleemkin/reka/internal/knowledge/notes/postgres"
	store "github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/testkit"
	testdb "github.com/aleemkin/reka/internal/testkit/storetest"
)

func TestGORMPreservesZeroValuesAndExistingFlagColumns(t *testing.T) {
	database := testdb.Open(t)
	f := testkit.NewLearning(t, database).BuildNote()
	notes := f.Store.Notes()
	f.Note.Enrolled, f.Note.UpdatedAt = false, 0
	testkit.RequireNoError(t, notes.UpsertNote(f.Context, &f.Note))
	note, err := notes.GetNoteByID(f.Context, f.Note.ID)
	if err != nil || note.Enrolled || note.UpdatedAt != 0 {
		t.Fatalf("zero note fields: %+v %v", note, err)
	}
	var flag, updated int64
	if err := database.Reader().QueryRow("SELECT enrolled,updated_at FROM notes WHERE id=$1", f.Note.ID).Scan(&flag, &updated); err != nil || flag != 0 || updated != 0 {
		t.Fatalf("existing BIGINT/millisecond columns: %d %d %v", flag, updated, err)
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
