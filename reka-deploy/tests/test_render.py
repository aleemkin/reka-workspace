import importlib.util
import json
from pathlib import Path
import unittest

ROOT = Path(__file__).resolve().parents[1]
spec = importlib.util.spec_from_file_location("render", ROOT / "k3s/render.py")
render = importlib.util.module_from_spec(spec)
spec.loader.exec_module(render)


def configuration():
    c = json.loads((ROOT / "release.example.json").read_text())
    c.update(cloudflare_account_id="a" * 32, tunnel_id="11111111-1111-4111-8111-111111111111", gemini_project="test-project")
    c["models"] = dict.fromkeys(("starter", "balanced", "flagship"), "test-model")
    c["images"] = {k: "registry.test/reka-" + k + "@sha256:" + "1" * 64 for k in c["images"]}
    return c


class RenderTests(unittest.TestCase):
    def test_independent_deployments_private_services_and_tls(self):
        objects = render.render(configuration())
        deployments = {o["metadata"]["name"]: o for o in objects if o["kind"] == "Deployment"}
        self.assertEqual(set(deployments), {"reka-core", "reka-llm", "reka-whisper", "reka-commerce", "reka-cloudflared"})
        for d in deployments.values():
            p = d["spec"]["template"]["spec"]
            self.assertFalse(p["automountServiceAccountToken"])
            self.assertEqual(len(p["containers"]), 1)
            self.assertTrue(p["containers"][0]["securityContext"]["readOnlyRootFilesystem"])
            self.assertFalse(p.get("hostNetwork", False))
        for s in (o for o in objects if o["kind"] == "Service"):
            self.assertNotIn(s["spec"].get("type"), ("NodePort", "LoadBalancer"))
            self.assertTrue(all("nodePort" not in p for p in s["spec"]["ports"]))
        for role in ("llm", "whisper", "commerce"):
            s = next(o for o in objects if o["kind"] == "Service" and o["metadata"]["name"] == "reka-" + role)
            self.assertEqual(s["spec"]["clusterIP"], "None")

    def test_inference_does_not_receive_database_or_local_models(self):
        for d in render.render(configuration()):
            if d["kind"] != "Deployment" or d["metadata"]["name"] not in ("reka-llm", "reka-whisper"):
                continue
            text = json.dumps(d)
            for forbidden in ("reka-database", "DATABASE_URL", "ggml", "model-pvc", "WHISPER_SOCKET"):
                self.assertNotIn(forbidden, text)

    def test_tunnel_exact_hostname_origin_verified_and_no_fallback(self):
        cm = next(o for o in render.render(configuration()) if o["kind"] == "ConfigMap" and o["metadata"]["name"] == "reka-tunnel")
        cfg = json.loads(cm["data"]["config.json"])
        self.assertEqual(cfg["ingress"][0]["hostname"], "reka.aleemk.in")
        self.assertEqual(cfg["loglevel"],"fatal")
        self.assertEqual(cfg["ingress"][-1]["service"], "http_status:404")
        origin = cfg["ingress"][0]["originRequest"]
        self.assertTrue(origin["caPool"])
        self.assertNotIn("noTLSVerify", origin)

    def test_admission_defaults_not_multiplied_by_replicas(self):
        c = configuration()
        c["replicas"]["core"] = 2
        d = next(o for o in render.render(c) if o["kind"] == "Deployment" and o["metadata"]["name"] == "reka-core")
        env = {x["name"]: x.get("value") for x in d["spec"]["template"]["spec"]["containers"][0]["env"]}
        self.assertEqual(env["AUDIO_CONCURRENCY"], "2")
        self.assertEqual(env["AUDIO_PER_TENANT"], "1")

    def test_project_quota_allowlist_and_overrides(self):
        c = configuration()
        c["gemini_projects"] = ["one", "two"]
        c["gemini_project_model_quotas"] = {"one": {"test-model": {"rpm": 10}}}
        d = next(o for o in render.render(c) if o["kind"] == "Deployment" and o["metadata"]["name"] == "reka-commerce")
        env = {x["name"]: x.get("value") for x in d["spec"]["template"]["spec"]["containers"][0]["env"]}
        self.assertEqual(json.loads(env["GEMINI_PROJECTS_JSON"]), ["one", "two"])
        self.assertEqual(json.loads(env["GEMINI_PROJECT_MODEL_QUOTAS_JSON"]), c["gemini_project_model_quotas"])
        c["gemini_projects"] = ["one", "one"]
        with self.assertRaises(ValueError):
            render.render(c)

    def test_connection_budget_includes_rolling_surge(self):
        c = configuration()
        c["max_replicas"]["core"] = 3
        c["max_replicas"]["commerce"] = 3
        with self.assertRaises(ValueError):
            render.render(c)

    def test_mutable_image_and_bad_identity_rejected(self):
        for field, value in (("hostname", "evil.example"), ("cloudflare_account_id", "not-an-account"), ("cloudflare_daily_audio_minutes",0)):
            c = configuration()
            c[field] = value
            with self.assertRaises(ValueError):
                render.render(c)
        c = configuration()
        c["images"]["core"] = "reka:latest"
        with self.assertRaises(ValueError):
            render.render(c)

    def test_network_default_deny_and_bounded_backups(self):
        objects = render.render(configuration())
        deny = next(o for o in objects if o["kind"] == "NetworkPolicy" and o["metadata"]["name"] == "default-deny")
        self.assertEqual(deny["spec"]["ingress"], [])
        jobs = [o for o in objects if o["kind"] == "CronJob"]
        self.assertEqual({j["spec"]["schedule"] for j in jobs}, {"0 */12 * * *", "0 3 * * 0", "15 * * * *"})
        for j in jobs:
            self.assertEqual(j["spec"]["concurrencyPolicy"], "Forbid")
            self.assertEqual(j["spec"]["jobTemplate"]["spec"]["activeDeadlineSeconds"], 14400)

    def test_initialization_separate_and_scaling_opt_in(self):
        c = configuration()
        initial = render.render(c, "initialize")
        self.assertTrue(any(o["kind"] == "Job" for o in initial))
        self.assertFalse(any(o["kind"] == "Deployment" for o in initial))
        self.assertFalse(any(o["kind"] == "HorizontalPodAutoscaler" for o in render.render(c)))
        c["autoscaling_enabled"] = True
        with self.assertRaises(ValueError):
            render.render(c)
        c["scaling_validation_passed"]=True
        self.assertEqual(sum(o["kind"] == "HorizontalPodAutoscaler" for o in render.render(c)), 4)


if __name__ == "__main__":
    unittest.main()
