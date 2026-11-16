// Package testkit builds persisted learning scenarios for integration tests.
// It owns setup only: tests invoke real services and make their own assertions.
package testkit

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/domain/model"
	"github.com/aleemkin/reka/internal/core/domain/notes"
	"github.com/aleemkin/reka/internal/core/identity"
	"github.com/aleemkin/reka/internal/core/store"
	"github.com/aleemkin/reka/internal/core/store/auth"
	"github.com/aleemkin/reka/internal/core/store/cognitive"
	"github.com/aleemkin/reka/internal/core/store/curriculum"
	"github.com/aleemkin/reka/internal/core/store/db"
	"github.com/aleemkin/reka/internal/core/store/knowledge"
	"github.com/aleemkin/reka/internal/core/store/practice"
)

// Learning keeps the full graph visible so scenarios can override relevant fields
// before persistence. IDs are unique, allowing several graphs in the same schema.
type Learning struct {
	reuseNote       bool
	t               testing.TB
	Store           *store.Store
	Context         context.Context
	User            auth.User
	Vault           knowledge.Vault
	Settings        knowledge.VaultSettings
	Note            knowledge.Note
	Revision        knowledge.NoteRevision
	Concept         cognitive.Concept
	ConceptVersion  cognitive.ConceptVersion
	Schedule        cognitive.ConceptSchedule
	Question        curriculum.Question
	QuestionVersion curriculum.QuestionVersion
	Attempt         practice.Attempt
}

// NewLearning prepares defaults without writing rows. Use BuildUser, BuildVault, BuildNote, BuildConcept,
// BuildQuestion or BuildAttempt to persist only the ancestors a scenario needs.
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
			ID:        id("owner"),
			GoogleID:  id("google"),
			Email:     id("owner") + "@example.test",
			CreatedAt: now,
			UpdatedAt: now,
		},
		Vault: knowledge.Vault{
			ID:        id("vault"),
			Name:      "Biology",
			CreatedAt: now,
		},
		Settings: knowledge.VaultSettings{
			DesiredRetention:    0.9,
			RelearnDelayMin:     10,
			MaxIntervalDays:     365,
			AllowPracticeAhead:  true,
			DayStartHour:        4,
			Timezone:            "UTC",
			Language:            "en",
			DefaultFeedbackMode: "deferred",
			FsrsVersion:         "fsrs6",
			Extra:               "{}",
		},
		Note: knowledge.Note{
			ID:             id("note"),
			Path:           id("note") + ".md",
			Title:          "Cell Biology",
			Lifecycle:      "active",
			Enrolled:       true,
			KnowledgeState: "unseen",
			Importance:     "core",
			LastSeenAt:     now,
			UpdatedAt:      now,
		},
		Revision: knowledge.NoteRevision{
			ID:              id("revision"),
			RawHash:         id("raw"),
			SemanticHash:    id("semantic"),
			Minhash:         notes.MinHash(transcript),
			Content:         []byte("# Cells\n\nMitochondria produce ATP through cellular respiration."),
			WordCount:       9,
			ClientMtime:     now,
			ObservedAt:      now,
			ExtractionState: "pending",
		},
		Concept: cognitive.Concept{
			ID:        id("concept"),
			Key:       "mitochondria",
			Status:    "active",
			CreatedAt: now,
			UpdatedAt: now,
		},
		ConceptVersion: cognitive.ConceptVersion{
			ID:         id("concept_version"),
			Version:    1,
			Title:      "Mitochondria",
			Statement:  transcript,
			Kind:       "mechanism",
			Importance: "core",
			KeyTerms:   `[{"term":"ATP"}]`,
			Anchors:    "[]",
			ChangeKind: "initial",
			CreatedAt:  now,
		},
		Schedule: cognitive.ConceptSchedule{
			Stability:  1,
			Difficulty: 5,
			DueAt:      now - 1000,
			State:      "new",
			UpdatedAt:  now,
		},
		Question: curriculum.Question{
			ID:        id("question"),
			QType:     "explain",
			Status:    "active",
			CreatedAt: now,
		},
		QuestionVersion: curriculum.QuestionVersion{
			ID:             id("question_version"),
			Version:        1,
			QuestionText:   "How do mitochondria produce energy?",
			ExpectedAnswer: transcript,
			Rubric:         `[{"id":"r1","text":"ATP production","weight":2,"required":true,"concept_key":"mitochondria"},{"id":"r2","text":"Cellular respiration","weight":1,"required":false,"concept_key":"mitochondria"}]`,
			CreatedAt:      now,
		},
		Attempt: practice.Attempt{
			ID:            id("attempt"),
			InputMode:     "voice",
			FeedbackMode:  "deferred",
			PipelineState: "transcribed",
			Transcript:    &transcript,
			SpeechMeta:    &speech,
			Rev:           1,
			CreatedAt:     now,
		},
	}
	fixture.Context = identity.WithPrincipal(context.Background(), identity.Principal{UserID: fixture.User.ID})
	return fixture
}

// InVault reuses an existing owned vault and its settings (without resetting them).
func (f *Learning) InVault(vaultID string) *Learning {
	f.t.Helper()
	vault, err := f.Store.Vaults().GetVault(f.Context, vaultID)
	f.must(err)
	if vault == nil {
		f.t.Fatalf("fixture vault %q does not exist", vaultID)
	}
	f.Vault = *vault
	f.User.ID = vault.UserID
	f.Context = identity.WithPrincipal(context.Background(), identity.Principal{UserID: vault.UserID})
	settings, err := f.Store.Vaults().GetSettings(f.Context, vaultID)
	f.must(err)
	if settings == nil {
		f.t.Fatal("fixture vault has no settings")
	}
	f.Settings = *settings
	return f
}

// OnNote reuses a synchronized note without replacing its content or revision.
func (f *Learning) OnNote(noteID string) *Learning {
	f.t.Helper()
	note, err := f.Store.Notes().GetNoteByID(f.Context, noteID)
	f.must(err)
	if note == nil {
		f.t.Fatalf("fixture note %q does not exist", noteID)
	}
	f.InVault(note.VaultID)
	f.Note = *note
	revision, err := f.Store.Notes().GetLatestRevision(f.Context, noteID)
	f.must(err)
	if revision == nil {
		f.t.Fatal("fixture note has no revision")
	}
	f.Revision = *revision
	f.reuseNote = true
	return f
}

// BuildUser persists an owner without creating learning content.
func (f *Learning) BuildUser() *Learning {
	f.t.Helper()
	f.must(f.Store.Auth().CreateUser(f.Context, &f.User))
	f.Context = identity.WithPrincipal(context.Background(), identity.Principal{UserID: f.User.ID})
	return f
}

// BuildVault persists an empty vault, or reuses one selected with InVault.
func (f *Learning) BuildVault() *Learning {
	f.t.Helper()
	existing, err := f.Store.Vaults().GetVault(f.Context, f.Vault.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		f.must(err)
	}
	if existing == nil {
		f.BuildUser()
		f.must(f.Store.Vaults().UpsertVaultWithUser(f.Context, f.Vault.ID, f.User.ID, f.Vault.Name, f.Vault.CreatedAt))
		f.Settings.VaultID = f.Vault.ID
		f.must(f.Store.Vaults().UpdateSettings(f.Context, &f.Settings))
	} else {
		f.must(err)
		f.InVault(f.Vault.ID)
	}
	return f
}

func (f *Learning) BuildNote() *Learning {
	f.t.Helper()
	if f.reuseNote {
		return f
	}
	f.BuildVault()
	f.Note.VaultID = f.Vault.ID
	f.Revision.NoteID = f.Note.ID
	f.Note.CurrentRevisionID = nil
	f.must(f.Store.Notes().UpsertNote(f.Context, &f.Note))
	f.must(f.Store.Notes().InsertRevision(f.Context, &f.Revision))
	f.must(f.Store.Notes().UpdateNoteCurrentRevision(f.Context, f.Note.ID, f.Revision.ID, f.Note.UpdatedAt))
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
	f.must(f.Store.Concepts().InsertConcept(f.Context, &f.Concept))
	f.must(f.Store.Concepts().InsertConceptVersion(f.Context, &f.ConceptVersion))
	f.must(f.Store.Concepts().UpsertSchedule(f.Context, &f.Schedule))
	return f
}

func (f *Learning) BuildQuestion() *Learning {
	f.t.Helper()
	f.BuildConcept()
	f.Question.VaultID = f.Vault.ID
	f.Question.PrimaryConceptID = f.Concept.ID
	f.QuestionVersion.QuestionID = f.Question.ID
	versions, err := json.Marshal([]string{f.ConceptVersion.ID})
	f.must(err)
	f.QuestionVersion.ConceptVersionIDs = string(versions)
	f.must(f.Store.Questions().InsertQuestion(f.Context, &f.Question))
	f.must(f.Store.Questions().InsertQuestionVersion(f.Context, &f.QuestionVersion))
	f.must(f.Store.Questions().LinkQuestionConcept(f.Context, f.QuestionVersion.ID, f.Concept.ID, f.ConceptVersion.ID))
	return f
}

func (f *Learning) BuildAttempt() *Learning {
	f.t.Helper()
	f.BuildQuestion()
	f.Attempt.VaultID = f.Vault.ID
	f.Attempt.NoteID = f.Note.ID
	f.Attempt.ConceptID = f.Concept.ID
	f.Attempt.QuestionVersionID = f.QuestionVersion.ID
	f.must(f.Store.Attempts().InsertAttempt(f.Context, &f.Attempt))
	return f
}

func (f *Learning) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}
