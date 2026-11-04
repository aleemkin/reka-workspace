package ai

import (
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/dlclark/regexp2"
	tiktoken "github.com/pkoukk/tiktoken-go"
	"github.com/tiktoken-go/tokenizer"
)

const o200kPattern = `[^\r\n\p{L}\p{N}]?[\p{Lu}\p{Lt}\p{Lm}\p{Lo}\p{M}]*[\p{Ll}\p{Lm}\p{Lo}\p{M}]+(?i:'s|'t|'re|'ve|'m|'ll|'d)?|[^\r\n\p{L}\p{N}]?[\p{Lu}\p{Lt}\p{Lm}\p{Lo}\p{M}]+[\p{Ll}\p{Lm}\p{Lo}\p{M}]*(?i:'s|'t|'re|'ve|'m|'ll|'d)?|\p{N}{1,3}| ?[^\s\p{L}\p{N}]+[\r\n/]*|\s*[\r\n]+|\s+(?!\S)|\s+`

var tokenPattern = regexp2.MustCompile(o200kPattern, regexp2.None)

var tokenMu sync.Mutex
var tokenCodec tokenizer.Codec
var tokenEncoder *tiktoken.Tiktoken

func CountText(text string) (int, error) {
	tokenMu.Lock()
	defer tokenMu.Unlock()
	if tokenCodec == nil {
		var err error
		tokenCodec, err = tokenizer.Get(tokenizer.O200kBase)
		if err != nil {
			return 0, err
		}
		tiktoken.SetBpeLoader(embeddedRanks{codec: tokenCodec})
		tokenEncoder, err = tiktoken.GetEncoding("o200k_base")
		if err != nil {
			return 0, err
		}
	}
	if len(text) > 4096 {
		return boundedCount(text)
	}
	return len(tokenEncoder.EncodeOrdinary(text)), nil
}
func boundedCount(input string) (int, error) {
	count, start := 0, 0
	for offset := 0; offset < len(input); {
		index := strings.IndexByte(input[offset:], '\n')
		if index < 0 {
			break
		}
		end := offset + index + 1
		offset = end
		if end < len(input) {
			next, _ := utf8.DecodeRuneInString(input[end:])
			if unicode.IsSpace(next) {
				continue
			}
		}
		n, err := countFragment(input[start:end])
		if err != nil {
			return 0, err
		}
		count += n
		start = end
	}
	n, err := countFragment(input[start:])
	return count + n, err
}
func countFragment(input string) (int, error) {
	if len(input) > 65536 {
		return len(input), nil
	}
	match, err := tokenPattern.FindStringMatch(input)
	for match != nil && err == nil {
		if len(match.String()) > 4096 {
			return len(input), nil
		}
		match, err = tokenPattern.FindNextMatch(match)
	}
	if err != nil {
		return 0, err
	}
	return len(tokenEncoder.EncodeOrdinary(input)), nil
}

type embeddedRanks struct{ codec tokenizer.Codec }

func (loader embeddedRanks) LoadTiktokenBpe(_ string) (map[string]int, error) {
	ranks := make(map[string]int, 200000)
	for id := uint(0); id < 200000; id++ {
		piece, err := loader.codec.Decode([]uint{id})
		if err == nil {
			ranks[piece] = int(id)
		}
	}
	return ranks, nil
}
