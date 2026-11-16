// Package archtest checks the dependency boundaries between Reka's services.
package archtest

import (
	"os/exec"
	"strings"
	"testing"
)

const module = "github.com/aleemkin/reka/"

// deps lists the module packages and standard library packages a set of
// packages depends on, excluding test-only dependencies.
func deps(t *testing.T, packages ...string) []string {
	t.Helper()
	args := append([]string{"list", "-deps"}, packages...)
	out, err := exec.Command("go", args...).Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	return strings.Fields(string(out))
}

func forbid(t *testing.T, label string, packages []string, forbidden ...string) {
	t.Helper()
	for _, dep := range deps(t, packages...) {
		for _, prefix := range forbidden {
			// database/sql/driver is only an interface package; the pool is database/sql.
			if dep == prefix || (prefix != "database/sql" && strings.HasPrefix(dep, prefix+"/")) {
				t.Errorf("%s depends on %s", label, dep)
			}
		}
	}
}

func TestInferenceHasNoDatabaseOrOtherServices(t *testing.T) {
	forbid(t, "inference", []string{module + "cmd/reka-inference"},
		"database/sql", "github.com/jackc/pgx/v5", module+"internal/core")
}

func TestCoreDoesNotLinkInference(t *testing.T) {
	forbid(t, "core", []string{module + "cmd/reka-core"}, module+"internal/inference")
}
func TestSharedPackagesStayIndependent(t *testing.T) {
	forbid(t, "contracts", []string{module + "internal/contracts/..."},
		"database/sql", module+"internal/core", module+"internal/inference", module+"internal/platform")
	forbid(t, "platform", []string{module + "internal/platform/..."},
		module+"internal/core", module+"internal/inference", module+"internal/contracts")
}

func TestBinariesExcludeTestInfrastructure(t *testing.T) {
	forbid(t, "binaries", []string{module + "cmd/..."},
		module+"internal/core/testkit", module+"internal/core/store/testdb", module+"internal/inference/testkit",
		module+"internal/platform/testdb", module+"internal/platform/transport/testkit")
}

func TestCoreLanguageTasksRunInProcess(t *testing.T) {
	forbid(t, "core language routing", []string{module + "cmd/reka-core"}, module+"internal/core/llm/client")
	forbid(t, "pure learning tasks", []string{module + "internal/learning/..."}, "database/sql", module+"internal/core", module+"internal/inference")
}

func TestCoreFeaturesStayIndependentOfTransportAndStartup(t *testing.T) {
	for _, feature := range []string{"auth", "vault", "notes", "practice", "ai", "speech", "jobs"} {
		forbid(t, feature, []string{module + "internal/core/" + feature + "/..."},
			module+"internal/core/app", module+"internal/core/httpapi")
	}
}

func TestPersistenceAndAlgorithmsDoNotImportWorkflows(t *testing.T) {
	forbid(t, "persistence and algorithms", []string{module + "internal/core/store/...", module + "internal/core/domain/..."},
		module+"internal/core/app", module+"internal/core/httpapi", module+"internal/core/auth",
		module+"internal/core/vault", module+"internal/core/notes", module+"internal/core/practice",
		module+"internal/core/ai", module+"internal/core/jobs", module+"internal/core/llm")
}
