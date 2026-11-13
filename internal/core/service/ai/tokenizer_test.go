package ai

import (
	"math/rand"
	"strings"
	"testing"
	"time"
)

func TestHeapTokenizerMatchesUpstreamVectors(t *testing.T) {
	_, err := CountText("initialize")
	if err != nil {
		t.Fatal(err)
	}
	tokenMu.Lock()
	defer tokenMu.Unlock()
	cases := []string{"hello world", "界🙂 \n café é", "\t```go\nfunc main(){println(42)}\n```\n", "<|endoftext|>", strings.Repeat("x", 20000), strings.Repeat("abc xyz12", 900)}
	random := rand.New(rand.NewSource(7))
	alphabet := []rune("ABcdef012!@?\n\t 界🙂é")
	for i := 0; i < 150; i++ {
		var text strings.Builder
		for j := 0; j < 100+i; j++ {
			text.WriteRune(alphabet[random.Intn(len(alphabet))])
		}
		cases = append(cases, text.String())
	}
	for _, text := range cases {
		expected, err := tokenCodec.Count(text)
		if err != nil {
			t.Fatal(err)
		}
		actual, err := fastCount(text)
		if err != nil || actual != expected {
			t.Fatalf("tokenizer disagreement: want %d got %d %v, input %.100q", expected, actual, err, text)
		}
	}
}
func TestFiveMegabyteUnbrokenNoteCanBeTokenized(t *testing.T) {
	start := time.Now()
	count, err := CountText(strings.Repeat("x", 5000000))
	if err != nil || count != 625000 {
		t.Fatalf("large token count: %d %v", count, err)
	}
	if time.Since(start) > time.Minute {
		t.Fatal("token counting exceeded admission time budget")
	}
}
