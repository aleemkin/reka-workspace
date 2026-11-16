package chart_test

import (
	"encoding/json"
	"fmt"
	"go.yaml.in/yaml/v3"
	"io"
	"os/exec"
	"strings"
	"testing"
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
func rendered(t *testing.T, cloud bool, extra ...string) map[string]map[string]any {
	t.Helper()
	args := []string{"template", "reka", ".", "-n", "reka", "-f", "ci/base.yaml"}
	if cloud {
		args = append(args, "-f", "ci/cloud.yaml")
	}
	out, err := helm(t, append(args, extra...)...)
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
func env(container map[string]any) map[string]string {
	values := map[string]string{}
	for _, entry := range container["env"].([]any) {
		v := entry.(map[string]any)
		if x, ok := v["value"].(string); ok {
			values[v["name"].(string)] = x
		}
	}
	return values
}
func TestTwoServiceTopologyAndSecretIsolation(t *testing.T) {
	resources := rendered(t, false)
	for _, role := range []string{"api", "worker", "inference"} {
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
		values := env(container)
		if values["COMMERCE_RPC_TARGET"] != "" || values["OTEL_SOCKET"] != "" {
			t.Fatalf("obsolete transport: %v", values)
		}
		if role == "inference" {
			if values["CORE_RPC_TARGET"] != "reka-core.reka.svc.cluster.local:9093" {
				t.Fatal("incorrect admission target")
			}
			if container["envFrom"] != nil {
				t.Fatal("inference must not receive Core or database secrets")
			}
		}
	}
	for _, name := range []string{"Deployment/reka-commerce", "Certificate/reka-commerce", "Certificate/reka-telemetry", "Service/reka-commerce"} {
		if resources[name] != nil {
			t.Fatalf("obsolete resource %s", name)
		}
	}
	if resources["NetworkPolicy/reka-default-deny"] == nil || resources["Service/reka-core"] == nil {
		t.Fatal("missing network boundary")
	}
	secret := resources["Secret/reka-core-config"]["stringData"].(map[string]any)
	for _, key := range []string{"GOOGLE_CLIENT_SECRET", "BILLING_CHECKPOINT_KEY", "CHATGPT_CREDENTIAL_KEY", "RAZORPAY_WEBHOOK_SECRET"} {
		if _, ok := secret[key]; !ok {
			t.Fatalf("missing core secret %s", key)
		}
	}
	raw, _ := json.Marshal(secret)
	if strings.Contains(string(raw), "apiToken") {
		t.Fatal("provider token leaked to Core")
	}
	pool := resources["ConfigMap/reka-workers-ai-pool"]["data"].(map[string]any)
	if strings.Contains(fmt.Sprint(pool), "apiToken") {
		t.Fatal("pool projection leaks tokens")
	}
	migration := resources["Job/reka-migrate"]["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)
	if migration["initContainers"] != nil || len(migration["containers"].([]any)) != 1 {
		t.Fatal("migration retains deleted executable")
	}
}
func TestOfficialNodeCollectorAndPrivacy(t *testing.T) {
	resources := rendered(t, true)
	agent := resources["DaemonSet/reka-telemetry"]
	if agent == nil {
		t.Fatal("missing node agent")
	}
	if resources["Deployment/reka-telemetry"] != nil || resources["Deployment/reka-grafana"] != nil {
		t.Fatal("old monitoring stack retained")
	}
	pod := agent["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)
	container := pod["containers"].([]any)[0].(map[string]any)
	if !strings.HasPrefix(container["image"].(string), "docker.io/otel/opentelemetry-collector-contrib@sha256:") {
		t.Fatal("collector must use pinned official image")
	}
	var config map[string]any
	raw := resources["ConfigMap/reka-telemetry"]["data"].(map[string]any)["collector.json"].(string)
	if err := json.Unmarshal([]byte(raw), &config); err != nil {
		t.Fatal(err)
	}
	receivers := config["receivers"].(map[string]any)
	if receivers["filelog"] == nil || receivers["otlp"] == nil {
		t.Fatal("logs/traces/metrics collection missing")
	}
	processors := config["processors"].(map[string]any)
	if processors["transform/privacy"] == nil || processors["memory_limiter"] == nil {
		t.Fatal("privacy or backpressure removed")
	}
	for _, role := range []string{"api", "worker", "inference"} {
		p := resources["Deployment/reka-"+role]["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)
		c := p["containers"].([]any)[0].(map[string]any)
		if env(c)["OTEL_EXPORTER_OTLP_ENDPOINT"] != "http://reka-telemetry:4318" {
			t.Fatal("direct OTLP missing")
		}
	}
}
func TestChartRejectsInvalidConfiguration(t *testing.T) {
	for _, tc := range []struct{ key, value string }{
		{"hostname", "https://bad.example/path"}, {"images.core", "example/core:latest"}, {"database.maxConnections", "10"}, {"billing.taskNeuronCeilings.judge", "20001"}, {"memory.api.request", "4096"}, {"observability.mode", "local"}, {"secrets.chatGPTCredentialKey", ""}, {"secrets.chatGPTCredentialKey", "invalid"},
	} {
		t.Run(tc.key, func(t *testing.T) {
			out, err := helm(t, "template", "reka", ".", "-f", "ci/base.yaml", "--set", tc.key+"="+tc.value)
			if err == nil {
				t.Fatalf("accepted invalid config %s: %s", tc.key, out)
			}
		})
	}
}
