package httpapi_test

import (
	"testing"

	vaultdb "github.com/aleemkin/reka/internal/knowledge/vault/postgres"
	"github.com/aleemkin/reka/internal/testkit"
)

func TestLibraryPaginationExcludesRetiredConcepts(t *testing.T) {
	f := newHTTPFixture(t)
	f.json(t, "POST", "/api/v1/vaults", map[string]string{"vault_id": "library", "name": "Library"}, nil)
	for _, id := range []string{"a", "b", "c"} {
		graph := testkit.NewLearning(t, f.repositories.DB()).InVault("library")
		graph.Concept.ID = id
		graph.Concept.Key = id
		graph.ConceptVersion.Anchors = `[{"quote":"source evidence"}]`
		graph.Note.Path = "folder/" + id + ".md"
		if id == "c" {
			graph.Concept.Status = "retired"
		}
		graph.BuildConcept()
	}
	for _, page := range []struct{ cursor, id, next string }{{"", "a", "a"}, {"a", "b", ""}, {"b", "", ""}} {
		var body struct {
			Concepts []vaultdb.LibraryConcept `json:"concepts"`
			Next     string                   `json:"next_cursor"`
		}
		path := "/api/v1/vaults/library/concepts?limit=1&cursor=" + page.cursor
		f.json(t, "GET", path, nil, &body)
		if body.Next != page.next {
			t.Fatalf("pagination cursor: %+v", body)
		}
		if page.id == "" {
			if len(body.Concepts) != 0 {
				t.Fatal("retired or repeated concept returned")
			}
			continue
		}
		if len(body.Concepts) != 1 || body.Concepts[0].ID != page.id || body.Concepts[0].SourceRevisionID == "" || body.Concepts[0].Schedule.Stability != 1 {
			t.Fatalf("concept metadata: %+v", body)
		}
	}

}
