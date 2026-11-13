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
		"database/sql", "github.com/jackc/pgx/v5", module+"internal/core", module+"internal/commerce")
}

func TestCoreUsesOnlySharedCommercePackages(t *testing.T) {
	allowed := map[string]bool{module + "internal/commerce/bootstrap": true, module + "internal/commerce/coordination": true, module + "internal/commerce/migrations": true}
	for _, dep := range deps(t, module+"cmd/reka-core") {
		if strings.HasPrefix(dep, module+"internal/commerce") && !allowed[dep] {
			t.Errorf("core depends on commerce implementation %s", dep)
		}
		if strings.HasPrefix(dep, module+"internal/inference") {
			t.Errorf("core depends on inference implementation %s", dep)
		}
	}
}

func TestCommerceHasNoCoreOrInference(t *testing.T) {
	forbid(t, "commerce", []string{module + "cmd/reka-commerce"}, module+"internal/core", module+"internal/inference")
}

func TestSharedPackagesStayIndependent(t *testing.T) {
	forbid(t, "contracts", []string{module + "internal/contracts/..."},
		"database/sql", module+"internal/core", module+"internal/inference", module+"internal/commerce", module+"internal/platform")
	forbid(t, "platform", []string{module + "internal/platform/..."},
		module+"internal/core", module+"internal/inference", module+"internal/commerce", module+"internal/contracts")
}

func TestBinariesExcludeTestInfrastructure(t *testing.T) {
	forbid(t, "binaries", []string{module + "cmd/..."},
		module+"internal/core/testkit", module+"internal/core/store/testdb", module+"internal/inference/testkit",
		module+"internal/platform/testdb", module+"internal/platform/transport/testkit")
}

func TestCoreLanguageTasksRunInProcess(t *testing.T) {
	forbid(t, "core language routing", []string{module + "cmd/reka-core"}, module+"internal/core/llm/client")
	forbid(t, "pure learning tasks", []string{module + "internal/learning/..."}, "database/sql", module+"internal/core", module+"internal/inference", module+"internal/commerce")
}
