// Package practice_test tests practice candidates, attempts, evaluations, and review logs.
package practice_test

import (
	"context"
	"testing"

	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/testdb"
)

func setupTestDB(t *testing.T) db.Database {
	t.Helper()
	database := testdb.Open(t)
	return database
}

func TestQuestionPracticeAndAttemptRepo(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()

	_ = knowledge.NewVaultRepo(db).UpsertVault(ctx, "v1", "V1", 1000)
	_ = knowledge.NewNoteRepo(db).UpsertNote(ctx, &knowledge.Note{
		ID: "c1", VaultID: "v1", Path: "P.md", Title: "P",
		Lifecycle: "active", Enrolled: true, KnowledgeState: "unseen", Importance: "core",
		LastSeenAt: 1000, UpdatedAt: 1000,
	})
	_ = cognitive.NewConceptRepo(db).UpsertConcept(ctx, &cognitive.Concept{
		ID: "cp1", NoteID: "c1", Key: "k1", Status: "active",
		Position: 1, CreatedAt: 1000, UpdatedAt: 1000,
	})

	qRepo := curriculum.NewQuestionRepo(db)
	q := &curriculum.Question{
		ID: "q1", VaultID: "v1", PrimaryConceptID: "cp1",
		QType: "explain", Status: "active", CreatedAt: 1000,
	}
	if err := qRepo.InsertQuestion(ctx, q); err != nil {
		t.Fatalf("InsertQuestion: %v", err)
	}

	qv := &curriculum.QuestionVersion{
		ID: "qv1", QuestionID: "q1", Version: 1,
		QuestionText: "What is entropy?", ExpectedAnswer: "Disorder",
		Rubric: "[]", ConceptVersionIDs: `["cv1"]`, TimesAsked: 0, CreatedAt: 1000,
	}
	if err := qRepo.InsertQuestionVersion(ctx, qv); err != nil {
		t.Fatalf("InsertQuestionVersion: %v", err)
	}

	attRepo := practice.NewAttemptRepo(db)
	att := &practice.Attempt{
		ID: "att1", VaultID: "v1", ConceptID: "cp1",
		QuestionVersionID: "qv1", NoteID: "c1", InputMode: "voice",
		FeedbackMode: "immediate", PipelineState: "awaiting_input",
		Rev: 1, Takes: 0, CreatedAt: 1000,
	}
	if err := attRepo.InsertAttempt(ctx, att); err != nil {
		t.Fatalf("InsertAttempt: %v", err)
	}

	gotAtt, err := attRepo.GetAttemptByID(ctx, "att1")
	if err != nil {
		t.Fatalf("GetAttemptByID: %v", err)
	}
	if gotAtt == nil || gotAtt.ConceptID != "cp1" {
		t.Fatalf("unexpected attempt: %+v", gotAtt)
	}

	if err := attRepo.UpdateAttemptState(ctx, "att1", "transcribing", nil); err != nil {
		t.Fatalf("UpdateAttemptState: %v", err)
	}
	gotAtt, _ = attRepo.GetAttemptByID(ctx, "att1")
	if gotAtt.PipelineState != "transcribing" || gotAtt.Rev != 2 {
		t.Fatalf("unexpected attempt state: %+v", gotAtt)
	}

	takePath := "/tmp/audio.wav"
	dur := 1500
	if err := attRepo.AddTake(ctx, &practice.AttemptTake{
		AttemptID: "att1", TakeNo: 1, AudioPath: &takePath, DurationMS: &dur, CreatedAt: 1000,
	}); err != nil {
		t.Fatalf("AddTake: %v", err)
	}

	takes, err := attRepo.GetTakesByAttemptID(ctx, "att1")
	if err != nil || len(takes) != 1 {
		t.Fatalf("expected 1 take: %v", err)
	}

	if err := attRepo.SaveConfidenceRecord(ctx, &practice.ConfidenceRecord{
		AttemptID: "att1", Value: 3, Phase: "before", RecordedAt: 1000,
	}); err != nil {
		t.Fatalf("SaveConfidenceRecord: %v", err)
	}
	cr, err := attRepo.GetConfidenceRecord(ctx, "att1")
	if err != nil || cr == nil || cr.Value != 3 {
		t.Fatalf("unexpected confidence record: %+v", cr)
	}
}

func TestEvaluationAndReviewLogRepo(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()

	_ = knowledge.NewVaultRepo(db).UpsertVault(ctx, "v1", "V1", 1000)
	_ = knowledge.NewNoteRepo(db).UpsertNote(ctx, &knowledge.Note{
		ID: "c1", VaultID: "v1", Path: "P.md", Title: "P",
		Lifecycle: "active", Enrolled: true, KnowledgeState: "unseen", Importance: "core",
		LastSeenAt: 1000, UpdatedAt: 1000,
	})
	_ = cognitive.NewConceptRepo(db).UpsertConcept(ctx, &cognitive.Concept{
		ID: "cp1", NoteID: "c1", Key: "k1", Status: "active",
		Position: 1, CreatedAt: 1000, UpdatedAt: 1000,
	})
	_ = curriculum.NewQuestionRepo(db).InsertQuestion(ctx, &curriculum.Question{
		ID: "q1", VaultID: "v1", PrimaryConceptID: "cp1",
		QType: "explain", Status: "active", CreatedAt: 1000,
	})
	_ = curriculum.NewQuestionRepo(db).InsertQuestionVersion(ctx, &curriculum.QuestionVersion{
		ID: "qv1", QuestionID: "q1", Version: 1,
		QuestionText: "Q", ExpectedAnswer: "A", Rubric: "[]",
		ConceptVersionIDs: `["cv1"]`, TimesAsked: 0, CreatedAt: 1000,
	})
	_ = practice.NewAttemptRepo(db).InsertAttempt(ctx, &practice.Attempt{
		ID: "att1", VaultID: "v1", ConceptID: "cp1", QuestionVersionID: "qv1", NoteID: "c1",
		InputMode: "voice", FeedbackMode: "immediate", PipelineState: "evaluated", Rev: 1, Takes: 1, CreatedAt: 1000,
	})

	evalRepo := practice.NewEvaluationRepo(db)
	rlRepo := practice.NewReviewLogRepo(db)

	ev := &practice.Evaluation{
		ID: "ev1", AttemptID: "att1", Version: 1, IsCurrent: true,
		Overall: "correct", Coverage: 1.0, Rating: 3, RatingSource: "policy",
		ContradictionKind: "none", MisconceptionTags: "[]", Explanation: "Good",
		Detail: "[]", NeedsReview: false, CreatedAt: 1000,
	}
	if err := evalRepo.InsertEvaluation(ctx, ev); err != nil {
		t.Fatalf("InsertEvaluation: %v", err)
	}

	gotEv, err := evalRepo.GetCurrentEvaluationByAttemptID(ctx, "att1")
	if err != nil || gotEv == nil {
		t.Fatalf("GetCurrentEvaluationByAttemptID: %v", err)
	}
	if gotEv.Rating != 3 {
		t.Fatalf("unexpected evaluation rating: %d", gotEv.Rating)
	}

	rl := &practice.ReviewLog{
		ID: "rl1", ConceptID: "cp1", AttemptID: strPtr("att1"),
		Rating: 3, Source: "attempt", ReviewedAt: 1000, ElapsedDays: 1.0,
		StateBefore: "learning", StabilityBefore: 2.0, DifficultyBefore: 5.0,
		StabilityAfter: 5.0, DifficultyAfter: 4.8, IntervalDays: 5.0,
		ParamsVersion: "fsrs6",
	}
	if err := rlRepo.InsertReviewLog(ctx, rl); err != nil {
		t.Fatalf("InsertReviewLog: %v", err)
	}

	activeRL, err := rlRepo.GetActiveReviewLogByAttemptID(ctx, "att1")
	if err != nil || activeRL == nil {
		t.Fatalf("GetActiveReviewLogByAttemptID: %v", err)
	}
	if activeRL.Rating != 3 {
		t.Fatalf("unexpected active review log: %+v", activeRL)
	}

	voided, err := rlRepo.VoidReviewLogByAttemptID(ctx, "att1", 2000)
	if err != nil || voided == nil || voided.VoidedAt == nil || *voided.VoidedAt != 2000 {
		t.Fatalf("failed to void review log: %v", err)
	}
}

func TestPracticeCandidateCooldownAndReviewCount(t *testing.T) {
	db := setupTestDB(t)
	ctx := context.Background()

	_ = knowledge.NewVaultRepo(db).UpsertVault(ctx, "v1", "V1", 1000)
	_ = knowledge.NewNoteRepo(db).UpsertNote(ctx, &knowledge.Note{
		ID: "c1", VaultID: "v1", Path: "P.md", Title: "P",
		Lifecycle: "active", Enrolled: true, KnowledgeState: "unseen", Importance: "core",
		LastSeenAt: 1000, UpdatedAt: 1000,
	})
	_ = cognitive.NewConceptRepo(db).UpsertConcept(ctx, &cognitive.Concept{
		ID: "cp1", NoteID: "c1", Key: "k1", Status: "active",
		CurrentVersionID: "cv1", Position: 1, CreatedAt: 1000, UpdatedAt: 1000,
	})
	_ = cognitive.NewConceptRepo(db).InsertConceptVersion(ctx, &cognitive.ConceptVersion{
		ID: "cv1", ConceptID: "cp1", Version: 1, Title: "Concept 1",
		Statement: "Atomic fact", Kind: "definition", Importance: "core",
		KeyTerms: "[]", Anchors: "[]", ChangeKind: "initial", SourceRevisionID: "rev1", CreatedAt: 1000,
	})
	_ = cognitive.NewConceptRepo(db).UpsertSchedule(ctx, &cognitive.ConceptSchedule{
		ConceptID: "cp1", Stability: 1.0, Difficulty: 5.0, DueAt: 1500,
		State: "new", Reps: 0, UpdatedAt: 1000,
	})

	pr := practice.NewPracticeRepo(db)
	rr := practice.NewReviewLogRepo(db)

	candidates, err := pr.LoadCandidates(ctx, practice.CandidateFilter{
		VaultID:    "v1",
		NowMS:      2000,
		CooldownMS: 500,
	})
	if err != nil {
		t.Fatalf("LoadCandidates failed: %v", err)
	}
	if len(candidates) != 1 {
		t.Fatalf("expected 1 candidate, got %d", len(candidates))
	}
	if candidates[0].InCooldown {
		t.Fatal("expected candidate not to be in cooldown initially")
	}

	count, err := rr.CountReviewsSince(ctx, "v1", 500)
	if err != nil || count != 0 {
		t.Fatalf("expected 0 reviews, got %d", count)
	}
}

func strPtr(s string) *string {
	return &s
}
