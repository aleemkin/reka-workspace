"""Optional local OpenTelemetry, Grafana, Tempo and Loki; no metrics database."""
import importlib.util
import json
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parents[1] / "observability"
spec = importlib.util.spec_from_file_location("reka_observability_config", ROOT / "config.py")
config = importlib.util.module_from_spec(spec)
spec.loader.exec_module(config)
ROLES = ("collector", "grafana", "tempo", "loki")


def validate(c):
    o = c.get("observability", {})
    if type(o.get("enabled", False)) is not bool:
        raise ValueError("observability.enabled must be boolean")
    if not o.get("enabled", False):
        return
    for role in ROLES:
        if not re.fullmatch(r"[a-zA-Z0-9./:_-]+@sha256:[a-f0-9]{64}", o.get("images", {}).get(role, "")):
            raise ValueError("observability " + role + " must be pinned by digest")
    if c.get("host_memory_gib", 4) < 8:
        raise ValueError("local observability requires an explicitly sized host_memory_gib of at least 8")


def attach(c, resources, resource, pod):
    """Attach native Collector sidecars, then add private single-node backends."""
    validate(c)
    if not c.get("observability", {}).get("enabled", False):
        return []
    images = c["observability"]["images"]
    result = []
    def cm(name, data):
        result.append(resource("ConfigMap", name, data={key: value if isinstance(value, str) else json.dumps(value) for key, value in data.items()}))
    cm("reka-telemetry-agent", {"config.json": config.agent()})
    cm("reka-telemetry", {"config.json": config.gateway()})
    for r in resources:
        if r["kind"] != "Deployment" or r["metadata"]["name"] not in {"reka-" + v for v in ("core", "llm", "whisper", "commerce")}:
            continue
        role = r["metadata"]["name"].removeprefix("reka-")
        p = r["spec"]["template"]["spec"]
        ctr = p["containers"][0]
        ctr["env"] += [{"name": k, "value": v} for k, v in {"OTEL_SOCKET": "/run/reka/telemetry/otel.sock", "OTEL_METRICS_EXPORTER": "none", "LOG_PATH": "/var/log/reka/app.log"}.items()]
        p["volumes"] += [{"name": "otel-run", "emptyDir": {"sizeLimit": "8Mi"}}, {"name": "otel-logs", "emptyDir": {"sizeLimit": "48Mi"}}, {"name": "otel-state", "emptyDir": {"sizeLimit": "64Mi"}}, {"name": "otel-config", "configMap": {"name": "reka-telemetry-agent"}}]
        mounts = [{"name": "otel-run", "mountPath": "/run/reka"}, {"name": "otel-logs", "mountPath": "/var/log/reka"}]
        ctr["volumeMounts"] += mounts
        # Starting/failing a collector never gates application readiness/liveness.
        # A native sidecar remains available while the main service drains.
        p.setdefault("initContainers", []).append({"name": "telemetry", "restartPolicy": "Always", "image": images["collector"], "args": ["--config=/etc/otel/config.json"],
            "env": [{"name": "OTEL_SOCKET", "value": "/run/reka/telemetry/otel.sock"}, {"name": "APP_SERVICE", "value": "reka-" + role}, {"name": "OTEL_GATEWAY", "value": "https://reka-telemetry:4318"}, {"name": "GOMEMLIMIT", "value": "96MiB"}],
            "securityContext": {"allowPrivilegeEscalation": False, "readOnlyRootFilesystem": True, "capabilities": {"drop": ["ALL"]}},
            "resources": {"requests": {"cpu": "20m", "memory": "48Mi"}, "limits": {"cpu": "200m", "memory": "128Mi"}},
            "volumeMounts": mounts + [{"name": "otel-state", "mountPath": "/var/lib/otelcol"}, {"name": "otel-config", "mountPath": "/etc/otel", "readOnly": True}, {"name": "rpc", "mountPath": "/etc/rpc", "readOnly": True}]})
    cm("reka-tempo", {"config.yaml": (ROOT / "tempo.yaml").read_text()})
    cm("reka-loki", {"config.yaml": (ROOT / "loki.yaml").read_text()})
    cm("reka-grafana", {"datasources.yaml": config.datasources(), "dashboards.yaml": (ROOT / "grafana/provisioning/dashboards/dashboards.yaml").read_text(), "operations.json": config.dashboard(), "rules.yaml": json.loads((ROOT / "grafana/provisioning/alerting/rules.json").read_text())})

    def mount(p, name, source, target):
        p["volumes"].append({"name": name, **source})
        p["containers"][0]["volumeMounts"].append({"name": name, "mountPath": target, "readOnly": "configMap" in source or "secret" in source})

    for role, port, memory, size in [("telemetry", 4318, 256, None), ("tempo", 3200, 512, "4Gi"), ("loki", 3100, 512, "8Gi"), ("grafana", 3000, 256, "1Gi")]:
        p = pod(role, images["collector" if role == "telemetry" else role], {"GOMEMLIMIT": str(memory * 3 // 4) + "MiB"})
        ctr = p["containers"][0]
        ctr["resources"] = {"requests": {"cpu": "50m", "memory": "64Mi"}, "limits": {"cpu": "500m", "memory": str(memory) + "Mi"}}
        if role == "telemetry":
            ctr["command"] = ["/otelcol-contrib"]
            ctr["args"] = ["--config=/etc/config/config.json"]
            mount(p, "config", {"configMap": {"name": "reka-telemetry"}}, "/etc/config")
            mount(p, "rpc", {"secret": {"secretName": "reka-telemetry-tls", "defaultMode": 0o440}}, "/etc/rpc")
        elif role in ("tempo", "loki"):
            ctr["args"] = ["-config.file=/etc/config/config.yaml"]
            mount(p, "config", {"configMap": {"name": "reka-" + role}}, "/etc/config")
            ctr["readinessProbe"] = {"httpGet": {"path": "/ready", "port": port}, "periodSeconds": 10}
        else:
            ctr["env"] += [{"name": k, "value": v} for k, v in {"GF_PATHS_DATA": "/var/lib/grafana", "GF_PATHS_LOGS": "/tmp", "GF_PATHS_PLUGINS": "/var/lib/grafana/plugins", "GF_SECURITY_ADMIN_USER": "admin", "GF_PLUGINS_PREINSTALL_DISABLED": "true", "GF_PLUGINS_PREINSTALL_AUTO_UPDATE": "false", "GF_PLUGINS_PUBLIC_KEY_RETRIEVAL_DISABLED": "true", "GF_USERS_ALLOW_SIGN_UP": "false", "GF_AUTH_ANONYMOUS_ENABLED": "false", "GF_ANALYTICS_REPORTING_ENABLED": "false", "GF_ANALYTICS_CHECK_FOR_UPDATES": "false", "GF_SECURITY_ADMIN_PASSWORD__FILE": "/etc/grafana-secret/admin-password"}.items()]
            mount(p, "password", {"secret": {"secretName": "reka-grafana", "defaultMode": 0o440}}, "/etc/grafana-secret")
            for name, key, target in [("datasources", "datasources.yaml", "/etc/grafana/provisioning/datasources"), ("dashboards", "dashboards.yaml", "/etc/grafana/provisioning/dashboards"), ("dashboard", "operations.json", "/var/lib/grafana/dashboards"), ("alerts", "rules.yaml", "/etc/grafana/provisioning/alerting")]:
                mount(p, name, {"configMap": {"name": "reka-grafana", "items": [{"key": key, "path": key}]}}, target)
            ctr["readinessProbe"] = {"httpGet": {"path": "/api/health", "port": port}, "periodSeconds": 10}
        if size:
            name = "reka-" + role + "-data"
            result.append(resource("PersistentVolumeClaim", name, {"accessModes": ["ReadWriteOnce"], "resources": {"requests": {"storage": size}}}))
            mount(p, "storage", {"persistentVolumeClaim": {"claimName": name}}, "/var/lib/grafana" if role == "grafana" else "/var/" + role)
        dep = resource("Deployment", "reka-" + role, {"replicas": 1, "strategy": {"type": "Recreate"}, "selector": {"matchLabels": {"app": "reka-" + role}}, "template": {"metadata": {"labels": {"app": "reka-" + role}}, "spec": p}})
        dep["apiVersion"] = "apps/v1"
        result.append(dep)
        ports = [{"name": "http", "port": port, "targetPort": port}]
        if role == "tempo":
            ports.append({"name": "otlp", "port": 4318, "targetPort": 4318})
        result.append(resource("Service", "reka-" + role, {"selector": {"app": "reka-" + role}, "ports": ports}))

    def peer(role, port):
        return {"podSelector": {"matchLabels": {"app": "reka-" + role}}}
    # The existing namespace deny policy also covers all observability pods.
    for role in ("core", "llm", "whisper", "commerce"):
        n = resource("NetworkPolicy", "telemetry-egress-" + role, {"podSelector": {"matchLabels": {"app": "reka-" + role}}, "policyTypes": ["Egress"], "egress": [{"to": [peer("telemetry", 4318)], "ports": [{"protocol": "TCP", "port": 4318}]}]})
        n["apiVersion"] = "networking.k8s.io/v1";result.append(n)
    dns = {"to": [{"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": "kube-system"}}, "podSelector": {"matchLabels": {"k8s-app": "kube-dns"}}}], "ports": [{"protocol": "UDP", "port": 53}, {"protocol": "TCP", "port": 53}]}
    for role, inbound, outbound in [("telemetry", [(v, 4318) for v in ("core", "llm", "whisper", "commerce")], [("tempo", 4318), ("loki", 3100)]), ("tempo", [("telemetry", 4318), ("grafana", 3200)], []), ("loki", [("telemetry", 3100), ("grafana", 3100)], []), ("grafana", [], [("tempo", 3200), ("loki", 3100)])]:
        rules = {"podSelector": {"matchLabels": {"app": "reka-" + role}}, "policyTypes": ["Ingress", "Egress"], "ingress": [{"from": [peer(v, port)], "ports": [{"protocol": "TCP", "port": port}]} for v, port in inbound], "egress": [dns] + [{"to": [peer(v, port)], "ports": [{"protocol": "TCP", "port": port}]} for v, port in outbound]}
        n = resource("NetworkPolicy", "observability-" + role, rules);n["apiVersion"] = "networking.k8s.io/v1";result.append(n)
    return result
