#!/usr/bin/env python3
"""Disposable local stack test, including a Collector crash/restart; no cloud calls."""
import importlib.util
import json
import os
from pathlib import Path
import secrets
import subprocess
import tempfile

HERE = Path(__file__).resolve().parent
WORKSPACE = HERE.parents[1]
spec = importlib.util.spec_from_file_location("reka_local_observability", HERE / "local.py")
local = importlib.util.module_from_spec(spec)
spec.loader.exec_module(local)


def main():
    project = "reka-otel-check-" + secrets.token_hex(4)
    with tempfile.TemporaryDirectory(prefix=project + "-") as directory:
        work = Path(directory)
        env = {**os.environ, "CGO_ENABLED": "0", "GOWORK": str(WORKSPACE / "go.work")}
        subprocess.run(["go", "build", "-o", str(work / "pki-tool"), "./reka-platform/cmd/pki"], cwd=WORKSPACE, env=env, check=True)
        subprocess.run([str(work / "pki-tool"), "--out", str(work / "pki")], check=True)
        subprocess.run(["go", "build", "-o", str(work / "smoke"), str(HERE / "smoke.go")], env=env, check=True)
        # Temporary directory traversal is needed only for the non-secret fixture
        # binary/config mounts. PKI files remain private and copy through init.
        work.chmod(0o755)
        password = work / "password";password.write_text(secrets.token_urlsafe(32));password.chmod(0o600)
        image = os.getenv("REKA_COLLECTOR_TEST_IMAGE", "ghcr.io/aleemkin/reka-collector:workspace")
        data = local.render(work, work / "pki", password, image, 0)
        compose = ["docker", "compose", "--env-file", "/dev/null", "-p", project, "-f", str(work / "compose.json")]
        def run(*args):
            subprocess.run(compose + list(args), check=True)
        def smoke():
            mounts = []
            for role in ("core", "llm", "whisper", "commerce"):
                for kind in ("run", "logs"):
                    mounts += ["-v", project + "_" + role + "-" + kind + ":/agents/" + role + "/" + kind + (":ro" if kind == "run" else "")]
            subprocess.run(["docker", "run", "--rm", "--network", project + "_observability", "--user", "10001:10001", "--cap-drop", "ALL", "--security-opt", "no-new-privileges", "-v", str(work / "smoke") + ":/smoke:ro", "-v", project + "_grafana-password:/grafana-secret:ro", "-v", project + "_core-tls:/client-tls:ro", *mounts, "busybox:1.37.0", "/smoke"], check=True)
        try:
            run("config", "--quiet")
            run("up", "-d")
            for name in ("agent-core", "reka-telemetry"):
                run("exec", "-T", name, "/otelcol-contrib", "validate", "--config=/etc/config.json")
            smoke()
            run("kill", "-s", "SIGKILL", "agent-core")
            run("restart", "agent-core")
            smoke()
        except Exception:
            run("logs", "--tail", "100")
            raise
        finally:
            run("down", "--volumes", "--remove-orphans")


if __name__ == "__main__":
    main()
