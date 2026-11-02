import importlib.util
import json
from pathlib import Path
import unittest

from test_render import configuration, render

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("otel_config_test", ROOT / "observability/config.py")
config = importlib.util.module_from_spec(spec)
spec.loader.exec_module(config)


def enabled():
    c = configuration()
    c["host_memory_gib"] = 12
    c["observability"]["enabled"] = True
    c["observability"]["images"] = {role: "registry.test/" + role + "@sha256:" + "2" * 64 for role in c["observability"]["images"]}
    return c


class ObservabilityTests(unittest.TestCase):
    def test_native_sidecars_do_not_gate_application_health(self):
        deployments = [o for o in render.render(enabled()) if o["kind"] == "Deployment"]
        for d in deployments:
            role = d["metadata"]["name"].removeprefix("reka-")
            if role not in ("core", "llm", "whisper", "commerce"):
                continue
            pod = d["spec"]["template"]["spec"]
            self.assertFalse(pod["automountServiceAccountToken"])
            agent, = pod["initContainers"]
            self.assertEqual(agent["restartPolicy"], "Always")
            self.assertNotIn("readinessProbe", agent)
            self.assertTrue(agent["securityContext"]["readOnlyRootFilesystem"])
            env = {x["name"]: x.get("value") for x in pod["containers"][0]["env"]}
            self.assertEqual(env["OTEL_METRICS_EXPORTER"], "none")
            self.assertEqual(env["OTEL_SOCKET"], "/run/reka/telemetry/otel.sock")

    def test_no_metrics_backend_or_public_observability_ingress(self):
        objects = render.render(enabled())
        text = json.dumps(objects).lower()
        self.assertNotIn("prometheus", text)
        self.assertNotIn("alertmanager", text)
        for o in objects:
            if o["kind"] == "Service":
                self.assertNotIn(o["spec"].get("type"), ("NodePort", "LoadBalancer"))
            if o["kind"] == "NetworkPolicy" and o["metadata"]["name"] == "observability-grafana":
                self.assertEqual(o["spec"]["ingress"], [])
        self.assertEqual({d["type"] for d in config.datasources()["datasources"]}, {"tempo", "loki"})
        self.assertEqual(set(config.agent()["service"]["pipelines"]), {"logs", "traces"})

    def test_bounded_authenticated_export_and_private_logs(self):
        agent, gateway = config.agent(), config.gateway()
        self.assertEqual(agent["exporters"]["otlp_http"]["sending_queue"]["queue_size"], 64)
        self.assertTrue(gateway["receivers"]["otlp"]["protocols"]["http"]["tls"]["client_ca_file"])
        for exporter in agent["exporters"].values():
            self.assertNotIn("insecure_skip_verify", exporter["tls"])
        filters = config.privacy()
        statements = " ".join(filters["log_statements"][1]["statements"])
        for sensitive in ("transcript", "token", "audio", '"error"'):
            self.assertNotIn(sensitive, statements)
        self.assertIn("set(body, attributes)", statements)
        self.assertEqual(agent["processors"]["filter/private_events"]["trace_conditions"][0]["context"], "spanevent")

    def test_sizing_and_immutable_observability_images(self):
        for mutate in (lambda c: c.update(host_memory_gib=4), lambda c: c["observability"]["images"].update(loki="grafana/loki:latest")):
            c = enabled();mutate(c)
            with self.assertRaises(ValueError):
                render.render(c)


if __name__ == "__main__":
    unittest.main()
