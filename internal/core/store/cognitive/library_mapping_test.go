package cognitive_test

import (
	"encoding/json"
	"github.com/aleemkin/reka/internal/core/store/testdb"
	"github.com/aleemkin/reka/internal/core/testkit"
	"testing"
)

func TestLibraryJSONAndMissingSchedule(t *testing.T) {
	database := testdb.Open(t)
	f := testkit.NewLearning(t, database).BuildQuestion()
	if _, err := database.Writer().Exec("DELETE FROM concept_schedule WHERE concept_id=$1", f.Concept.ID); err != nil {
		t.Fatal(err)
	}
	rows, _, err := f.Store.Concepts().ListLibraryConcepts(f.Context, f.Vault.ID, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("library rows: %+v", rows)
	}
	row := rows[0]
	if !json.Valid(row.KeyTerms) || !json.Valid(row.Anchors) || string(row.KeyTerms) != f.ConceptVersion.KeyTerms || string(row.Anchors) != f.ConceptVersion.Anchors {
		t.Fatalf("JSON metadata changed: %+v", row)
	}
	if row.Schedule.State != "new" || row.Schedule.Stability != 0 || row.Schedule.ActiveMisconception || row.Schedule.LastReviewedAt != nil || row.Schedule.ConceptID != f.Concept.ID {
		t.Fatalf("missing schedule defaults: %+v", row.Schedule)
	}
}
