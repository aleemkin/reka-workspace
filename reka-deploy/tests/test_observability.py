import importlib.util
import json
from pathlib import Path
import unittest

from test_render import configuration, render

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("otel_config_test", ROOT / "observability/config.py")
config = importlib.util.module_from_spec(spec)
spec.loader.exec_module(config)
SERVICES = ("core", "llm", "whisper", "commerce")
CLOUD_ENDPOINT = "https://otlp.example.com/otlp"


def configured(mode):
    release = configuration()
    release["host_memory_gib"] = 8 if mode == "local" else 4
    roles = ("collector", "grafana", "tempo", "loki") if mode == "local" else ("collector",)
    release["observability"] = {
        "mode": mode,
        "images": {role: "registry.test/" + role + "@sha256:" + "2" * 64 for role in roles},
    }
    if mode == "cloud":
        release["observability"]["cloud"] = {"endpoint": CLOUD_ENDPOINT}
    return release


def resources(objects, kind):
    return {obj["metadata"]["name"]: obj for obj in objects if obj["kind"] == kind}


class ObservabilityTests(unittest.TestCase):
    def test_none_and_omitted_mode_preserve_base_deployment(self):
        release = configuration()
        release.pop("observability", None)
        baseline = render.render(release)
        for settings in ({}, {"mode": "none"}, {"mode": "none", "images": {"collector": "unused:latest"}}):
            with self.subTest(settings=settings):
                release["observability"] = settings
                self.assertEqual(render.render(release), baseline)
        self.assertNotIn("telemetry", json.dumps(baseline))
        for deployment in resources(baseline, "Deployment").values():
            pod = deployment["spec"]["template"]["spec"]
            self.assertNotIn("initContainers", pod)
            names = {entry["name"] for entry in pod["containers"][0]["env"]}
            self.assertFalse(names & {"OTEL_SOCKET", "OTEL_METRICS_EXPORTER", "LOG_PATH"})

    def test_local_keeps_backends_storage_and_resource_limits(self):
        objects = render.render(configured("local"))
        deployments = resources(objects, "Deployment")
        self.assertEqual(set(deployments), {"reka-" + role for role in (*SERVICES, "cloudflared", "telemetry", "tempo", "loki", "grafana")})
        claims = resources(objects, "PersistentVolumeClaim")
        self.assertEqual(set(claims), {"reka-backup-status", "reka-tempo-data", "reka-loki-data", "reka-grafana-data"})
        for role, memory, storage in (("telemetry", "256Mi", None), ("tempo", "512Mi", "4Gi"), ("loki", "512Mi", "8Gi"), ("grafana", "256Mi", "1Gi")):
            with self.subTest(role=role):
                container = deployments["reka-" + role]["spec"]["template"]["spec"]["containers"][0]
                self.assertEqual(container["resources"], {"requests": {"cpu": "50m", "memory": "64Mi"}, "limits": {"cpu": "500m", "memory": memory}})
                if storage:
                    self.assertEqual(claims["reka-" + role + "-data"]["spec"]["resources"]["requests"]["storage"], storage)
        gateway = config.gateway()
        self.assertEqual(gateway["service"]["pipelines"]["traces"]["exporters"], ["otlp_http/tempo"])
        self.assertEqual(gateway["service"]["pipelines"]["logs"]["exporters"], ["otlp_http/loki"])
        self.assertEqual(gateway["exporters"]["otlp_http/tempo"]["endpoint"], "http://reka-tempo:4318")
        self.assertEqual(gateway["exporters"]["otlp_http/loki"]["endpoint"], "http://reka-loki:3100/otlp")

    def test_native_sidecars_preserve_application_health_and_shutdown(self):
        baseline = resources(render.render(configured("none")), "Deployment")
        for mode in ("local", "cloud"):
            deployments = resources(render.render(configured(mode)), "Deployment")
            for role in SERVICES:
                with self.subTest(mode=mode, role=role):
                    name = "reka-" + role
                    pod = deployments[name]["spec"]["template"]["spec"]
                    original = baseline[name]["spec"]["template"]["spec"]
                    self.assertFalse(pod["automountServiceAccountToken"])
                    self.assertEqual(pod["terminationGracePeriodSeconds"], original["terminationGracePeriodSeconds"])
                    self.assertEqual(pod["securityContext"], original["securityContext"])
                    agent, = pod["initContainers"]
                    self.assertEqual(agent["restartPolicy"], "Always")
                    for probe in ("startupProbe", "readinessProbe", "livenessProbe"):
                        self.assertNotIn(probe, agent)
                        self.assertEqual(pod["containers"][0][probe], original["containers"][0][probe])
                    self.assertTrue(agent["securityContext"]["readOnlyRootFilesystem"])
                    self.assertFalse(agent["securityContext"]["allowPrivilegeEscalation"])
                    self.assertEqual(agent["resources"]["limits"]["memory"], "128Mi")
                    env = {entry["name"]: entry.get("value") for entry in pod["containers"][0]["env"]}
                    self.assertEqual(env["OTEL_METRICS_EXPORTER"], "none")
                    self.assertEqual(env["OTEL_SOCKET"], "/run/reka/telemetry/otel.sock")
                    self.assertNotIn("OTEL_CLOUD_AUTHORIZATION", json.dumps(pod))

    def test_cloud_has_only_collectors_and_gateway_credential_reference(self):
        objects = render.render(configured("cloud"))
        deployments = resources(objects, "Deployment")
        self.assertEqual(set(deployments), {"reka-" + role for role in (*SERVICES, "cloudflared", "telemetry")})
        self.assertEqual(set(resources(objects, "PersistentVolumeClaim")), {"reka-backup-status"})
        self.assertFalse(resources(objects, "Secret"))
        for backend in ("tempo", "loki", "grafana"):
            self.assertNotIn("reka-" + backend, json.dumps(objects))
        gateway = deployments["reka-telemetry"]["spec"]["template"]["spec"]
        self.assertFalse(gateway["automountServiceAccountToken"])
        self.assertTrue(gateway["securityContext"]["runAsNonRoot"])
        container, = gateway["containers"]
        self.assertTrue(container["securityContext"]["readOnlyRootFilesystem"])
        authorization, = [entry for entry in container["env"] if entry["name"] == "OTEL_CLOUD_AUTHORIZATION"]
        self.assertEqual(authorization["valueFrom"]["secretKeyRef"], {"name": "reka-telemetry-cloud", "key": "authorization"})
        self.assertNotIn("value", authorization)
        configmap = resources(objects, "ConfigMap")["reka-telemetry"]
        self.assertEqual(json.loads(configmap["data"]["config.json"]), config.gateway(cloud_endpoint=CLOUD_ENDPOINT))

    def test_cloud_export_scrubs_pii_uses_tls_and_bounds_backpressure(self):
        agent = config.agent()
        gateway = config.gateway(cloud_endpoint=CLOUD_ENDPOINT)
        self.assertEqual(gateway["receivers"], config.gateway()["receivers"])
        self.assertTrue(gateway["receivers"]["otlp"]["protocols"]["http"]["tls"]["client_ca_file"])
        self.assertEqual(set(gateway["exporters"]), {"otlp_http/cloud"})
        exporter = gateway["exporters"]["otlp_http/cloud"]
        self.assertEqual(exporter["endpoint"], CLOUD_ENDPOINT)
        self.assertEqual(exporter["headers"], {"Authorization": "${env:OTEL_CLOUD_AUTHORIZATION}"})
        self.assertFalse(exporter["tls"].get("insecure", False))
        self.assertFalse(exporter["tls"].get("insecure_skip_verify", False))
        self.assertEqual(exporter["sending_queue"], agent["exporters"]["otlp_http"]["sending_queue"])
        self.assertEqual(exporter["timeout"], "3s")
        self.assertEqual(exporter["retry_on_failure"]["max_elapsed_time"], "30s")
        for processor in ("filter/private_events", "transform/privacy"):
            self.assertEqual(gateway["processors"][processor], agent["processors"][processor])
        for signal in ("traces", "logs"):
            pipeline = gateway["service"]["pipelines"][signal]
            self.assertEqual(pipeline["processors"], agent["service"]["pipelines"][signal]["processors"])
            self.assertEqual(pipeline["exporters"], ["otlp_http/cloud"])

    def test_cloud_gateway_egress_is_dns_and_public_https_only(self):
        policies = resources(render.render(configured("cloud")), "NetworkPolicy")
        gateway = policies["observability-telemetry"]["spec"]
        dns, internet = gateway["egress"]
        self.assertEqual({(port["protocol"], port["port"]) for port in dns["ports"]}, {("UDP", 53), ("TCP", 53)})
        self.assertEqual(dns["to"][0]["podSelector"]["matchLabels"], {"k8s-app": "kube-dns"})
        self.assertEqual(internet["ports"], [{"protocol": "TCP", "port": 443}])
        blocks = {peer["ipBlock"]["cidr"]: set(peer["ipBlock"]["except"]) for peer in internet["to"]}
        self.assertEqual(blocks, {"0.0.0.0/0": {"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "127.0.0.0/8"}, "::/0": {"fc00::/7", "fe80::/10", "::1/128"}})
        ingress = gateway["ingress"]
        self.assertEqual({rule["from"][0]["podSelector"]["matchLabels"]["app"] for rule in ingress}, {"reka-" + role for role in SERVICES})
        for rule in ingress:
            self.assertEqual(rule["ports"], [{"protocol": "TCP", "port": 4318}])
        local = resources(render.render(configured("local")), "NetworkPolicy")["observability-telemetry"]["spec"]
        self.assertEqual(gateway["ingress"], local["ingress"])
        self.assertNotIn("ipBlock", json.dumps(local["egress"]))

    def test_no_metrics_backend_or_public_observability_ingress(self):
        for mode in ("local", "cloud"):
            with self.subTest(mode=mode):
                objects = render.render(configured(mode))
                text = json.dumps(objects).lower()
                self.assertNotIn("prometheus", text)
                self.assertNotIn("alertmanager", text)
                for service in resources(objects, "Service").values():
                    self.assertNotIn(service["spec"].get("type"), ("NodePort", "LoadBalancer"))
                for policy in resources(objects, "NetworkPolicy").values():
                    if policy["metadata"]["name"] == "observability-grafana":
                        self.assertEqual(policy["spec"]["ingress"], [])
        self.assertEqual({source["type"] for source in config.datasources()["datasources"]}, {"tempo", "loki"})
        self.assertEqual(set(config.agent()["service"]["pipelines"]), {"logs", "traces"})

    def test_agent_retains_bounded_authenticated_export_and_private_logs(self):
        agent = config.agent()
        self.assertEqual(agent["exporters"]["otlp_http"]["sending_queue"]["queue_size"], 64)
        for exporter in agent["exporters"].values():
            self.assertNotIn("insecure_skip_verify", exporter["tls"])
        statements = " ".join(config.privacy()["log_statements"][1]["statements"])
        for sensitive in ("transcript", "token", "audio", '"error"'):
            self.assertNotIn(sensitive, statements)
        self.assertIn("set(body, attributes)", statements)
        self.assertEqual(agent["processors"]["filter/private_events"]["trace_conditions"][0]["context"], "spanevent")

    def test_mode_validation_rejects_typos_and_legacy_boolean(self):
        for mode in (True, False, None, 1, "enabled", "Cloud", "", []):
            with self.subTest(mode=mode):
                release = configured("none")
                release["observability"]["mode"] = mode
                with self.assertRaisesRegex(ValueError, "observability.mode"):
                    render.render(release)
        for enabled in (True, False):
            with self.subTest(enabled=enabled):
                release = configured("none")
                release["observability"]["enabled"] = enabled
                with self.assertRaisesRegex(ValueError, "observability.mode"):
                    render.render(release)

    def test_memory_and_image_requirements_follow_mode(self):
        for mode, memory in (("local", 8), ("cloud", 4)):
            with self.subTest(mode=mode):
                release = configured(mode)
                release["host_memory_gib"] = memory - 1
                with self.assertRaisesRegex(ValueError, "host_memory_gib"):
                    render.render(release)
                release["host_memory_gib"] = memory
                for role in release["observability"]["images"]:
                    pinned = release["observability"]["images"][role]
                    release["observability"]["images"][role] = "registry.test/" + role + ":latest"
                    with self.subTest(role=role), self.assertRaisesRegex(ValueError, role):
                        render.render(release)
                    release["observability"]["images"][role] = pinned
        release = configured("cloud")
        release.pop("host_memory_gib")
        render.render(release)
        release["observability"]["images"]["loki"] = "unused:latest"
        render.render(release)
        release["observability"].pop("images")
        with self.assertRaisesRegex(ValueError, "collector"):
            render.render(release)

    def test_cloud_requires_safe_https_otlp_base_endpoint(self):
        invalid = (
            None, "", "http://otlp.example.com", "https:///otlp",
            "https://user:password@otlp.example.com", "https://otlp.example.com:4318",
            "https://otlp.example.com?token=secret", "https://otlp.example.com#fragment",
            "https://${env:OTLP_HOST}/otlp", "https://otlp.example.com/${env:SECRET}",
            "https://otlp.example.com/\nsecret", "https://otlp.example.com/otlp\x7f",
            "https://otlp.example.com/otlp%", "https://otlp.example.com/otlp%zz",
        )
        for endpoint in invalid:
            with self.subTest(endpoint=endpoint):
                release = configured("cloud")
                release["observability"]["cloud"]["endpoint"] = endpoint
                with self.assertRaisesRegex(ValueError, "endpoint"):
                    render.render(release)
        release = configured("cloud")
        release["observability"].pop("cloud")
        with self.assertRaisesRegex(ValueError, "endpoint"):
            render.render(release)
        for endpoint in ("https://otlp.example.com", CLOUD_ENDPOINT, "https://otlp.example.com:443/otlp", "https://otlp.example.com/team%20one/otlp"):
            with self.subTest(endpoint=endpoint):
                release = configured("cloud")
                release["observability"]["cloud"]["endpoint"] = endpoint
                render.render(release)

    def test_initialization_does_not_start_observability(self):
        baseline = render.render(configured("none"), "initialize")
        for mode in ("local", "cloud"):
            with self.subTest(mode=mode):
                self.assertEqual(render.render(configured(mode), "initialize"), baseline)


if __name__ == "__main__":
    unittest.main()
