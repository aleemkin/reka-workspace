package chart_test

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

func TestPrivateHTTPAndHostPlacement(t *testing.T) {
	for _, mode := range []string{"none", "cloud"} {
		t.Run(mode, func(t *testing.T) {
			flags := []string{"--set", "nodeName=database-host", "--set", "images.tts=example/tts@sha256:" + strings.Repeat("a", 64)}
			if mode == "cloud" {
				flags = append(flags, "-f", "ci/cloud.yaml")
			}
			resources := rendered(t, flags...)
			for name, resource := range resources {
				var pod map[string]any
				switch resource["kind"] {
				case "Deployment", "StatefulSet", "DaemonSet", "Job":
					pod = resource["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)
				case "CronJob":
					pod = resource["spec"].(map[string]any)["jobTemplate"].(map[string]any)["spec"].(map[string]any)["template"].(map[string]any)["spec"].(map[string]any)
				case "Certificate", "Issuer":
					t.Fatalf("private PKI resource remains: %s", name)
				}
				if pod != nil {
					selector, _ := pod["nodeSelector"].(map[string]any)
					if selector["kubernetes.io/hostname"] != "database-host" {
						t.Fatalf("%s may leave the database host", name)
					}
					if name == "Deployment/reka-tts" && selector["kubernetes.io/arch"] != "amd64" {
						t.Fatal("TTS requires an amd64 host")
					}
				}
			}
			raw, _ := json.Marshal(resources)
			for _, obsolete := range []string{"TLS_CERT_FILE", "TLS_KEY_FILE", "HTTPS_ADDR", "PGSSLROOTCERT", "ca.crt", "origin-tls", "origin-ca", "8443"} {
				if strings.Contains(string(raw), obsolete) {
					t.Errorf("obsolete private TLS configuration remains: %s", obsolete)
				}
			}
			secret := resources["Secret/reka-database"]["stringData"].(map[string]any)
			dsn, err := url.Parse(secret["DATABASE_URL"].(string))
			if err != nil || dsn.Query().Get("sslmode") != "disable" || dsn.Query().Get("connect_timeout") != "5" || len(secret) != 1 {
				t.Fatalf("invalid host database configuration: %v, %v", secret, err)
			}
			service := resources["Service/reka-api"]["spec"].(map[string]any)
			port := service["ports"].([]any)[0].(map[string]any)
			if port["name"] != "http" || port["port"] != 8080 || port["targetPort"] != 8080 {
				t.Fatalf("invalid API service: %v", service)
			}
			config := resources["ConfigMap/reka-tunnel"]["data"].(map[string]any)["config.json"].(string)
			var tunnel struct{ Ingress []struct{ Service string } }
			if err := json.Unmarshal([]byte(config), &tunnel); err != nil {
				t.Fatal(err)
			}
			if len(tunnel.Ingress) != 2 || tunnel.Ingress[0].Service != "http://reka-api.reka.svc.cluster.local:8080" {
				t.Fatalf("invalid tunnel origin: %s", config)
			}
			for _, component := range []string{"api", "tunnel"} {
				policy := resources["NetworkPolicy/reka-"+component]["spec"].(map[string]any)
				direction, peers, peer := "ingress", "from", "tunnel"
				if component == "tunnel" {
					direction, peers, peer = "egress", "to", "api"
				}
				found := false
				for _, item := range policy[direction].([]any) {
					rule := item.(map[string]any)
					for _, item := range rule["ports"].([]any) {
						if item.(map[string]any)["port"] == 8080 {
							selectors := rule[peers].([]any)
							labels := selectors[0].(map[string]any)["podSelector"].(map[string]any)["matchLabels"].(map[string]any)
							if len(selectors) != 1 || labels["app.kubernetes.io/component"] != peer {
								t.Fatalf("unexpected HTTP peer: %v", rule)
							}
							found = true
						}
					}
				}
				if !found {
					t.Fatalf("%s has no HTTP policy", component)
				}
			}
		})
	}
}
