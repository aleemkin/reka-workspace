package tlsconfig

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"fmt"
)

// ComputeSPKIPin computes the SHA-256 fingerprint of the SubjectPublicKeyInfo (SPKI)
// in "sha256/<base64url>" format per RFC 7469.
// This pin depends strictly on the public key, remaining stable across certificate renewals.
func ComputeSPKIPin(pubKey any) (string, error) {
	spkiBytes, err := x509.MarshalPKIXPublicKey(pubKey)
	if err != nil {
		return "", fmt.Errorf("marshaling PKIX public key: %w", err)
	}
	hash := sha256.Sum256(spkiBytes)
	pin := "sha256/" + base64.RawURLEncoding.EncodeToString(hash[:])
	return pin, nil
}
