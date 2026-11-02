// Package hallucination detects degenerate repetitions, YouTube subtitle artifacts,
// and noise hallucinations in Whisper ASR output.
package hallucination

import (
	"strings"
	"unicode"
)

// SilenceBlocklist contains common phrases Whisper outputs during silent or ambient audio.
var SilenceBlocklist = []string{
	"thank you for watching",
	"thanks for watching",
	"thank you",
	"thanks",
	"thank you very much",
	"subtitles by",
	"subtitles by the amara.org community",
	"subtitles created by",
	"please subscribe",
	"subscribe to my channel",
	"like and subscribe",
	"see you next time",
	"see you in the next video",
	"watching",
	"you",
	"mbc",
	"bye",
	"goodbye",
	"the end",
}

func normalizeSimple(s string) string {
	var sb strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsSpace(r) {
			sb.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(sb.String()), " ")
}

func repeatedNgramRatio(words []string, n int) float64 {
	if len(words) < n {
		return 0
	}
	total := len(words) - n + 1
	seen := make(map[string]int, total)
	for i := 0; i <= len(words)-n; i++ {
		gram := strings.Join(words[i:i+n], " ")
		seen[gram]++
	}
	return float64(total-len(seen)) / float64(total)
}
