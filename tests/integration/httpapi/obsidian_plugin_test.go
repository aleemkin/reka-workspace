package httpapi_test

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/auth"
)

func TestObsidianReplicationBridge(t *testing.T) {
	if os.Getenv("REKA_TEST_OBSIDIAN") != "1" {
		t.Skip("run npm run test:core from obsidian to check the TypeScript client")
	}
	if os.Getenv("REKA_TEST_COUCHDB_URL") == "" {
		t.Fatal("run scripts/test-couchdb.sh for the replication bridge")
	}
	f := newHTTPFixture(t, httpOptions{oauth: &mockOAuthClient{sub: "plugin-subject", email: "plugin@example.test"}})
	if err := f.authService.ConfigureSessions("AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA="); err != nil {
		t.Fatal(err)
	}
	if err := f.authService.SetNativeClients([]auth.NativeClient{{ClientID: "obsidian", RedirectURIs: []string{"obsidian://reka/auth"}}}); err != nil {
		t.Fatal(err)
	}
	f.json(t, "POST", "/api/v1/vaults", map[string]string{"vault_id": "foreign-vault", "name": "Other Account"}, nil)
	server := httptest.NewServer(f.router)
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "node", "--import", "tsx", "test/core-flow.ts")
	command.Dir = "../../../obsidian"
	command.Env = append(os.Environ(), "REKA_FIXTURE_URL="+server.URL)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("Obsidian CouchDB workflow: %v\n%s", err, output)
	}
	t.Log(string(output))
}
