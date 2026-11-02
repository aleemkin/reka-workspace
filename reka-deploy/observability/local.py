#!/usr/bin/env python3
"""Render a local Grafana/Tempo/Loki lab using only workspace files and test data."""
import argparse
import importlib.util
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location("reka_otel_config", ROOT / "config.py")
config = importlib.util.module_from_spec(spec)
spec.loader.exec_module(config)
VERSIONS = {"tempo": "grafana/tempo:2.10.10", "loki": "grafana/loki:3.6.19", "grafana": "grafana/grafana:13.2.4"}


def render(directory, pki, password_file, collector_image="ghcr.io/aleemkin/reka-collector:workspace", port=3000):
    directory, pki, password_file = Path(directory).resolve(), Path(pki).resolve(), Path(password_file).resolve()
    directory.mkdir(parents=True, exist_ok=True)
    config.write(directory)
    for name in ("tempo.yaml", "loki.yaml"):
        (directory / name).write_text((ROOT / name).read_text())
    for relative, name in [("grafana/provisioning/dashboards/dashboards.yaml", "dashboards.yaml"), ("grafana/provisioning/alerting/rules.json", "rules.yaml")]:
        (directory / name).write_text((ROOT / relative).read_text())
    services, volumes, init_mounts, initialize = {}, {}, [], []
    def volume(name, path):
        volumes[name] = {}
        target = "/state/" + name
        init_mounts.append(name + ":" + target)
        initialize.append("mkdir -p '" + target + "'; chown 10001:10001 '" + target + "'; chmod 0770 '" + target + "'")
        return name + ":" + path
    def base(image):
        return {"image": image, "user": "10001:10001", "read_only": True, "cap_drop": ["ALL"], "security_opt": ["no-new-privileges:true"], "networks": ["observability"], "depends_on": {"init": {"condition": "service_completed_successfully"}}, "tmpfs": ["/tmp:uid=10001,gid=10001,mode=0700,size=32m"], "restart": "unless-stopped"}
    def config_file(name, path):
        return str(directory / name) + ":" + path + ":ro"
    def cert(role):
        target = "/state/" + role + "-tls"
        volumes[role + "-tls"] = {}
        init_mounts.extend([role + "-tls:" + target, str(pki / role) + ":/source/" + role + ":ro"])
        initialize.append("cp /source/" + role + "/tls.crt /source/" + role + "/tls.key '" + target + "/'; cp /source/ca.crt '" + target + "/'; chown -R 10001:10001 '" + target + "'; chmod 0770 '" + target + "'; chmod 0440 '" + target + "'/*")
        return role + "-tls:/etc/rpc:ro"
    init_mounts.append(str(pki / "ca.crt") + ":/source/ca.crt:ro")
    for role in ("core", "llm", "whisper", "commerce"):
        s = base(collector_image)
        s.update(environment={"OTEL_SOCKET": "/run/reka/telemetry/otel.sock", "APP_SERVICE": "reka-" + role, "OTEL_GATEWAY": "https://reka-telemetry:4318"}, command=["--config=/etc/config.json"], mem_limit="128m")
        s["volumes"] = [config_file("agent.json", "/etc/config.json"), cert(role), volume(role + "-run", "/run/reka"), volume(role + "-logs", "/var/log/reka"), volume(role + "-state", "/var/lib/otelcol")]
        services["agent-" + role] = s
    s = base(collector_image)
    s.update(entrypoint=["/otelcol-contrib"], command=["--config=/etc/config.json"], volumes=[config_file("gateway.json", "/etc/config.json"), cert("telemetry")], mem_limit="256m")
    services["reka-telemetry"] = s
    for role in ("tempo", "loki"):
        s = base(VERSIONS[role]);s.update(command=["-config.file=/etc/config.yaml"], volumes=[config_file(role + ".yaml", "/etc/config.yaml"), volume(role + "-data", "/var/" + role)], mem_limit="512m")
        services["reka-" + role] = s
    s = base(VERSIONS["grafana"])
    volumes["grafana-password"] = {}
    init_mounts.extend([str(password_file) + ":/source/grafana-password:ro", "grafana-password:/state/grafana-password"])
    initialize.append("cp /source/grafana-password /state/grafana-password/password; chown -R 10001:10001 /state/grafana-password; chmod 0770 /state/grafana-password; chmod 0440 /state/grafana-password/password")
    s.update(environment={"GF_SECURITY_ADMIN_PASSWORD__FILE": "/run/secrets/password", "GF_AUTH_ANONYMOUS_ENABLED": "false", "GF_PLUGINS_PREINSTALL_DISABLED": "true", "GF_PLUGINS_PREINSTALL_AUTO_UPDATE": "false", "GF_PLUGINS_PUBLIC_KEY_RETRIEVAL_DISABLED": "true", "GF_USERS_ALLOW_SIGN_UP": "false", "GF_ANALYTICS_REPORTING_ENABLED": "false", "GF_ANALYTICS_CHECK_FOR_UPDATES": "false", "GF_PLUGINS_CHECK_FOR_UPDATES": "false", "GF_LOG_MODE": "console"}, ports=["127.0.0.1:" + str(port) + ":3000"], mem_limit="256m")
    s["networks"].append("ui")
    s["volumes"] = ["grafana-password:/run/secrets:ro", volume("grafana-data", "/var/lib/grafana"), config_file("datasources.json", "/etc/grafana/provisioning/datasources/sources.yaml"), config_file("dashboards.yaml", "/etc/grafana/provisioning/dashboards/dashboards.yaml"), config_file("dashboard.json", "/var/lib/grafana/dashboards/operations.json"), config_file("rules.yaml", "/etc/grafana/provisioning/alerting/rules.yaml")]
    services["reka-grafana"] = s
    services["init"] = {"image": "busybox:1.37.0", "user": "0:0", "network_mode": "none", "read_only": True, "security_opt": ["no-new-privileges:true"], "command": ["sh", "-ec", "\n".join(initialize)], "volumes": init_mounts, "restart": "no"}
    data = {"services": services, "volumes": volumes, "networks": {"observability": {"internal": True}, "ui": {}}}
    (directory / "compose.json").write_text(json.dumps(data, indent=2) + "\n")
    return data


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--directory", type=Path, required=True)
    p.add_argument("--pki", type=Path, required=True)
    p.add_argument("--password-file", type=Path, required=True)
    p.add_argument("--collector-image", default="ghcr.io/aleemkin/reka-collector:workspace")
    p.add_argument("--port", type=int, default=3000)
    a = p.parse_args()
    if not 0 <= a.port <= 65535:
        p.error("invalid loopback port")
    render(a.directory, a.pki, a.password_file, a.collector_image, a.port)
    print("Local observability configuration written; start with docker compose -f <directory>/compose.json up -d")
