// Package extract_test tests concept extraction prompt generation, self-repair, and validation.
package extract_test

import (
	"context"
	"strings"
	"testing"

	taskmodels "github.com/aleemkin/reka-contracts/learning"
	"github.com/aleemkin/reka-inference/internal/tasks/extract"
	llm "github.com/aleemkin/reka-inference/internal/tasks/runtime"
)

func TestExtractConcepts(t *testing.T) {
	fake := llm.NewFakeProvider()
	ctx := context.Background()

	rawValid := `{
		"concepts": [
			{
				"match_key": null,
				"key": "mitochondria-energy",
				"title": "Mitochondria Energy Production",
				"statement": "Mitochondria generate ATP chemical energy through cellular respiration.",
				"kind": "mechanism",
				"importance": "core",
				"key_terms": [{"term": "ATP", "aliases": ["adenosine triphosphate"]}],
				"anchors": [{"heading_path": ["Cell Biology"], "quote": "cellular respiration"}]
			}
		],
		"retired_keys": [],
		"skipped_reason": null
	}`
	fake.SetResponse("extract_note", []byte(rawValid))

	sections := []taskmodels.SectionInput{
		{
			HeadingPath: []string{"Cell Biology"},
			Content:     "In cell biology, mitochondria generate ATP through cellular respiration.",
		},
	}

	resp, err := extract.Run(ctx, fake, "model-fast", "Cell Biology", sections, nil)
	if err != nil {
		t.Fatalf("ExtractConcepts: %v", err)
	}

	if len(resp.Concepts) != 1 {
		t.Fatalf("expected 1 concept, got %d", len(resp.Concepts))
	}
	if resp.Concepts[0].Key != "mitochondria-energy" {
		t.Errorf("concept key = %q, want mitochondria-energy", resp.Concepts[0].Key)
	}
}

func TestExtractConceptsRepairLoop(t *testing.T) {
	fake := llm.NewFakeProvider()
	ctx := context.Background()

	attempt := 0
	fake.SetDefaultFn(func(req llm.JSONRequest) ([]byte, error) {
		attempt++
		if attempt == 1 {
			// Violates validation: statement contains 'the above'
			return []byte(`{
				"concepts": [
					{
						"key": "bad-ref",
						"title": "Bad Reference",
						"statement": "As mentioned in the above section, this happens.",
						"kind": "mechanism",
						"importance": "core",
						"key_terms": [],
						"anchors": []
					}
				],
				"retired_keys": []
			}`), nil
		}
		// Second attempt succeeds
		if !strings.Contains(req.User, "Semantic validation errors") && !strings.Contains(req.User, "semantic validation errors") {
			t.Errorf("expected repair prompt to include validation error, got: %s", req.User)
		}
		return []byte(`{
			"concepts": [
				{
					"key": "good-ref",
					"title": "Good Reference",
					"statement": "Proper self-contained statement without relative references.",
					"kind": "mechanism",
					"importance": "core",
					"key_terms": [],
					"anchors": []
				}
			],
			"retired_keys": []
		}`), nil
	})

	sections := []taskmodels.SectionInput{
		{
			HeadingPath: []string{"Intro"},
			Content:     "Some intro content.",
		},
	}

	resp, err := extract.Run(ctx, fake, "model-fast", "Intro", sections, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(resp.Concepts) != 1 || resp.Concepts[0].Key != "good-ref" {
		t.Fatalf("expected repaired concept, got: %+v", resp.Concepts)
	}
	if attempt != 2 {
		t.Errorf("expected 2 attempts, got %d", attempt)
	}
}
