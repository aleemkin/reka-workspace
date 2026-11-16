package httpapi_test

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/aleemkin/reka/internal/core/service/auth"
)

// The optional client compatibility check executes the actual TypeScript publisher
// against Core and disposable PostgreSQL. Regular Go builds do not require Node.
func TestObsidianPublisherBridge(t *testing.T) {
	if os.Getenv("REKA_TEST_OBSIDIAN") != "1" {
		t.Skip("run npm run test:core from obsidian_plugin to check the TypeScript client")
	}
	plugin, err := filepath.Abs("../../../../../obsidian_plugin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(plugin, "node_modules/tsx")); err != nil {
		t.Fatal("install obsidian_plugin dependencies before running the client compatibility check")
	}
	f := newHTTPFixture(t, httpOptions{oauth: &mockOAuthClient{sub: "plugin-subject", email: "plugin@example.test", name: "Plugin Learner"}})
	if err := f.authService.SetNativeClients([]auth.NativeClient{{ClientID: "obsidian", RedirectURIs: []string{"obsidian://reka/auth"}}}); err != nil {
		t.Fatal(err)
	}
	f.json(t, "POST", "/api/v1/vaults", map[string]string{"vault_id": "foreign-vault", "name": "Other Account"}, nil)
	server := httptest.NewServer(f.router)
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	command := exec.CommandContext(ctx, "node", "--import", "tsx", "test/core-flow.ts")
	command.Dir = plugin
	command.Env = append(os.Environ(), "REKA_FIXTURE_URL="+server.URL)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("Obsidian publisher compatibility: %v\n%s", err, output)
	}
	t.Log(string(output))
}
