package hallucination

import (
	"strings"

	"github.com/aleemkin/reka-core/internal/speech/asr"
)

// Result details whether a transcript was classified as an ungrounded hallucination.
type Result struct {
	IsHallucination bool   `json:"is_hallucination"`
	Reason          string `json:"reason,omitempty"`
}

// Check evaluates whether an ASR transcript is a Whisper silence artifact,
// high compression repetitive loop, or low-probability hallucination.
func Check(t *asr.Transcript, speechMS int) Result {
	if t == nil || strings.TrimSpace(t.Text) == "" {
		return Result{IsHallucination: false}
	}

	normText := normalizeSimple(t.Text)

	// 1. Short speech (<1200ms) matching blocklist
	if speechMS < 1200 {
		for _, phrase := range SilenceBlocklist {
			if normText == phrase || strings.HasPrefix(normText, phrase) || strings.HasSuffix(normText, phrase) {
				return Result{
					IsHallucination: true,
					Reason:          "short_speech_blocklist_match",
				}
			}
		}
	}

	// 2. Segment-level probability and compression ratio checks
	if len(t.Segments) > 0 {
		var totalNoSpeech, totalAvgLogprob, maxCompression float64
		count := float64(len(t.Segments))
		for _, seg := range t.Segments {
			totalNoSpeech += seg.NoSpeechProb
			totalAvgLogprob += seg.AvgLogprob
			if seg.CompressionRatio > maxCompression {
				maxCompression = seg.CompressionRatio
			}
			if seg.NoSpeechProb > 0.6 && seg.AvgLogprob < -1.0 {
				return Result{
					IsHallucination: true,
					Reason:          "high_no_speech_low_logprob",
				}
			}
			if seg.CompressionRatio > 2.4 {
				return Result{
					IsHallucination: true,
					Reason:          "high_compression_ratio",
				}
			}
		}

		if (totalNoSpeech/count) > 0.6 && (totalAvgLogprob/count) < -1.0 {
			return Result{
				IsHallucination: true,
				Reason:          "avg_high_no_speech_low_logprob",
			}
		}
		if maxCompression > 2.4 {
			return Result{
				IsHallucination: true,
				Reason:          "max_compression_ratio_exceeded",
			}
		}
	}

	// 3. Repeated n-gram ratio (> 0.5)
	words := strings.Fields(normText)
	if len(words) >= 4 {
		if repeatedNgramRatio(words, 2) > 0.5 {
			return Result{
				IsHallucination: true,
				Reason:          "repeated_bigram_ratio_exceeded",
			}
		}
		if len(words) >= 6 && repeatedNgramRatio(words, 3) > 0.5 {
			return Result{
				IsHallucination: true,
				Reason:          "repeated_trigram_ratio_exceeded",
			}
		}
	}

	return Result{IsHallucination: false}
}
