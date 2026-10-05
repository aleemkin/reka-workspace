package llm

import (
	"bytes"
	"encoding/json"
)

func UnwrapJSONFence(raw []byte) []byte {
	trimmed := bytes.TrimSpace(raw)
	if !bytes.HasPrefix(trimmed, []byte("```")) || !bytes.HasSuffix(trimmed, []byte("```")) || len(trimmed) < 6 {
		return raw
	}
	newline := bytes.IndexByte(trimmed, '\n')
	if newline < 0 {
		return raw
	}
	if tag := bytes.TrimSpace(trimmed[3:newline]); len(tag) > 0 && !bytes.EqualFold(tag, []byte("json")) {
		return raw
	}
	body := bytes.TrimSpace(trimmed[newline+1 : len(trimmed)-3])
	if !json.Valid(body) {
		return raw
	}
	return body
}
