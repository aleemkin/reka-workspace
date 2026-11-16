package practice_test

import (
	"database/sql"
	"github.com/aleemkin/reka/internal/core/service/practice"
	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/core/testkit"
	"os"
	"testing"
)

func TestForwardMigrationRetainsNewestValidPendingAndEnforcesUniqueness(t *testing.T) {
	db := testdb.Open(t)
	f := testkit.NewLearning(t, db).BuildQuestion()
	q, err := practice.NewService(f.Store).GetNextItem(f.Context, f.Vault.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Writer().Exec("DROP INDEX attempts_pending_vault"); err != nil {
		t.Fatal(err)
	}
	first, err := f.Store.Attempts().GetAttemptByID(f.Context, q.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	second := *first
	second.ID = "newest-valid"
	second.CreatedAt++
	if err = f.Store.Attempts().InsertAttempt(f.Context, &second); err != nil {
		t.Fatal(err)
	}
	stale := testkit.NewLearning(t, db).InVault(f.Vault.ID)
	stale.Attempt.PipelineState = "awaiting_input"
	stale.Attempt.CreatedAt = second.CreatedAt + 1
	stale.BuildAttempt()
	if _, err = db.Writer().Exec("UPDATE notes SET lifecycle='archived' WHERE id=$1", stale.Note.ID); err != nil {
		t.Fatal(err)
	}
	// Exercise migration 3 itself; later migrations remain installed.
	if _, err = db.Writer().Exec(`ALTER TABLE attempts DROP COLUMN resolved_at,DROP COLUMN upload_digest,DROP COLUMN upload_owner,DROP COLUMN upload_until`); err != nil {
		t.Fatal(err)
	}
	script, err := os.ReadFile("../../../store/postgres/migrations/0003_practice_pending.sql")
	if err != nil {
		t.Fatal(err)
	}
	if err = db.WriteTx(f.Context, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(f.Context, string(script))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{first.ID: "cancelled", second.ID: "awaiting_input", stale.Attempt.ID: "cancelled"} {
		a, err := f.Store.Attempts().GetAttemptByID(f.Context, id)
		if err != nil || a.PipelineState != want {
			t.Fatalf("migration %s: %+v %v", id, a, err)
		}
	}
	duplicate := second
	duplicate.ID = "duplicate-after-migration"
	if err = f.Store.Attempts().InsertAttempt(f.Context, &duplicate); err == nil {
		t.Fatal("pending uniqueness lost")
	}
	var reviews int
	if err = db.Reader().QueryRow("SELECT count(*) FROM review_log").Scan(&reviews); err != nil || reviews != 0 {
		t.Fatalf("migration graded unanswered work: %d %v", reviews, err)
	}
}
