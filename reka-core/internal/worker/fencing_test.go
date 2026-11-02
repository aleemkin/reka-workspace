package worker_test

import (
	"context"
	"database/sql"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/aleemkin/reka-contracts/learning"
	"github.com/aleemkin/reka-core/internal/domain/model"
	"github.com/aleemkin/reka-core/internal/jobs"
	"github.com/aleemkin/reka-core/internal/llm"
	"github.com/aleemkin/reka-core/internal/store"
	"github.com/aleemkin/reka-core/internal/store/auth"
	"github.com/aleemkin/reka-core/internal/store/cognitive"
	"github.com/aleemkin/reka-core/internal/store/curriculum"
	"github.com/aleemkin/reka-core/internal/store/db"
	"github.com/aleemkin/reka-core/internal/store/knowledge"
	"github.com/aleemkin/reka-core/internal/store/practice"
	"github.com/aleemkin/reka-core/internal/store/system"
	"github.com/aleemkin/reka-core/internal/store/testdb"
	"github.com/aleemkin/reka-core/internal/worker"
)

type gatedProvider struct {
	provider llm.LLMProvider
	entered  chan struct{}
	release  chan struct{}
	once     sync.Once
}

func (p *gatedProvider) gate(ctx context.Context) error {
	p.once.Do(func() { close(p.entered) })
	select {
	case <-p.release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (p *gatedProvider) ExtractConcepts(ctx context.Context, model, title string, sections []learning.SectionInput, existing []learning.ExistingConceptRef) (*learning.ExtractionResponse, error) {
	if err := p.gate(ctx); err != nil {
		return nil, err
	}
	return p.provider.ExtractConcepts(ctx, model, title, sections, existing)
}
func (p *gatedProvider) GenerateQuestion(ctx context.Context, model, kind string, primary learning.ConceptContext, related []learning.ConceptContext) (*learning.QuestionResponse, error) {
	if err := p.gate(ctx); err != nil {
		return nil, err
	}
	return p.provider.GenerateQuestion(ctx, model, kind, primary, related)
}
func (p *gatedProvider) JudgeAttempt(ctx context.Context, model string, input learning.JudgeInput) (*learning.JudgeResponse, error) {
	if err := p.gate(ctx); err != nil {
		return nil, err
	}
	return p.provider.JudgeAttempt(ctx, model, input)
}
func newWorkerFixture(t *testing.T) (store.Store, *llm.FakeProvider) {
	t.Helper()
	st := store.New(testdb.Open(t))
	ctx := context.Background()
	now := time.Now().UnixMilli()
	if err := st.Auth().CreateUser(ctx, &auth.User{ID: "owner", GoogleID: "sub-owner", Email: "owner@example.com", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.Vaults().UpsertVaultWithUser(ctx, "vault", "owner", "Vault", now); err != nil {
		t.Fatal(err)
	}
	if err := st.Notes().UpsertNote(ctx, &knowledge.Note{ID: "note", VaultID: "vault", Path: "note.md", Title: "Mitochondria", Lifecycle: "active", Enrolled: true, KnowledgeState: "unseen", Importance: "core", LastSeenAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.Concepts().InsertConcept(ctx, &cognitive.Concept{ID: "concept", NoteID: "note", Key: "mitochondria", Status: "active", CurrentVersionID: "version", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.Concepts().InsertConceptVersion(ctx, &cognitive.ConceptVersion{ID: "version", ConceptID: "concept", Version: 1, Title: "Mitochondria", Statement: "Mitochondria generate ATP chemical energy through cellular respiration.", Kind: "mechanism", Importance: "core", KeyTerms: `[{"term":"ATP"}]`, Anchors: `[]`, ChangeKind: "initial", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	fake := llm.NewFakeProvider()
	fake.SetResponse("generate_questions", []byte(`{"qtype":"explain","question_text":"Explain how mitochondria power cellular functions.","expected_answer":"Mitochondria generate ATP chemical energy through cellular respiration.","rubric":[{"id":"r1","text":"Mentions ATP generation","weight":2,"required":true,"concept_key":"mitochondria"},{"id":"r2","text":"Mentions cellular respiration","weight":1,"required":false,"concept_key":"mitochondria"}],"est_answer_seconds":30}`))
	return st, fake
}
func TestLostLeaseCannotCommitGeneratedQuestion(t *testing.T) {
	st, fake := newWorkerFixture(t)
	queue := jobs.NewJobQueue(st.Jobs())
	queue.SetModelProfiles(map[string]string{"balanced": "snapshot-model"})
	blocked := &gatedProvider{provider: fake, entered: make(chan struct{}), release: make(chan struct{})}
	svc := worker.NewService(worker.Config{Store: st, LLMProvider: blocked, ModelFast: "changed-startup-model", JobQueue: queue})
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	handled := make(chan error, 1)
	runner := jobs.NewRunner(queue)
	runner.RegisterHandler("generate_questions", func(ctx context.Context, payload []byte) error {
		err := svc.HandleGenerateQuestions(ctx, payload)
		handled <- err
		return err
	})
	if err := queue.Enqueue(ctx, "generate_questions", 1, map[string]string{"concept_id": "concept"}, "generation", 0); err != nil {
		t.Fatal(err)
	}
	runner.Start(ctx)
	defer runner.Stop(context.Background())
	select {
	case <-blocked.entered:
	case <-ctx.Done():
		t.Fatal("provider never started")
	}
	peer := testdb.Peer(t, st.DB())
	repo := system.NewJobRepo(peer)
	var replacement *system.Job
	err := peer.WriteTx(ctx, func(tx *sql.Tx) error {
		bound := db.Bind(tx)
		if _, err := bound.ExecContext(ctx, `UPDATE jobs SET lease_until=0 WHERE status='running'`); err != nil {
			return err
		}
		transactional := repo.WithTx(tx)
		now := time.Now()
		if _, err := transactional.ReclaimExpiredLeases(ctx, now.UnixMilli()); err != nil {
			return err
		}
		var err error
		replacement, err = transactional.Claim(ctx, system.ClaimOptions{WorkerID: "replacement-process", Now: now, Lease: time.Minute, Priority: 1})
		return err
	})
	if err != nil || replacement == nil {
		t.Fatalf("replacement claim: %+v %v", replacement, err)
	}
	close(blocked.release)
	select {
	case err := <-handled:
		if !errors.Is(err, system.ErrLeaseLost) {
			t.Fatalf("old worker did not reject stale lease: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("old worker did not finish")
	}
	var count int
	if err = st.DB().Reader().QueryRow("SELECT count(*) FROM questions").Scan(&count); err != nil || count != 0 {
		t.Fatalf("stale worker committed %d questions: %v", count, err)
	}
	for _, request := range fake.Requests() {
		if request.Model != "snapshot-model" || request.TenantID != "owner" || request.JobID != replacement.ID {
			t.Fatalf("routing/identity snapshot lost: %+v", request)
		}
	}
}

func TestEvaluationRejectsForeignQuestionBeforeProvider(t *testing.T) {
	st, fake := newWorkerFixture(t)
	ctx := context.Background()
	now := time.Now().UnixMilli()
	// The database intentionally has permissive denormalized question metadata;
	// application workers must verify that it matches the attempt's owned graph.
	if err := st.Questions().InsertQuestion(ctx, &curriculum.Question{ID: "question", VaultID: "foreign-vault", PrimaryConceptID: "concept", QType: "explain", Status: "active", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := st.Questions().InsertQuestionVersion(ctx, &curriculum.QuestionVersion{ID: "question-version", QuestionID: "question", Version: 1, QuestionText: "Explain ATP.", ExpectedAnswer: "ATP energy", Rubric: `[]`, ConceptVersionIDs: `["version"]`, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	transcript := "Mitochondria produce ATP energy."
	if err := st.Attempts().InsertAttempt(ctx, &practice.Attempt{ID: "attempt", VaultID: "vault", NoteID: "note", ConceptID: "concept", QuestionVersionID: "question-version", InputMode: "text", FeedbackMode: "deferred", PipelineState: string(model.PipeTranscribed), Transcript: &transcript, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	svc := worker.NewService(worker.Config{Store: st, LLMProvider: fake})
	if err := svc.HandleEvaluateAttempt(ctx, []byte(`{"attempt_id":"attempt"}`)); err == nil {
		t.Fatal("cross-vault question accepted")
	}
	if len(fake.Requests()) != 0 {
		t.Fatal("foreign question content sent to provider")
	}
}
