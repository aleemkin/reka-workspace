package extract_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/inference/tasks/extract"
	"github.com/aleemkin/reka/internal/inference/testkit"
)

// This checks that every corpus format reaches extraction intact. Semantic quality
// must be evaluated with the real model using docs/EXTRACTION_QUALITY.md.
func TestSubjectCorpusPreservesOriginalContent(t *testing.T) {
	raw, err := os.ReadFile("testdata/quality.json")
	if err != nil {
		t.Fatal(err)
	}
	var corpus []struct {
		Subject, Title, Plain, Markdown string
		Coverage, Forbidden             []string
	}
	if err := json.Unmarshal(raw, &corpus); err != nil {
		t.Fatal(err)
	}
	for _, sample := range corpus {
		for _, format := range []struct{ name, content string }{{"text", sample.Plain}, {"Markdown", sample.Markdown}} {
			t.Run(sample.Subject+"/"+format.name, func(t *testing.T) {
				if len(sample.Coverage) == 0 || len(sample.Forbidden) == 0 {
					t.Fatal("quality review criteria missing")
				}
				// A known valid response checks transport and validation, not model quality.
				quote := strings.SplitN(sample.Plain, ".", 2)[0] + "."
				result := learning.ExtractionResponse{Concepts: []learning.ExtractedConcept{{Key: "example", Title: sample.Title, Statement: "An idea from the supplied document.", Kind: "fact", Importance: "core", Anchors: []learning.AnchorQuote{{Quote: quote}}}}}
				response, err := json.Marshal(result)
				if err != nil {
					t.Fatal(err)
				}
				provider := testkit.NewFakeProvider()
				provider.SetResponse("extract_note", response)
				if _, err := extract.Run(context.Background(), provider, "model", sample.Title, format.content, nil); err != nil {
					t.Fatal(err)
				}
				request := provider.Requests()[0]
				if !strings.Contains(request.User, "<note>\n"+format.content+"\n</note>") {
					t.Fatal("source was reconstructed or altered")
				}
			})
		}
	}
}
