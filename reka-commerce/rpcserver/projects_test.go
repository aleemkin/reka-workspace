package rpcserver

import "testing"

func TestProjectAllowlistDoesNotAdmitLegacyOrUnknownLabels(t *testing.T) {
	server := &Server{Project: "legacy", Projects: map[string]bool{"one": true, "two": true}}
	for _, scenario := range []struct {
		project string
		allowed bool
	}{{"one", true}, {"two", true}, {"legacy", false}, {"unknown", false}, {"", false}} {
		if server.permitsProject(scenario.project) != scenario.allowed {
			t.Fatalf("project permission wrong for %q", scenario.project)
		}
	}
	server.Projects = nil
	if !server.permitsProject("legacy") || server.permitsProject("") {
		t.Fatal("legacy compatibility lost")
	}
}
