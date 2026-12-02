package chart_test

import (
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func helm(t *testing.T, args ...string) (string, error) {
	t.Helper()
	path, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm is required; run make chart-test")
	}
	args = append(args, "--kube-version", "1.33.4")
	out, err := exec.Command(path, args...).CombinedOutput()
	return string(out), err
}
func rendered(t *testing.T, extra ...string) map[string]map[string]any {
	t.Helper()
	args := []string{"template", "reka", ".", "-n", "reka", "-f", "ci/base.yaml"}
	args = append(args, extra...)
	out, err := helm(t, args...)
	if err != nil {
		t.Fatal(err, out)
	}
	resources := map[string]map[string]any{}
	decoder := yaml.NewDecoder(strings.NewReader(out))
	for {
		var resource map[string]any
		err := decoder.Decode(&resource)
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if len(resource) == 0 {
			continue
		}
		meta := resource["metadata"].(map[string]any)
		key := fmt.Sprint(resource["kind"]) + "/" + fmt.Sprint(meta["name"])
		if resources[key] != nil {
			t.Fatalf("duplicate resource %s", key)
		}
		resources[key] = resource
	}
	return resources
}
func TestWorkloadTopologyAndSecretIsolation(t *testing.T) {
	resources := rendered(t)
	for _, role := range []string{"api", "ingest", "learning", "transcribe"} {
		deployment := resources["Deployment/reka-"+role]
		if deployment == nil {
			t.Fatalf("missing %s", role)
		}
		pod := deployment["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)
		if pod["initContainers"] != nil {
			t.Fatalf("%s retains sidecars", role)
		}
		containers := pod["containers"].([]any)
		if len(containers) != 1 {
			t.Fatal("extra workload container")
		}
		container := containers[0].(map[string]any)
		security := container["securityContext"].(map[string]any)
		if security["readOnlyRootFilesystem"] != true || security["allowPrivilegeEscalation"] != false {
			t.Fatalf("unsafe container: %s", role)
		}
		want := map[string][]string{
			"api":        {"reka-api-config", "reka-couchdb-client", "reka-learning-key", "reka-recordings-writer"},
			"ingest":     {"reka-couchdb-client"},
			"learning":   {"reka-learning-key"},
			"transcribe": {"reka-recordings-reader"},
		}[role]
		references := map[string]bool{}
		for _, source := range container["envFrom"].([]any) {
			references[source.(map[string]any)["secretRef"].(map[string]any)["name"].(string)] = true
		}
		if len(references) != len(want)+1 || !references["reka-database"] {
			t.Fatalf("%s has unexpected secrets %v", role, references)
		}
		for _, name := range want {
			if !references[name] {
				t.Fatalf("%s missing secret %s", role, name)
			}
		}
		if role == "ingest" || role == "transcribe" {
			spec := deployment["spec"].(map[string]any)
			if spec["replicas"] != 1 || spec["strategy"].(map[string]any)["type"] != "Recreate" {
				t.Fatalf("%s must stay singleton across updates", role)
			}
		}

	}
	if resources["NetworkPolicy/reka-default-deny"] == nil || resources["Service/reka-api"] == nil {
		t.Fatal("missing network boundary")
	}
	secret := resources["Secret/reka-api-config"]["stringData"].(map[string]any)
	for _, key := range []string{"GOOGLE_CLIENT_SECRET", "GOOGLE_CLIENT_ID"} {
		if _, ok := secret[key]; !ok {
			t.Fatalf("missing core secret %s", key)
		}
	}
	raw, _ := json.Marshal(secret)
	if strings.Contains(string(raw), "apiToken") {
		t.Fatal("provider token leaked to Core")
	}

}
func TestChartRejectsInvalidConfiguration(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"nodeName", ""}, {"nodeName", "invalid/name"},
		{"images.postgres", "postgres:16-alpine"}, {"database.storage", "bad"},
		{"hostname", "https://bad.example/path"}, {"images.api", "example/core:latest"}, {"database.maxConnections", "10"}, {"memory.api.request", "4096"}, {"observability.mode", "local"}, {"secrets.chatGPTCredentialKey", ""}, {"secrets.chatGPTCredentialKey", "invalid"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			out, err := helm(t, "template", "reka", ".", "-f", "ci/base.yaml", "--set", tc.key+"="+tc.value)
			if err == nil {
				t.Fatalf("accepted invalid config %s: %s", tc.key, out)
			}
		})
	}
}
