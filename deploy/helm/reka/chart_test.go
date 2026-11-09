package chart_test

import (
	"os/exec"
	"strings"
	"testing"
)

func helm(t *testing.T, args ...string) (string, error) {
	t.Helper()
	path, err := exec.LookPath("helm")
	if err != nil {
		t.Skip("helm is required; run make chart-test with Helm 3 installed")
	}
	out, err := exec.Command(path, args...).CombinedOutput()
	return string(out), err
}

func TestChartRejectsInvalidConfiguration(t *testing.T) {
	for _, tc := range []struct{ name, key, value, want string }{
		{"hostname", "hostname", "https://bad.example/path", "hostname"},
		{"image", "images.core", "example/core:latest", "images.core"},
		{"connections", "database.maxConnections", "10", "connection budget exceeded"},
		{"task ceiling", "billing.taskNeuronCeilings.judge", "20001", "exceeds billing.maxCallNeurons"},
		{"autoscaling minimum", "autoscaling.maxReplicas.api", "1", "below its minimum"},
		{"memory", "memory.api.request", "4096", "exceeds its limit"},
		{"enforced billing without rates", "billing.mode", "enforced", "requires at least one billing.rates entry"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			args := []string{"template", "reka", ".", "-n", "reka", "-f", "ci/base.yaml", "--set", tc.key + "=" + tc.value}
			switch tc.name {
			case "autoscaling minimum":
				args = append(args, "--set", "autoscaling.enabled=true", "--set", "replicas.api=2")
			case "enforced billing without rates":
				args = append(args, "--set-json", "billing.rates=[]")
			}
			out, err := helm(t, args...)
			if err == nil || !strings.Contains(out, tc.want) {
				t.Fatalf("wanted rejection %q, err=%v output=%s", tc.want, err, out)
			}
		})
	}
}

func TestChartFirstInstallAndSecretIsolation(t *testing.T) {
	for _, mode := range []string{"none", "local", "cloud"} {
		t.Run(mode, func(t *testing.T) {
			args := []string{"template", "reka", ".", "-n", "reka", "-f", "ci/base.yaml"}
			if mode != "none" {
				args = append(args, "-f", "ci/"+mode+".yaml")
			}
			out, err := helm(t, args...)
			if err != nil {
				t.Fatal(err, out)
			}
			var migration, api, commerce, inference, accounts, pool string
			for _, doc := range strings.Split(out, "\n---") {
				switch {
				case strings.Contains(doc, "# Source: reka/templates/migrate.yaml"):
					migration = doc
				case strings.Contains(doc, "# Source: reka/templates/api.yaml") && strings.Contains(doc, "\nkind: Deployment\n"):
					api = doc
				case strings.Contains(doc, "# Source: reka/templates/commerce.yaml") && strings.Contains(doc, "\nkind: Deployment\n"):
					commerce = doc
				case strings.Contains(doc, "# Source: reka/templates/inference.yaml") && strings.Contains(doc, "\nkind: Deployment\n"):
					inference = doc
				case strings.Contains(doc, "name: reka-workers-ai\n"):
					accounts = doc
				case strings.Contains(doc, "name: reka-workers-ai-pool\n"):
					pool = doc
				}
			}
			if !strings.Contains(migration, "hostAliases:") || !strings.Contains(migration, "reka-postgres.reka.svc.cluster.local") || !strings.Contains(migration, "pre-install,pre-upgrade") {
				t.Fatal("migration cannot reach database before normal resources")
			}
			start := strings.Index(api, "      containers:")
			if start < 0 {
				t.Fatal("API Deployment missing")
			}
			mainContainer := api[start:]
			if !strings.Contains(mainContainer, "path: /readyz, port: 8081") || strings.Contains(mainContainer, "scheme: HTTPS") {
				t.Fatal("API probes do not use internal HTTP")
			}
			if !strings.Contains(accounts, "apiToken") || strings.Contains(pool, "apiToken") {
				t.Fatal("account tokens were lost or exposed in commerce pool")
			}
			if strings.Contains(commerce, "name: reka-workers-ai }") || !strings.Contains(inference, "secretName: reka-workers-ai") {
				t.Fatal("account secret mounted into wrong component")
			}
			for _, forbidden := range []string{"reka-commerce-config", "reka-workers-ai\n"} {
				if strings.Contains(api, forbidden) {
					t.Fatalf("API received %s", forbidden)
				}
			}
			for _, name := range []string{"core", "commerce", "activate"} {
				if !strings.Contains(migration, "name: "+name) {
					t.Fatal("migration stage missing")
				}
			}
		})
	}
}
