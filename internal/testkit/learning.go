package testkit

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/auth/identity"
	auth "github.com/aleemkin/reka/internal/auth/postgres"
	learningdb "github.com/aleemkin/reka/internal/knowledge/learning/postgres"
	knowledge "github.com/aleemkin/reka/internal/knowledge/notes/postgres"
	vaultdb "github.com/aleemkin/reka/internal/knowledge/vault/postgres"
	"github.com/aleemkin/reka/internal/model"
	store "github.com/aleemkin/reka/internal/persistence"
	"github.com/aleemkin/reka/internal/platform/postgres/db"
	practicerepo "github.com/aleemkin/reka/internal/practice/postgres"
)

type Learning struct {
	inExistingVault bool
	t               testing.TB
	Store           *store.Store
	Context         context.Context
	User            auth.User
	Vault           vaultdb.Vault
	Settings        vaultdb.VaultSettings
	Note            knowledge.Note
	Revision        knowledge.NoteRevision
	Concept         learningdb.Concept
	ConceptVersion  learningdb.ConceptVersion
	Schedule        practicerepo.ConceptSchedule
	Question        learningdb.Question
	QuestionVersion learningdb.QuestionVersion
	Attempt         practicerepo.Attempt
}

func NewLearning(t testing.TB, database db.Database) *Learning {
	t.Helper()
	now := time.Now().UnixMilli()
	prefix := model.NewULIDGen().NewID()
	id := func(kind string) string { return prefix + "_" + kind }
	transcript := "Mitochondria produce ATP through cellular respiration."
	speech := `{"speech_ms":2500}`
	fixture := &Learning{
		t: t, Store: store.New(database),
		User: auth.User{
			ID: id("owner"), GoogleID: id("google"), Email: id("owner") + "@example.test",
			CreatedAt: now, UpdatedAt: now,
		},
		Vault: vaultdb.Vault{ID: id("vault"), Name: "Biology", CreatedAt: now},
		Settings: vaultdb.VaultSettings{
			DesiredRetention: .9, RelearnDelayMin: 10, MaxIntervalDays: 365, AllowPracticeAhead: true,
			DayStartHour: 4, Timezone: "UTC", Language: "en", DefaultFeedbackMode: "deferred", FsrsVersion: "fsrs6", Extra: "{}",
		},
		Note: knowledge.Note{
			ID: id("note"), Path: id("note") + ".md", Title: "Cell Biology",
			Lifecycle: "active", Enrolled: true, KnowledgeState: "unseen", Importance: "core",
			LastSeenAt: now, UpdatedAt: now,
		},
		Revision: knowledge.NoteRevision{
			ID: id("revision"), RawHash: id("raw"), SemanticHash: id("semantic"),
			Content: []byte("# Cells\n\n" + transcript), WordCount: 9,
			ObservedAt: now, ExtractionState: "pending",
		},
		Concept: learningdb.Concept{
			ID: id("concept"), Key: "mitochondria", Status: "active", CreatedAt: now, UpdatedAt: now,
		},
		ConceptVersion: learningdb.ConceptVersion{
			ID: id("concept_version"), Version: 1, Title: "Mitochondria",
			Statement: transcript, Kind: "mechanism", Importance: "core",
			KeyTerms: `[{"term":"ATP"}]`, Anchors: "[]", ChangeKind: "initial", CreatedAt: now,
		},
		Schedule: practicerepo.ConceptSchedule{
			Stability: 1, Difficulty: 5, DueAt: now - 1000, State: "new", UpdatedAt: now,
		},
		Question: learningdb.Question{ID: id("question"), QType: "explain", Status: "active", CreatedAt: now},
		QuestionVersion: learningdb.QuestionVersion{
			ID: id("question_version"), Version: 1, CreatedAt: now,
			QuestionText: "How do mitochondria produce energy?", ExpectedAnswer: transcript,
			Rubric: `[{"id":"r1","text":"ATP production","weight":2,"required":true,"concept_key":"mitochondria"},{"id":"r2","text":"Cellular respiration","weight":1,"required":false,"concept_key":"mitochondria"}]`,
		},
		Attempt: practicerepo.Attempt{
			ID: id("attempt"), InputMode: "voice", FeedbackMode: "deferred", PipelineState: "transcribed",
			Transcript: &transcript, SpeechMeta: &speech, Rev: 1, CreatedAt: now,
		},
	}
	fixture.Context = identity.WithPrincipal(context.Background(), identity.Principal{UserID: fixture.User.ID})
	return fixture
}

func (f *Learning) InVault(vaultID string) *Learning {
	f.t.Helper()
	vault, err := f.Store.Vaults().GetVault(f.Context, vaultID)
	RequireNoError(f.t, err)
	if vault == nil {
		f.t.Fatalf("fixture vault %q does not exist", vaultID)
	}
	f.Vault = *vault
	f.User.ID = vault.UserID
	f.Context = identity.WithPrincipal(context.Background(), identity.Principal{UserID: vault.UserID})
	f.inExistingVault = true
	return f
}

func (f *Learning) BuildUser() *Learning {
	f.t.Helper()
	RequireNoError(f.t, f.Store.Auth().CreateUser(f.Context, &f.User))
	f.Context = identity.WithPrincipal(context.Background(), identity.Principal{UserID: f.User.ID})
	return f
}

func (f *Learning) BuildVault() *Learning {
	f.t.Helper()
	if f.inExistingVault {
		return f
	}
	f.BuildUser()
	RequireNoError(f.t, f.Store.Vaults().UpsertVaultWithUser(f.Context, f.Vault.ID, f.User.ID, f.Vault.Name, f.Vault.CreatedAt))
	f.Settings.VaultID = f.Vault.ID
	RequireNoError(f.t, f.Store.Vaults().UpdateSettings(f.Context, &f.Settings))
	f.inExistingVault = true
	return f
}

func (f *Learning) BuildNote() *Learning {
	f.t.Helper()
	f.BuildVault()
	f.Note.VaultID = f.Vault.ID
	f.Revision.NoteID = f.Note.ID
	f.Note.CurrentRevisionID = nil
	RequireNoError(f.t, f.Store.Notes().UpsertNote(f.Context, &f.Note))
	RequireNoError(f.t, f.Store.Notes().InsertRevision(f.Context, &f.Revision))
	RequireNoError(f.t, f.Store.Notes().UpdateNoteCurrentRevision(f.Context, f.Note.ID, f.Revision.ID, f.Note.UpdatedAt))
	f.Note.CurrentRevisionID = &f.Revision.ID
	return f
}

func (f *Learning) BuildConcept() *Learning {
	f.t.Helper()
	f.BuildNote()
	f.Concept.NoteID = f.Note.ID
	f.Concept.CurrentVersionID = f.ConceptVersion.ID
	f.ConceptVersion.ConceptID = f.Concept.ID
	f.ConceptVersion.SourceRevisionID = f.Revision.ID
	f.Schedule.ConceptID = f.Concept.ID
	RequireNoError(f.t, f.Store.Concepts().InsertConcept(f.Context, &f.Concept))
	RequireNoError(f.t, f.Store.Concepts().InsertConceptVersion(f.Context, &f.ConceptVersion))
	RequireNoError(f.t, f.Store.Schedules().UpsertSchedule(f.Context, &f.Schedule))
	return f
}

func (f *Learning) BuildQuestion() *Learning {
	f.t.Helper()
	f.BuildConcept()
	f.Question.VaultID = f.Vault.ID
	f.Question.PrimaryConceptID = f.Concept.ID
	f.QuestionVersion.QuestionID = f.Question.ID
	versions, err := json.Marshal([]string{f.ConceptVersion.ID})
	RequireNoError(f.t, err)
	f.QuestionVersion.ConceptVersionIDs = string(versions)
	RequireNoError(f.t, f.Store.Questions().InsertQuestion(f.Context, &f.Question))
	RequireNoError(f.t, f.Store.Questions().InsertQuestionVersion(f.Context, &f.QuestionVersion))
	RequireNoError(f.t, f.Store.Questions().LinkQuestionConcept(f.Context, f.QuestionVersion.ID, f.Concept.ID, f.ConceptVersion.ID))
	return f
}

func (f *Learning) BuildAttempt() *Learning {
	f.t.Helper()
	f.BuildQuestion()
	f.Attempt.VaultID = f.Vault.ID
	f.Attempt.NoteID = f.Note.ID
	f.Attempt.ConceptID = f.Concept.ID
	f.Attempt.QuestionVersionID = f.QuestionVersion.ID
	RequireNoError(f.t, f.Store.Attempts().InsertAttempt(f.Context, &f.Attempt))
	return f
}
