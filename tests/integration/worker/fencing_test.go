package worker_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	learningservice "github.com/aleemkin/reka/internal/knowledge/learning"
	learning "github.com/aleemkin/reka/internal/knowledge/learning/content"
	learningdb "github.com/aleemkin/reka/internal/knowledge/learning/postgres"
	"github.com/aleemkin/reka/internal/model"
	store "github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/platform/jobs"
	system "github.com/aleemkin/reka/internal/platform/jobs/postgres"
	"github.com/aleemkin/reka/internal/practice"
	practicerepo "github.com/aleemkin/reka/internal/practice/postgres"
	"github.com/aleemkin/reka/internal/testkit"
	"github.com/aleemkin/reka/internal/testkit/fakes"
	testdb "github.com/aleemkin/reka/internal/testkit/storetest"
)

type gatedProvider struct {
	provider learningservice.QuestionGenerator
	entered  chan struct{}
	release  chan struct{}
	once     sync.Once
}

func (p *gatedProvider) GenerateQuestion(ctx context.Context, kind string, primary learning.ConceptContext, related []learning.ConceptContext) (*learning.QuestionResponse, error) {
	p.once.Do(func() { close(p.entered) })
	select {
	case <-p.release:
		return p.provider.GenerateQuestion(ctx, kind, primary, related)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
func newWorkerFixture(t *testing.T) (*store.Store, *fakes.FakeProvider) {
	t.Helper()
	fixture := testkit.NewLearning(t, testdb.Open(t))
	fixture.User.ID, fixture.User.GoogleID = "owner", "sub-owner"
	fixture.Vault.ID, fixture.Note.ID = "vault", "note"
	fixture.Concept.ID, fixture.ConceptVersion.ID = "concept", "version"
	fixture.BuildConcept()
	st := fixture.Store
	return st, fakes.NewPracticeProvider()
}
func TestLostLeaseCannotCommitGeneratedQuestion(t *testing.T) {
	st, fake := newWorkerFixture(t)
	queue := st.NewJobQueue()
	blocked := &gatedProvider{provider: fake, entered: make(chan struct{}), release: make(chan struct{})}
	svc := learningservice.NewQuestionWorker(st, blocked, nil, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	handled := make(chan error, 1)
	runner := jobs.NewRunner(queue)
	runner.RegisterHandler("generate_questions", func(ctx context.Context, payload []byte) error {
		err := svc.HandleGenerateQuestions(ctx, payload)
		handled <- err
		return err
	})
	testkit.RequireNoError(t, queue.EnqueueTx(ctx, queue.Repo, "generate_questions", 1, map[string]string{"concept_id": "concept"}, "generation", 0))

	runner.Start(ctx)
	defer runner.Stop(context.Background())
	select {
	case <-blocked.entered:
	case <-ctx.Done():
		t.Fatal("provider never started")
	}
	peer := testdb.Peer(t, st.DB())
	var id string
	err := peer.Writer().QueryRowContext(ctx, `UPDATE river_job SET metadata=metadata||jsonb_build_object('reka_claim','replacement')
		WHERE state='running' RETURNING id::text`).Scan(&id)
	testkit.RequireNoError(t, err)
	close(blocked.release)
	select {
	case err := <-handled:
		if !errors.Is(err, system.ErrClaimLost) {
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
		if request.TenantID != "owner" || request.JobID != id {
			t.Fatalf("routing/identity snapshot lost: %+v", request)
		}
	}
}

func TestEvaluationRejectsForeignQuestionBeforeProvider(t *testing.T) {
	st, fake := newWorkerFixture(t)
	ctx := context.Background()
	now := time.Now().UnixMilli()
	testkit.RequireNoError(t, st.Questions().InsertQuestion(ctx, &learningdb.Question{ID: "question", VaultID: "foreign-vault", PrimaryConceptID: "concept", QType: "explain", Status: "active", CreatedAt: now}))
	testkit.RequireNoError(t, st.Questions().InsertQuestionVersion(ctx, &learningdb.QuestionVersion{ID: "question-version", QuestionID: "question", Version: 1, QuestionText: "Explain ATP.", ExpectedAnswer: "ATP energy", Rubric: `[]`, ConceptVersionIDs: `["version"]`, CreatedAt: now}))
	transcript := "Mitochondria produce ATP energy."
	testkit.RequireNoError(t, st.Attempts().InsertAttempt(ctx, &practicerepo.Attempt{ID: "attempt", VaultID: "vault", NoteID: "note", ConceptID: "concept", QuestionVersionID: "question-version", InputMode: "text", FeedbackMode: "deferred", PipelineState: string(model.PipeTranscribed), Transcript: &transcript, CreatedAt: now}))
	svc := practice.NewWorkers(st, fake, nil, nil, nil)
	if err := svc.HandleEvaluateAttempt(ctx, []byte(`{"attempt_id":"attempt"}`)); err == nil {
		t.Fatal("cross-vault question accepted")
	}
	if len(fake.Requests()) != 0 {
		t.Fatal("foreign question content sent to provider")
	}
}
