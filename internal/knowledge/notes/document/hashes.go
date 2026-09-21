// Package document provides cryptographic and semantic hashing routines for note content.
package document

import (
	"crypto/sha256"
	"encoding/hex"
)

// SemanticHash computes a SHA-256 digest of normalized markdown content,
// ignoring insignificant whitespace, line break variations, and formatting artifacts.
func SemanticHash(content string) string {
	norm := Normalize(content)
	hash := sha256.Sum256([]byte(norm))
	return hex.EncodeToString(hash[:])
}

// RawHash computes a SHA-256 digest of the exact byte sequence of the note file.
func RawHash(content string) string {
	hash := sha256.Sum256([]byte(content))
	return hex.EncodeToString(hash[:])
}
