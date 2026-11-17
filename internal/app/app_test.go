package app_test

import (
	"testing"
)

func hostedEnv(t *testing.T) {
	t.Helper()
	t.Setenv("COUCHDB_URL", "http://127.0.0.1:5984")
	t.Setenv("COUCHDB_USER", "test-admin")
	t.Setenv("COUCHDB_PASSWORD", "fixture-only")
	t.Setenv("CHATGPT_CREDENTIAL_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	for key, value := range map[string]string{"DATABASE_URL": "postgres://example.invalid/reka", "PUBLIC_BASE_URL": "https://reka.example", "RECORDINGS_ENDPOINT": "https://0123456789abcdef0123456789abcdef.r2.cloudflarestorage.com", "RECORDINGS_BUCKET": "fixture-recordings", "RECORDINGS_ACCESS_KEY_ID": "test", "RECORDINGS_SECRET_ACCESS_KEY": "test-key"} {
		t.Setenv(key, value)
	}
}
