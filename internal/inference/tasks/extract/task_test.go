package extract_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/aleemkin/reka/internal/contracts/learning"
	"github.com/aleemkin/reka/internal/inference/tasks/extract"
	"github.com/aleemkin/reka/internal/inference/testkit"
)

func TestExtractionValidationRepairs(t *testing.T) {
	source := "Cells produce ATP. Water freezes at zero degrees Celsius. " + strings.Repeat("界", 201)
	match := "energy"
	base := learning.ExtractedConcept{Key: "energy", Title: "Energy", Statement: "Cells produce ATP.", Kind: "fact", Importance: "core", MatchKey: &match, Anchors: []learning.AnchorQuote{{Quote: "Cells produce ATP."}}}
	for _, test := range []struct {
		name   string
		change func(*learning.ExtractionResponse)
	}{
		{"missing title", func(r *learning.ExtractionResponse) { r.Concepts[0].Title = "" }},
		{"missing key", func(r *learning.ExtractionResponse) { r.Concepts[0].Key = "" }},
		{"invalid kind", func(r *learning.ExtractionResponse) { r.Concepts[0].Kind = "invariant" }},
		{"invalid importance", func(r *learning.ExtractionResponse) { r.Concepts[0].Importance = "high" }},
		{"unknown match", func(r *learning.ExtractionResponse) { key := "invented"; r.Concepts[0].MatchKey = &key }},
		{"duplicate match", func(r *learning.ExtractionResponse) {
			next := r.Concepts[0]
			next.Key = "other"
			r.Concepts = append(r.Concepts, next)
		}},
		{"duplicate key", func(r *learning.ExtractionResponse) {
			next := r.Concepts[0]
			next.MatchKey = nil
			r.Concepts = append(r.Concepts, next)
		}},
		{"accidental empty response", func(r *learning.ExtractionResponse) { r.Concepts = nil }},
		{"skip with concepts", func(r *learning.ExtractionResponse) { reason := "personal"; r.SkippedReason = &reason }},
	} {
		t.Run(test.name, func(t *testing.T) {
			valid := learning.ExtractionResponse{Concepts: []learning.ExtractedConcept{base}}
			good, _ := json.Marshal(valid)
			// Decode a separate value so anchor mutations do not change the valid response.
			var broken learning.ExtractionResponse
			_ = json.Unmarshal(good, &broken)
			test.change(&broken)
			bad, _ := json.Marshal(broken)
			provider := testkit.NewFakeProvider()
			provider.SetResponse("extract_note", bad)
			refs := []learning.ExistingConceptRef{{Key: "energy"}}
			if _, err := extract.Run(context.Background(), provider, "model", "Science", source, refs); err == nil {
				t.Fatal("invalid extraction succeeded")
			}
			requests := provider.Requests()
			if len(requests) != 2 || !strings.Contains(requests[1].User, "validation errors") {
				t.Fatalf("repair contract: %+v", requests)
			}
		})
	}
}

func TestExtractionRejectsIncompleteJSONContracts(t *testing.T) {
	for _, raw := range []string{`null`, `[]`, `{}`, `{"concepts":[{"anchors":["plain string"]}]}`, `{"concepts":[],"skipped_reason":"personal"} {}`, `{"concepts":[],"skipped_reason":"personal","extra":true}`} {
		t.Run(raw, func(t *testing.T) {
			provider := testkit.NewFakeProvider()
			provider.SetResponse("extract_note", []byte(raw))
			if _, err := extract.Run(context.Background(), provider, "model", "Note", "Original content", nil); err == nil {
				t.Fatal("invalid output accepted")
			}
		})
	}
}

func TestExtractionAcceptsExplicitSkipAndUnicodeQuotes(t *testing.T) {
	for _, test := range []struct{ name, content, response string }{
		{"no learning material", "Buy milk", `{"concepts":[],"skipped_reason":"A shopping reminder with no learning material."}`},
		{"Unicode quote boundary", strings.Repeat("界", 200), `{"concepts":[{"key":"term","title":"Term","statement":"An attributed term.","kind":"definition","importance":"detail","anchors":[{"quote":"` + strings.Repeat("界", 200) + `"}]}]}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			provider := testkit.NewFakeProvider()
			provider.SetResponse("extract_note", []byte(test.response))
			if _, err := extract.Run(context.Background(), provider, "model", "Note", test.content, nil); err != nil {
				t.Fatal(err)
			}
			request := provider.Requests()[0]
			if request.MaxOutputTokens != extract.MaxOutputTokens || !strings.Contains(request.User, test.content) {
				t.Fatal("content or extraction output allowance changed")
			}
		})
	}
}

func TestExtractionRejectsOversizedInputBeforeProvider(t *testing.T) {
	provider := testkit.NewFakeProvider()
	if _, err := extract.Run(context.Background(), provider, "model", "Note", strings.Repeat("x", learning.MaxContentBytes+1), nil); err == nil {
		t.Fatal("oversized document accepted")
	}
	if len(provider.Requests()) != 0 {
		t.Fatal("oversized document reached provider")
	}
}

func TestTextExtractionDoesNotGateOnAnchorRules(t *testing.T) {
	for _, test := range []struct {
		name    string
		anchors []learning.AnchorQuote
	}{
		{"no anchors", nil},
		{"long excerpt", []learning.AnchorQuote{{Quote: strings.Repeat("界", 500)}}},
		{"plain text from Markdown", []learning.AnchorQuote{{Quote: "Cells produce ATP."}}},
		{"empty optional quote", []learning.AnchorQuote{{Quote: ""}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			result := learning.ExtractionResponse{Concepts: []learning.ExtractedConcept{{Key: "energy", Title: "Energy", Statement: "Cells produce ATP.", Kind: "fact", Importance: "core", Anchors: test.anchors}}}
			raw, err := json.Marshal(result)
			if err != nil {
				t.Fatal(err)
			}
			upstream := testkit.NewFakeProvider()
			upstream.SetResponse("extract_note", raw)
			out, err := extract.Run(context.Background(), upstream, "model", "Biology", "Cells produce **ATP**.", nil)
			if err != nil {
				t.Fatal(err)
			}
			if len(upstream.Requests()) != 1 || len(out.Concepts) != 1 || len(out.Concepts[0].Anchors) != len(test.anchors) {
				t.Fatal("anchor rules caused a repair or changed output")
			}
			if len(test.anchors) > 0 && out.Concepts[0].Anchors[0].Quote != test.anchors[0].Quote {
				t.Fatal("optional context was rewritten")
			}
		})
	}
}
