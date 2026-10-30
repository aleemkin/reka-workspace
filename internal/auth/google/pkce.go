package google

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"

	"golang.org/x/oauth2"
)

// GeneratePKCE creates a secure random code verifier and its S256 code challenge.
func GeneratePKCE() (verifier, challenge string, err error) {
	verifier = oauth2.GenerateVerifier()
	return verifier, oauth2.S256ChallengeFromVerifier(verifier), nil
}

// GenerateRandomState generates a URL-safe cryptographically secure random state parameter.
func GenerateRandomState() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generating random state: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}
