package metrics

import (
	"strings"

	"github.com/aleemkin/reka-core/internal/speech/analysis/keyterms"
)

var fillerWords = map[string]bool{
	"um":       true,
	"uh":       true,
	"er":       true,
	"ah":       true,
	"like":     true,
	"you know": true,
	"hmm":      true,
}

// Compute calculates thinking time, hesitation pauses (>1.2s), WPM, and filler rate.
func Compute(in MetricsInput) SpeechMeta {
	meta := SpeechMeta{
		DurationMS: in.DurationMS,
		SpeechMS:   in.SpeechMS,
	}

	// 1. Thinking time: (recording_started_at - prompt_shown_at) + leading_silence_ms
	var clientThinkingMS int
	if in.PromptShownAt != nil && in.RecordingStartedAt != nil {
		diff := in.RecordingStartedAt.Sub(*in.PromptShownAt).Milliseconds()
		if diff > 0 {
			clientThinkingMS = int(diff)
		}
	}
	meta.ThinkingMS = clientThinkingMS + in.LeadingSilenceMS

	// 2. Pause detection (> 1.2 s = 1200 ms) and longest pause
	if len(in.Segments) > 1 {
		for i := 1; i < len(in.Segments); i++ {
			gap := in.Segments[i].StartMS - in.Segments[i-1].EndMS
			if gap > 1200 {
				meta.PauseCount++
			}
			if gap > meta.LongestPauseMS {
				meta.LongestPauseMS = gap
			}
		}
	} else if in.Transcript != nil && len(in.Transcript.Words) > 1 {
		for i := 1; i < len(in.Transcript.Words); i++ {
			gap := in.Transcript.Words[i].StartMS - in.Transcript.Words[i-1].EndMS
			if gap > 1200 {
				meta.PauseCount++
			}
			if gap > meta.LongestPauseMS {
				meta.LongestPauseMS = gap
			}
		}
	}

	// 3. WPM and Fillers
	if in.Transcript != nil && in.Transcript.Text != "" {
		norm := keyterms.NormalizeText(in.Transcript.Text)
		words := strings.Fields(norm)
		wordCount := len(words)

		if in.SpeechMS > 0 {
			minutes := float64(in.SpeechMS) / 60000.0
			meta.WPM = float64(wordCount) / minutes

			var fillerCount int
			for i := 0; i < len(words); i++ {
				if fillerWords[words[i]] {
					fillerCount++
					continue
				}
				if i+1 < len(words) && fillerWords[words[i]+" "+words[i+1]] {
					fillerCount++
					i++
				}
			}

			meta.FillerRate = float64(fillerCount) / minutes
		}
	}

	return meta
}
