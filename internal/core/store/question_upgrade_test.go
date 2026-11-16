package store_test

import (
	"testing"

	"github.com/aleemkin/reka/internal/core/service/practice"
	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/core/testkit"
)

func TestQuestionLinkUpgradePreservesLegacyPractice(t *testing.T) {
	database := testdb.Open(t)
	f := testkit.NewLearning(t, database).BuildQuestion()
	// Simulate a version-4 writer that only populated concept_version_ids.
	if _, err := database.Writer().Exec(`DELETE FROM question_version_concepts; DELETE FROM reka_schema_migrations WHERE version=5`); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := database.Migrate(); err != nil {
			t.Fatal(err)
		}
	}
	var count int
	if err := database.Reader().QueryRow(`SELECT count(*) FROM question_version_concepts WHERE question_version_id=$1 AND concept_id=$2 AND concept_version_id=$3`, f.QuestionVersion.ID, f.Concept.ID, f.ConceptVersion.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("legacy link count %d: %v", count, err)
	}
	item, err := practice.NewService(f.Store).GetNextItem(f.Context, f.Vault.ID)
	if err != nil || item.Done || item.QuestionVersionID != f.QuestionVersion.ID {
		t.Fatalf("upgraded question unavailable: %+v %v", item, err)
	}
}

func TestCandidatesAndAcquisitionRequireTheSameVersionLink(t *testing.T) {
	database := testdb.Open(t)
	f := testkit.NewLearning(t, database).BuildQuestion()
	if _, err := database.Writer().Exec(`DELETE FROM question_version_concepts`); err != nil {
		t.Fatal(err)
	}
	service := practice.NewService(f.Store)
	summary, err := service.GetSummary(f.Context, f.Vault.ID)
	if err != nil || summary.TotalAvailable != 0 {
		t.Fatalf("unlinked question counted: %+v %v", summary, err)
	}
	item, err := service.GetNextItem(f.Context, f.Vault.ID)
	if err != nil || !item.Done {
		t.Fatalf("unlinked question selected: %+v %v", item, err)
	}
}
