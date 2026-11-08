package hallucination_test

import (
	"testing"

	"github.com/aleemkin/reka/internal/core/speech/analysis/hallucination"
	"github.com/aleemkin/reka/internal/core/speech/asr"
)

func TestCheck_Blocklist(t *testing.T) {
	tx := &asr.Transcript{
		Text: "Thank you for watching.",
	}
	// Short speech duration (<1200ms) with blocklist phrase
	res := hallucination.Check(tx, 800)
	if !res.IsHallucination {
		t.Error("expected hallucination trigger for short blocklist phrase, got false")
	}
	if res.Reason != "short_speech_blocklist_match" {
		t.Errorf("reason = %q, want short_speech_blocklist_match", res.Reason)
	}

	// Long legitimate speech (>1200ms) should not trigger blocklist
	resLong := hallucination.Check(tx, 5000)
	if resLong.IsHallucination {
		t.Error("expected no hallucination for 5s speech, got true")
	}
}

func TestCheck_DegenerateNgram(t *testing.T) {
	tx := &asr.Transcript{
		Text: "and then and then and then and then and then and then",
	}
	res := hallucination.Check(tx, 4000)
	if !res.IsHallucination {
		t.Error("expected hallucination trigger for repeated n-grams, got false")
	}
}

func TestCheck_LowProbabilityNoise(t *testing.T) {
	tx := &asr.Transcript{
		Text: "unclear words",
		Segments: []asr.Segment{
			{
				Text:         "unclear words",
				NoSpeechProb: 0.85,
				AvgLogprob:   -1.5,
			},
		},
	}
	res := hallucination.Check(tx, 2000)
	if !res.IsHallucination {
		t.Error("expected hallucination trigger for low probability noise segment, got false")
	}
}
