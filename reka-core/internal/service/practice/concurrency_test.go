// Package practice_test tests concurrent and continuous practice questioning workflows.
package practice_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/aleemkin/reka-core/internal/identity"
	"github.com/aleemkin/reka-core/internal/service/practice"
	"github.com/aleemkin/reka-core/internal/service/vault"
	storeAuth "github.com/aleemkin/reka-core/internal/store/auth"
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	storedb "github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	storepractice "github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func setupConcurrencyTestDB(t *testing.T) storedb.Database {
	t.Helper()

	db := testdb.Open(t)
	return db
}

func TestContinuousQuestioningAndVaultLock(t *testing.T) {
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{UserID: "concurrency-owner"})
	db := setupConcurrencyTestDB(t)
	if err := storeAuth.NewAuthRepo(db).CreateUser(ctx, &storeAuth.User{ID: "concurrency-owner", GoogleID: "concurrency-owner", Email: "concurrency@local"}); err != nil {
		t.Fatal(err)
	}

	vr := knowledge.NewVaultRepo(db)
	cr := knowledge.NewNoteRepo(db)
	conR := cognitive.NewConceptRepo(db)
	qr := curriculum.NewQuestionRepo(db)
	pr := storepractice.NewPracticeRepo(db)
	ar := storepractice.NewAttemptRepo(db)
	rr := storepractice.NewReviewLogRepo(db)
	vl := vault.NewLockManager()

	nowMS := time.Now().UnixMilli()
	vaultID := "v_concurrent"
	if err := vr.UpsertVaultWithUser(ctx, vaultID, "concurrency-owner", "Concurrent Vault", nowMS); err != nil {
		t.Fatal(err)
	}

	// Seed 3 concepts with active questions
	for i := 1; i <= 3; i++ {
		noteID := fmt.Sprintf("note_%d", i)
		conceptID := fmt.Sprintf("concept_%d", i)
		qID := fmt.Sprintf("q_%d", i)
		qvID := fmt.Sprintf("qv_%d", i)

		_ = cr.UpsertNote(ctx, &knowledge.Note{
			ID: noteID, VaultID: vaultID, Path: fmt.Sprintf("note_%d.md", i), Title: fmt.Sprintf("Note %d", i),
			Lifecycle: "active", Enrolled: true, KnowledgeState: "unseen", Importance: "core",
			LastSeenAt: nowMS, UpdatedAt: nowMS,
		})
		_ = conR.InsertConcept(ctx, &cognitive.Concept{
			ID: conceptID, NoteID: noteID, Key: fmt.Sprintf("key_%d", i), CurrentVersionID: fmt.Sprintf("cv_%d", i),
			Position: 0, Status: "active", CreatedAt: nowMS, UpdatedAt: nowMS,
		})
		_ = conR.InsertConceptVersion(ctx, &cognitive.ConceptVersion{
			ID: fmt.Sprintf("cv_%d", i), ConceptID: conceptID, Version: 1, Title: fmt.Sprintf("Concept %d", i),
			Statement: "Fact", Kind: "definition", Importance: "core", KeyTerms: `[]`, Anchors: `[]`,
			ChangeKind: "initial", SourceRevisionID: "rev1", CreatedAt: nowMS,
		})
		_ = conR.UpsertSchedule(ctx, &cognitive.ConceptSchedule{
			ConceptID: conceptID, Stability: 1.0, Difficulty: 5.0, DueAt: nowMS - int64(1000*i),
			State: "new", Reps: 0, UpdatedAt: nowMS,
		})
		_ = qr.InsertQuestion(ctx, &curriculum.Question{
			ID: qID, VaultID: vaultID, PrimaryConceptID: conceptID, QType: "explain", Status: "active", CreatedAt: nowMS,
		})
		_ = qr.InsertQuestionVersion(ctx, &curriculum.QuestionVersion{
			ID: qvID, QuestionID: qID, Version: 1, QuestionText: fmt.Sprintf("Question %d", i), Rubric: "[]", CreatedAt: nowMS,
		})
	}

	svc := practice.NewService(pr, qr, ar, vr, rr, vl)

	// 1. Client asks questions continuously without responding
	q1, err := svc.GetNextItem(ctx, vaultID)
	if err != nil || q1.Done {
		t.Fatalf("fetching q1 failed: %v", err)
	}
	if q1.Limits.TotalAvailable != 3 {
		t.Fatalf("expected 3 total available on q1, got %+v", q1.Limits)
	}

	q2, err := svc.GetNextItem(ctx, vaultID)
	if err != nil || q2.Done {
		t.Fatalf("fetching q2 failed: %v", err)
	}
	if q2.Limits.TotalAvailable != 2 || q2.Limits.CooldownCount != 1 {
		t.Fatalf("expected 2 total available and 1 in cooldown on q2, got %+v", q2.Limits)
	}

	q3, err := svc.GetNextItem(ctx, vaultID)
	if err != nil || q3.Done {
		t.Fatalf("fetching q3 failed: %v", err)
	}
	if q3.Limits.TotalAvailable != 1 || q3.Limits.CooldownCount != 2 {
		t.Fatalf("expected 1 total available and 2 in cooldown on q3, got %+v", q3.Limits)
	}

	// Verify all 3 questions are distinct concepts and distinct attempt IDs
	if q1.ConceptID == q2.ConceptID || q2.ConceptID == q3.ConceptID || q1.ConceptID == q3.ConceptID {
		t.Fatalf("expected 3 distinct concepts, got %s, %s, %s", q1.ConceptID, q2.ConceptID, q3.ConceptID)
	}
	if q1.AttemptID == q2.AttemptID || q2.AttemptID == q3.AttemptID {
		t.Fatalf("expected distinct attempt IDs, got %s, %s", q1.AttemptID, q2.AttemptID)
	}

	// 4th call should return Done because all 3 concepts are served and under cooldown
	q4, err := svc.GetNextItem(ctx, vaultID)
	if err != nil || !q4.Done {
		t.Fatalf("expected queue exhausted (done=true), got done=%v", q4.Done)
	}
	if q4.Limits.TotalAvailable != 0 || q4.Limits.CooldownCount != 3 {
		t.Fatalf("expected 0 total available and 3 in cooldown on q4, got %+v", q4.Limits)
	}

	// 2. Test concurrent calls to VaultLockManager for the same vault
	var wg sync.WaitGroup
	var lockOrder []int
	var orderMu sync.Mutex

	for i := 0; i < 5; i++ {
		wg.Add(1)
		idx := i
		go func() {
			defer wg.Done()
			unlock := vl.Lock(vaultID)
			defer unlock()

			orderMu.Lock()
			lockOrder = append(lockOrder, idx)
			orderMu.Unlock()
			time.Sleep(5 * time.Millisecond)
		}()
	}
	wg.Wait()

	if len(lockOrder) != 5 {
		t.Fatalf("expected 5 serial lock acquisitions, got %d", len(lockOrder))
	}
}
