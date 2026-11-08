package llm

import "bytes"

// UnwrapJSONFence returns the body of a response that consists of exactly one
// Markdown code fence (```json ... ``` or ``` ... ```), and otherwise returns the
// input unchanged. Some models fence JSON even in JSON mode; regenerating a complete
// response only to remove the fence wastes a full, sometimes very long, call.
// Callers still decode the result strictly, so text around a fence or a malformed
// body continues to fail validation.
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
	body := trimmed[newline+1 : len(trimmed)-3]
	if bytes.Contains(body, []byte("```")) {
		return raw
	}
	return bytes.TrimSpace(body)
}
