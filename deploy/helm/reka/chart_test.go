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
		t.Skip("helm is required; run make chart-test with Helm 3 installed")
	}
	if len(args) > 0 && args[0] == "template" {
		args = append(args, "--kube-version", "1.33.4")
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
		{"metrics retention", "observability.metrics.retention", "forever", "retention"},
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

func TestMetricsPipelinesAndStorage(t *testing.T) {
	for _, mode := range []string{"none", "local", "cloud"} {
		for _, enabled := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/%t", mode, enabled), func(t *testing.T) {
				args := []string{"template", "reka", ".", "-n", "reka", "-f", "ci/base.yaml", "--set", fmt.Sprintf("observability.metrics.enabled=%t", enabled)}
				if mode != "none" {
					args = append(args, "-f", "ci/"+mode+".yaml")
				}
				out, err := helm(t, args...)
				if err != nil {
					t.Fatal(err, out)
				}
				decoder := yaml.NewDecoder(strings.NewReader(out))
				configs := map[string]map[string]string{}
				prometheus := false
				for {
					var resource struct {
						Kind     string `yaml:"kind"`
						Metadata struct {
							Name string `yaml:"name"`
						} `yaml:"metadata"`
						Data map[string]string `yaml:"data"`
					}
					if err := decoder.Decode(&resource); err == io.EOF {
						break
					} else if err != nil {
						t.Fatal(err)
					}
					if resource.Kind == "ConfigMap" {
						configs[resource.Metadata.Name] = resource.Data
					}
					if resource.Kind == "Deployment" && resource.Metadata.Name == "reka-prometheus" {
						prometheus = true
					}
				}
				if prometheus != (mode == "local" && enabled) {
					t.Fatalf("unexpected Prometheus deployment: %t", prometheus)
				}
				if mode == "none" {
					if configs["reka-telemetry"] != nil || configs["reka-telemetry-agent"] != nil || configs["reka-observability"] != nil {
						t.Fatal("disabled observability rendered config maps")
					}
					return
				}
				for name, file := range map[string]string{"reka-telemetry-agent": "agent.json", "reka-telemetry": "gateway.json"} {
					var config struct {
						Service struct {
							Pipelines map[string]struct{ Processors, Exporters []string }
						} `json:"service"`
					}
					if err := json.Unmarshal([]byte(configs[name][file]), &config); err != nil {
						t.Fatal(err)
					}
					metrics, exists := config.Service.Pipelines["metrics"]
					if exists != enabled {
						t.Fatalf("%s metrics=%t, want %t", name, exists, enabled)
					}
					if enabled && (name == "reka-telemetry-agent" || mode == "cloud") && !strings.Contains(strings.Join(metrics.Processors, ","), "transform/privacy") {
						t.Fatal("metrics bypass privacy processor")
					}
					if enabled && name == "reka-telemetry" {
						want := "otlp_http/cloud"
						if mode == "local" {
							want = "otlp_http/prometheus"
						}
						if len(metrics.Exporters) != 1 || metrics.Exporters[0] != want {
							t.Fatalf("wrong metrics exporter: %+v", metrics.Exporters)
						}
					}
				}
				if mode == "local" {
					config := configs["reka-observability"]
					if strings.Contains(config["datasources.yaml"], "reka-prometheus") != enabled || (config["metrics.json"] != "") != enabled {
						t.Fatal("Grafana metrics provisioning does not match enabled state")
					}
					if enabled && (!strings.Contains(out, "--web.enable-otlp-receiver") || !strings.Contains(config["prometheus.yaml"], "service.name") || !strings.Contains(out, "--storage.tsdb.retention.size=3GB")) {
						t.Fatal("Prometheus receiver, resource labels, or bounded retention missing")
					}
				}
			})
		}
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

func TestDisabledPaymentsRetainSecretsWithoutInjectingGatewayCredentials(t *testing.T) {
	for _, mode := range []string{"off", "shadow"} {
		t.Run(mode, func(t *testing.T) {
			output, err := helm(t, "template", "reka", ".", "-n", "reka", "-f", "ci/base.yaml", "--set", "billing.mode="+mode, "--set-string", "secrets.razorpay.keyId=retained-key", "--set-string", "secrets.razorpay.keySecret=retained-secret", "--set-string", "secrets.razorpay.webhookSecret=retained-webhook")
			if err != nil {
				t.Fatal(err, output)
			}
			decoder := yaml.NewDecoder(strings.NewReader(output))
			foundSecret, foundRuntime := false, false
			for {
				var resource struct {
					Kind     string `yaml:"kind"`
					Metadata struct {
						Name string `yaml:"name"`
					} `yaml:"metadata"`
					StringData map[string]string `yaml:"stringData"`
					Spec       struct {
						Template struct {
							Spec struct {
								Containers []struct {
									Name string `yaml:"name"`
									Env  []struct {
										Name  string  `yaml:"name"`
										Value *string `yaml:"value"`
									} `yaml:"env"`
								} `yaml:"containers"`
							} `yaml:"spec"`
						} `yaml:"template"`
					} `yaml:"spec"`
				}
				err = decoder.Decode(&resource)
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				if resource.Kind == "Secret" && resource.Metadata.Name == "reka-commerce-config" {
					foundSecret = true
					if resource.StringData["RAZORPAY_KEY_ID"] != "retained-key" || resource.StringData["RAZORPAY_KEY_SECRET"] != "retained-secret" || resource.StringData["RAZORPAY_WEBHOOK_SECRET"] != "retained-webhook" {
						t.Fatal("payment credentials were erased")
					}
				}
				if resource.Kind == "Deployment" && resource.Metadata.Name == "reka-commerce" {
					foundRuntime = true
					overrides := map[string]bool{}
					for _, container := range resource.Spec.Template.Spec.Containers {
						if container.Name != "commerce" {
							continue
						}
						for _, v := range container.Env {
							if strings.HasPrefix(v.Name, "RAZORPAY_") {
								if v.Value == nil || *v.Value != "" {
									t.Fatal("disabled credential override is not empty")
								}
								overrides[v.Name] = true
							}
						}
					}
					if (len(overrides) == 3) != (mode == "off") {
						t.Fatalf("incorrect gateway overrides for mode %s: %+v", mode, overrides)
					}
				}
			}
			if !foundSecret || !foundRuntime {
				t.Fatal("missing secret or deployment")
			}
		})
	}
}
