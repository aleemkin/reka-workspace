package practice_test

import (
	"errors"
	"github.com/aleemkin/reka/internal/core/service/practice"
	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/core/testkit"
	"sync"
	"testing"
	"time"
)

func TestAcquireResumesAcrossConcurrentCallsAndCooldown(t *testing.T) {
	database := testdb.Open(t)
	f := testkit.NewLearning(t, database).BuildQuestion()
	testkit.NewLearning(t, database).InVault(f.Vault.ID).BuildQuestion()
	svc := practice.NewService(f.Store)
	observed, err := svc.PendingItem(f.Context, f.Vault.ID)
	if err != nil || !observed.Done {
		t.Fatalf("observation created work: %+v %v", observed, err)
	}
	first, err := svc.GetNextItem(f.Context, f.Vault.ID)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q, err := svc.GetNextItem(f.Context, f.Vault.ID)
			if err != nil {
				t.Error(err)
				return
			}
			if q.AttemptID != first.AttemptID {
				t.Errorf("duplicate attempt %s", q.AttemptID)
			}
		}()
	}
	wg.Wait()
	if _, err = database.Writer().Exec("UPDATE attempts SET created_at=$1 WHERE id=$2", time.Now().Add(-time.Hour).UnixMilli(), first.AttemptID); err != nil {
		t.Fatal(err)
	}
	resumed, err := svc.GetNextItem(f.Context, f.Vault.ID)
	if err != nil || resumed.AttemptID != first.AttemptID {
		t.Fatalf("lost pending beyond cooldown: %+v %v", resumed, err)
	}
	var asked, reviews int
	if err = database.Reader().QueryRow("SELECT times_asked FROM question_versions WHERE id=$1", first.QuestionVersionID).Scan(&asked); err != nil || asked != 1 {
		t.Fatalf("delivery counted again: %d %v", asked, err)
	}
	if err = database.Reader().QueryRow("SELECT count(*) FROM review_log").Scan(&reviews); err != nil || reviews != 0 {
		t.Fatalf("unanswered review: %d %v", reviews, err)
	}
	conflict, err := svc.GetNextItem(f.Context, f.Vault.ID, "other-note")
	if err != nil || !conflict.ScopeConflict || conflict.AttemptID != first.AttemptID {
		t.Fatalf("scope: %+v %v", conflict, err)
	}
	if err = svc.Skip(f.Context, f.Vault.ID, first.AttemptID); err != nil {
		t.Fatal(err)
	}
	next, err := svc.GetNextItem(f.Context, f.Vault.ID)
	if err != nil || next.AttemptID == first.AttemptID || next.ConceptID == first.ConceptID {
		t.Fatalf("skip failed: %+v %v", next, err)
	}
	if err = svc.Skip(f.Context, f.Vault.ID, first.AttemptID); err != nil {
		t.Fatal(err)
	}
	again, err := svc.GetNextItem(f.Context, f.Vault.ID)
	if err != nil || again.AttemptID != next.AttemptID {
		t.Fatalf("replayed skip changed successor: %+v %v", again, err)
	}
}
func TestPendingSourceInvalidation(t *testing.T) {
	db := testdb.Open(t)
	f := testkit.NewLearning(t, db).BuildQuestion()
	svc := practice.NewService(f.Store)
	q, err := svc.GetNextItem(f.Context, f.Vault.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Writer().Exec("UPDATE notes SET lifecycle='archived' WHERE id=$1", f.Note.ID); err != nil {
		t.Fatal(err)
	}
	next, err := svc.GetNextItem(f.Context, f.Vault.ID)
	if err != nil || !next.Done {
		t.Fatalf("archived pending resumed: %+v %v", next, err)
	}
	a, err := f.Store.Attempts().GetAttemptByID(f.Context, q.AttemptID)
	if err != nil || a.PipelineState != "cancelled" {
		t.Fatalf("stale pending state: %+v %v", a, err)
	}
}

func TestInterruptedUploadRecoveryIsExplicitAndDelayed(t *testing.T) {
	db := testdb.Open(t)
	f := testkit.NewLearning(t, db).BuildQuestion()
	svc := practice.NewService(f.Store)
	q, err := svc.GetNextItem(f.Context, f.Vault.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.Writer().Exec("UPDATE attempts SET upload_owner='interrupted',upload_until=$2 WHERE id=$1", q.AttemptID, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err = svc.Skip(f.Context, f.Vault.ID, q.AttemptID); !errors.Is(err, practice.ErrBusy) {
		t.Fatal("live upload skipped", err)
	}
	if err = svc.RecoverUpload(f.Context, f.Vault.ID, q.AttemptID); !errors.Is(err, practice.ErrBusy) {
		t.Fatal("early recovery allowed", err)
	}
	if _, err = db.Writer().Exec("UPDATE attempts SET upload_until=$2 WHERE id=$1", q.AttemptID, time.Now().Add(-11*time.Minute).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err = svc.RecoverUpload(f.Context, f.Vault.ID, q.AttemptID); err != nil {
		t.Fatal(err)
	}
	resumed, err := svc.GetNextItem(f.Context, f.Vault.ID)
	if err != nil || resumed.AttemptID != q.AttemptID || resumed.Uploading {
		t.Fatalf("recovery lost pending question: %+v %v", resumed, err)
	}
}
