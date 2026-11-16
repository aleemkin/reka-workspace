package learning_test

import (
	"reflect"
	"testing"

	"github.com/aleemkin/reka/internal/contracts/learning"
)

func TestWireRoundtrips(t *testing.T) {
	matchKey := "k1"
	concept := learning.ExtractedConcept{
		MatchKey:   &matchKey,
		Key:        "photosynthesis",
		Title:      "Photosynthesis",
		Statement:  "Plants convert sunlight into chemical energy.",
		Kind:       "mechanism",
		Importance: "core",
		KeyTerms: []learning.KeyTerm{
			{Term: "chloroplast", Aliases: []string{"plastid"}},
		},
		Anchors: []learning.AnchorQuote{
			{Quote: "Plants use sunlight to make food."},
		},
	}
	pbConcept := learning.ToProtoExtractedConcept(concept)
	rtConcept := learning.FromProtoExtractedConcept(pbConcept)
	if !reflect.DeepEqual(concept, rtConcept) {
		t.Fatalf("ExtractedConcept roundtrip mismatch: got %+v, want %+v", rtConcept, concept)
	}

	qResp := learning.QuestionResponse{
		Model:          "test-model",
		QType:          "explain",
		QuestionText:   "How does photosynthesis operate?",
		ExpectedAnswer: "Sunlight is converted into glucose.",
		Rubric: []learning.RubricPoint{
			{ID: "r1", Text: "Mechanism: sunlight conversion", Weight: 3, Required: true, ConceptKey: "photosynthesis"},
		},
		EstAnswerSeconds: 30,
	}
	pbQResp := learning.ToProtoQuestionResponse(qResp)
	rtQResp := learning.FromProtoQuestionResponse(pbQResp)
	if !reflect.DeepEqual(qResp, rtQResp) {
		t.Fatalf("QuestionResponse roundtrip mismatch: got %+v, want %+v", rtQResp, qResp)
	}

	jResp := learning.JudgeResponse{
		Model: "judge-model",
		Points: []learning.PointVerdict{
			{ID: "r1", Verdict: "hit", Evidence: "sunlight to glucose", Note: "clear explanation"},
		},
		Contradictions: []learning.Contradiction{
			{Kind: "source", RubricID: "r1", Quote: "plants don't use sun", Explanation: "contradicts fact"},
		},
		BeyondSource:      []string{"mentions ATP"},
		MisconceptionTags: []string{"chlorophyll-color"},
		JudgeConfidence:   0.95,
		FeedbackSpoken:    "Good job explaining the core mechanism.",
		NoAnswer:          false,
	}
	pbJResp := learning.ToProtoJudgeResponse(jResp)
	rtJResp := learning.FromProtoJudgeResponse(pbJResp)
	if !reflect.DeepEqual(jResp, rtJResp) {
		t.Fatalf("JudgeResponse roundtrip mismatch: got %+v, want %+v", rtJResp, jResp)
	}
}

func TestWireNilSafety(t *testing.T) {
	if !reflect.DeepEqual(learning.FromProtoKeyTerm(nil), learning.KeyTerm{}) {
		t.Fatal("expected empty KeyTerm on nil")
	}
	if !reflect.DeepEqual(learning.FromProtoAnchorQuote(nil), learning.AnchorQuote{}) {
		t.Fatal("expected empty AnchorQuote on nil")
	}
	if !reflect.DeepEqual(learning.FromProtoExtractedConcept(nil), learning.ExtractedConcept{}) {
		t.Fatal("expected empty ExtractedConcept on nil")
	}
	if !reflect.DeepEqual(learning.FromProtoQuestionResponse(nil), learning.QuestionResponse{}) {
		t.Fatal("expected empty QuestionResponse on nil")
	}
	if !reflect.DeepEqual(learning.FromProtoJudgeResponse(nil), learning.JudgeResponse{}) {
		t.Fatal("expected empty JudgeResponse on nil")
	}
	if learning.ToProtoKeyTermList(nil) != nil {
		t.Fatal("expected nil slice for nil input")
	}
	if learning.FromProtoKeyTermList(nil) != nil {
		t.Fatal("expected nil slice for nil input")
	}
}
