package notes

import (
	"crypto/sha256"
	"encoding/hex"
)

// SemanticHash computes the hex-encoded SHA-256 digest of normalized text content.
//
// Notes that differ only in whitespace, markdown formatting markers (bold, italics,
// bullets), or HTML comments produce the identical SemanticHash. This enables
// the sync engine to bypass expensive LLM concept extraction if prose hasn't changed.
func SemanticHash(content string) string {
	norm := Normalize(content)
	hash := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(hash[:])
}

// RawHash computes the hex-encoded SHA-256 digest of raw, unmodified note bytes.
//
// Used during client manifest synchronization to detect bit-for-bit file modifications
// on the client filesystem before deciding whether note content must be uploaded.
func RawHash(content string) string {
	hash := sha256.Sum256([]byte(content))
	return hex.EncodeToString(hash[:])
}
