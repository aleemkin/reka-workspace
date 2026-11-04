package notes

import (
	"crypto/sha256"
	"encoding/hex"
)

// SemanticHash computes the hex-encoded SHA-256 digest of normalized text content.
//
// Only whitespace differences produce identical hashes. Markup, code and
// punctuation changes trigger extraction just like changes to prose.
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
