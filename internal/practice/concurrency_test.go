package practice_test

import (
	"sync"
	"testing"

	"github.com/aleemkin/reka/internal/practice"
	"github.com/aleemkin/reka/internal/testkit"
	testdb "github.com/aleemkin/reka/internal/testkit/storetest"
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
	testkit.RequireNoError(t, err)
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
	testkit.RequireNoError(t, err)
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
