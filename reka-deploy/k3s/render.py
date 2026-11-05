#!/usr/bin/env python3
"""Render reviewable, secret-free Kubernetes JSON for a small single-node K3s."""
import argparse
import ipaddress
import json
from pathlib import Path
import re
import importlib.util

_obs_spec = importlib.util.spec_from_file_location("reka_k3s_observability", Path(__file__).with_name("observability.py"))
observability = importlib.util.module_from_spec(_obs_spec)
_obs_spec.loader.exec_module(observability)

NAMESPACE = "reka"
SERVICES = {"core": 8443, "llm": 9091, "whisper": 9092, "commerce": 9093}
MEMORY = {"core": (128, 384), "llm": (64, 256), "whisper": (64, 256), "commerce": (96, 256)}


def resource(kind, name, spec=None, **fields):
    result = {"apiVersion": "v1", "kind": kind, "metadata": {"name": name, "namespace": NAMESPACE}}
    if spec is not None:
        result["spec"] = spec
    result.update(fields)
    return result


def validate(c):
    observability.validate(c)
    projects = c.get("gemini_projects", [c.get("gemini_project", "")])
    if not isinstance(projects, list) or not projects or any(not isinstance(p, str) or not p.strip() or p != p.strip() for p in projects) or len(set(projects)) != len(projects):
        raise ValueError("distinct nonempty Gemini project labels required")
    if c.get("autoscaling_enabled",False) and not c.get("scaling_validation_passed",False):
        raise ValueError("autoscaling requires recorded two-replica load/failure validation")
    if not re.fullmatch(r"[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?\.aleemk\.in", c["hostname"]):
        raise ValueError("hostname must be a subdomain of aleemk.in")
    if not re.fullmatch(r"[a-f0-9-]{36}", c["tunnel_id"]):
        raise ValueError("Cloudflare tunnel UUID required")
    if not re.fullmatch(r"[a-fA-F0-9]{32}", c["cloudflare_account_id"]):
        raise ValueError("Cloudflare account ID required")
    if ipaddress.ip_address(c.get("postgres_host", "10.10.0.1")).version!=4:
        raise ValueError("private node PostgreSQL address must use IPv4")
    if type(c.get("cloudflare_daily_audio_minutes",60)) is not int or not 1<=c.get("cloudflare_daily_audio_minutes",60)<=1000000:
        raise ValueError("bounded daily Workers AI audio allowance required")
    for name in (*SERVICES, "cloudflared", "backup"):
        if not re.fullmatch(r"[a-zA-Z0-9./:_-]+@sha256:[a-f0-9]{64}", c["images"][name]):
            raise ValueError(name + " must be pinned by digest")
    replicas = c.get("replicas", {})
    maximum = c.get("max_replicas", {})
    for name in SERVICES:
        if not isinstance(replicas.get(name, 1), int) or not 1 <= replicas.get(name, 1) <= maximum.get(name, 2) <= 3:
            raise ValueError("each component needs one to three replicas")
    budget = maximum.get("core", 2) * 8 + maximum.get("commerce", 2) * 4 + 12 + 20
    if budget > c.get("postgres_max_connections", 60):
        raise ValueError("database connection budget exceeded")
    if not c.get("models") or any(not c["models"].get(mode) for mode in ("starter", "balanced", "flagship")):
        raise ValueError("all model modes required")
    if c.get("billing_mode", "shadow") not in ("off", "shadow", "enforced"):
        raise ValueError("invalid billing mode")


def pod(role, image, env, secrets=()):
    minimum, maximum = MEMORY.get(role, (48, 128))
    mounts = [{"name": "tmp", "mountPath": "/tmp"}, {"name": "data", "mountPath": "/data"}]
    volumes = [{"name": "tmp", "emptyDir": {"medium": "Memory", "sizeLimit": "32Mi"}}, {"name": "data", "emptyDir": {"sizeLimit": "64Mi"}}]
    if role in SERVICES:
        env.update({"RPC_CERT_FILE": "/etc/rpc/tls.crt", "RPC_KEY_FILE": "/etc/rpc/tls.key", "RPC_CA_FILE": "/etc/rpc/ca.crt", "GOMEMLIMIT": str(maximum * 3 // 4) + "MiB", "GOMAXPROCS": "1"})
        mounts += [{"name": "rpc", "mountPath": "/etc/rpc", "readOnly": True}]
        volumes += [{"name": "rpc", "secret": {"secretName": "reka-" + role + "-tls", "defaultMode": 0o440}}]
    container = {"name": role, "image": image, "imagePullPolicy": "IfNotPresent",
                 "env": [{"name": k, "value": str(v)} for k, v in sorted(env.items())],
                 "envFrom": [{"secretRef": {"name": s}} for s in secrets],
                 "resources": {"requests": {"cpu": "50m", "memory": str(minimum) + "Mi"}, "limits": {"cpu": "750m", "memory": str(maximum) + "Mi"}},
                 "securityContext": {"allowPrivilegeEscalation": False, "readOnlyRootFilesystem": True, "capabilities": {"drop": ["ALL"]}}, "volumeMounts": mounts}
    return {"automountServiceAccountToken": False, "enableServiceLinks": False,
            "securityContext": {"runAsNonRoot": True, "runAsUser": 10001, "runAsGroup": 10001, "fsGroup": 10001, "seccompProfile": {"type": "RuntimeDefault"}},
            "terminationGracePeriodSeconds": 360, "containers": [container], "volumes": volumes}


def render(c, phase="runtime"):
    validate(c)
    resources = [resource("Namespace", NAMESPACE)]
    resources[0]["metadata"] = {"name": NAMESPACE, "labels": {"pod-security.kubernetes.io/enforce": "restricted"}}
    resources += [resource("Service", "reka-postgres", {"ports": [{"port": 5432, "targetPort": 5432}]})]
    resources += [resource("Endpoints", "reka-postgres", subsets=[{"addresses": [{"ip": c.get("postgres_host", "10.10.0.1")}], "ports": [{"port": 5432}]}])]
    endpoint = resource("EndpointSlice", "reka-postgres", addressType="IPv4", endpoints=[{"addresses": [c.get("postgres_host", "10.10.0.1")], "conditions": {"ready": True}}], ports=[{"port": 5432, "protocol": "TCP"}])
    endpoint["apiVersion"] = "discovery.k8s.io/v1"
    endpoint["metadata"]["labels"] = {"kubernetes.io/service-name": "reka-postgres"}
    resources.append(endpoint)
    common = {"DEPLOYMENT_MODE": "hosted", "BILLING_MODE": c.get("billing_mode", "shadow"), "BILLING_MERCHANT_STATUS": "non_gst_registered", "BILLING_MERCHANT_NAME": c.get("merchant_name", ""),
              "STARTER_MODEL": c["models"]["starter"], "BALANCED_MODEL": c["models"]["balanced"], "FLAGSHIP_MODEL": c["models"]["flagship"], "GEMINI_PROJECT": c["gemini_project"],
              "LLM_ALLOWED_MODELS": ",".join(c.get("retained_models", [])), "COMMERCE_RPC_TARGET": "reka-commerce.reka.svc.cluster.local:9093", "PGSSLROOTCERT": "/etc/rpc/ca.crt"}
    if phase == "initialize":
        p = pod("commerce", c["images"]["commerce"], common.copy(), ("reka-database",))
        p["restartPolicy"] = "Never"
        p["containers"][0]["args"] = ["db", "activate"]
        p["initContainers"] = []
        for role in ("core", "commerce"):
            migrate = json.loads(json.dumps(p["containers"][0]))
            migrate.update(name=role + "-migrate", image=c["images"][role], args=["db", "migrate"])
            p["initContainers"].append(migrate)
        r = resource("Job", "reka-db-init", {"backoffLimit": 0, "activeDeadlineSeconds": 300, "template": {"metadata": {"labels": {"app": "reka-core"}}, "spec": p}})
        r["apiVersion"] = "batch/v1"
        return resources + [r]
    for role, port in SERVICES.items():
        env = common.copy()
        if role == "core":
            env.update({"LLM_RPC_TARGET": "reka-llm.reka.svc.cluster.local:9091", "WHISPER_RPC_TARGET": "reka-whisper.reka.svc.cluster.local:9092", "HTTPS_ADDR": ":8443", "DATA_DIR": "/data", "PUBLIC_BASE_URL": "https://" + c["hostname"],
                        "GOOGLE_REDIRECT_URL": "https://" + c["hostname"] + "/api/v1/auth/google/callback", "TLS_CERT_FILE": "/etc/rpc/tls.crt", "TLS_KEY_FILE": "/etc/rpc/tls.key", "TRUSTED_PROXY_CIDRS": "10.42.0.0/16,fd42:42::/56", "CORE_DB_MAX_CONNS": "8", "WORKER_INTERACTIVE": "2", "WORKER_BACKGROUND": "1", "WORKER_MAINTENANCE": "1", "AUDIO_CONCURRENCY": "2", "AUDIO_PER_TENANT": "1"})
            secrets = ("reka-database", "reka-core-config")
        elif role == "commerce":
            env.update({"RPC_LISTEN": ":9093", "COMMERCE_DB_MAX_CONNECTIONS": "4", "CLOUDFLARE_ACCOUNT_ID":c["cloudflare_account_id"],"CLOUDFLARE_AI_DAILY_AUDIO_MINUTES":str(c.get("cloudflare_daily_audio_minutes",60)), "GEMINI_PROJECT_RPM": str(c.get("gemini_project_rpm", 15)), "GEMINI_MODEL_QUOTAS_JSON": json.dumps(c.get("model_quotas", {})), "GEMINI_PROJECTS_JSON": json.dumps(c.get("gemini_projects", [c["gemini_project"]])), "GEMINI_PROJECT_MODEL_QUOTAS_JSON": json.dumps(c.get("gemini_project_model_quotas", {}))})
            secrets = ("reka-database", "reka-commerce-config")
        elif role == "llm":
            env.update({"RPC_LISTEN": ":9091", "GEMINI_PROJECT_RPM": str(c.get("gemini_project_rpm", 15))})
            secrets = ("reka-llm-config",)
        else:
            env.update({"RPC_LISTEN": ":9092", "CLOUDFLARE_ACCOUNT_ID": c["cloudflare_account_id"], "CLOUDFLARE_AI_TOKEN_FILE": "/etc/workers-ai/token"})
            secrets = ()
        p = pod(role, c["images"][role], env, secrets)
        container = p["containers"][0]
        container["env"].append({"name": "SERVICE_INSTANCE_ID", "valueFrom": {"fieldRef": {"fieldPath": "metadata.uid"}}})
        if role == "whisper":
            p["volumes"].append({"name": "workers-ai", "secret": {"secretName": "reka-workers-ai", "defaultMode": 0o440}})
            container["volumeMounts"].append({"name": "workers-ai", "mountPath": "/etc/workers-ai", "readOnly": True})
        probe = ["/usr/local/bin/rpc-health", "--http", "https://localhost:8443/readyz"] if role == "core" else ["/usr/local/bin/rpc-health", "--target", "localhost:" + str(port)]
        container["startupProbe"] = {"exec": {"command": probe}, "periodSeconds": 5, "timeoutSeconds": 3, "failureThreshold": 36}
        container["readinessProbe"] = {"exec": {"command": probe}, "periodSeconds": 10, "timeoutSeconds": 3}
        live = ["/usr/local/bin/rpc-health", "--http", "https://localhost:8443/livez"] if role == "core" else probe
        container["livenessProbe"] = {"exec": {"command": live}, "periodSeconds": 20, "timeoutSeconds": 3, "failureThreshold": 3}
        container["ports"] = [{"name": "https" if role == "core" else "grpc", "containerPort": port}]
        if role == "core":
            container["args"] = ["serve", "--data", "/data", "--https-addr", ":8443"]
        r = resource("Deployment", "reka-" + role, {"replicas": c.get("replicas", {}).get(role, 1), "strategy": {"type": "RollingUpdate", "rollingUpdate": {"maxSurge": 1, "maxUnavailable": 0}}, "selector": {"matchLabels": {"app": "reka-" + role}}, "template": {"metadata": {"labels": {"app": "reka-" + role}}, "spec": p}})
        r["apiVersion"] = "apps/v1"
        resources.append(r)
        service = {"selector": {"app": "reka-" + role}, "ports": [{"name": "https" if role == "core" else "grpc", "port": port, "targetPort": port}]}
        if role != "core":
            service["clusterIP"] = "None"  # DNS lists every pod for gRPC round-robin.
        resources.append(resource("Service", "reka-" + role, service))
        if c.get("autoscaling_enabled", False):
            h = resource("HorizontalPodAutoscaler", "reka-" + role, {"scaleTargetRef": {"apiVersion": "apps/v1", "kind": "Deployment", "name": "reka-" + role}, "minReplicas": 1, "maxReplicas": c.get("max_replicas", {}).get(role, 2), "metrics": [{"type": "Resource", "resource": {"name": "cpu", "target": {"type": "Utilization", "averageUtilization": 70}}}], "behavior": {"scaleUp": {"stabilizationWindowSeconds": 120, "policies": [{"type": "Pods", "value": 1, "periodSeconds": 120}]}, "scaleDown": {"stabilizationWindowSeconds": 600}}})
            h["apiVersion"] = "autoscaling/v2"
            resources.append(h)
    tunnel = {"tunnel": c["tunnel_id"], "credentials-file": "/etc/tunnel/credentials.json", "metrics": "0.0.0.0:2000", "edge-ip-version": "auto", "protocol": "http2", "loglevel": "fatal", "ingress": [{"hostname": c["hostname"], "service": "https://reka-core.reka.svc.cluster.local:8443", "originRequest": {"caPool": "/etc/origin-ca/ca.crt", "originServerName": "reka-core.reka.svc.cluster.local", "httpHostHeader": c["hostname"]}}, {"service": "http_status:404"}]}
    resources.append(resource("ConfigMap", "reka-tunnel", data={"config.json": json.dumps(tunnel)}))
    p = pod("cloudflared", c["images"]["cloudflared"], {})
    ctr = p["containers"][0]
    ctr["args"] = ["tunnel", "--no-autoupdate", "--config", "/etc/cloudflared/config.json", "run"]
    for name, source, target in [("tunnel", {"secret": {"secretName": "reka-tunnel", "defaultMode": 0o440}}, "/etc/tunnel"), ("tunnel-config", {"configMap": {"name": "reka-tunnel"}}, "/etc/cloudflared"), ("origin-ca", {"configMap": {"name": "reka-ca"}}, "/etc/origin-ca")]:
        p["volumes"].append({"name": name, **source})
        ctr["volumeMounts"].append({"name": name, "mountPath": target, "readOnly": True})
    ctr["readinessProbe"] = {"httpGet": {"path": "/ready", "port": 2000}, "periodSeconds": 10}
    r = resource("Deployment", "reka-cloudflared", {"replicas": 1, "selector": {"matchLabels": {"app": "reka-cloudflared"}}, "template": {"metadata": {"labels": {"app": "reka-cloudflared"}}, "spec": p}})
    r["apiVersion"] = "apps/v1"
    resources.append(r)
    resources += policies(c)
    resources += backups(c)
    resources += observability.attach(c, resources, resource, pod, public_https_egress())
    return resources


def public_https_egress():
    return {"to": [{"ipBlock": {"cidr": "0.0.0.0/0", "except": ["10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "127.0.0.0/8"]}}, {"ipBlock": {"cidr": "::/0", "except": ["fc00::/7", "fe80::/10", "::1/128"]}}], "ports": [{"protocol": "TCP", "port": 443}]}


def policies(c):
    def policy(name, selector, **rules):
        r = resource("NetworkPolicy", name, {"podSelector": {"matchLabels": selector}, "policyTypes": ["Ingress", "Egress"], **rules})
        r["apiVersion"] = "networking.k8s.io/v1"
        return r
    dns = {"to": [{"namespaceSelector": {"matchLabels": {"kubernetes.io/metadata.name": "kube-system"}}, "podSelector": {"matchLabels": {"k8s-app": "kube-dns"}}}], "ports": [{"protocol": "UDP", "port": 53}, {"protocol": "TCP", "port": 53}]}
    internet = public_https_egress()
    def peer(role, port, field):
        return {field: [{"podSelector": {"matchLabels": {"app": "reka-" + role}}}], "ports": [{"protocol": "TCP", "port": port}]}
    pg = {"to": [{"ipBlock": {"cidr": c.get("postgres_host", "10.10.0.1") + "/32"}}], "ports": [{"protocol": "TCP", "port": 5432}]}
    result = [policy("default-deny", {}, ingress=[], egress=[])]
    result += [policy("core", {"app": "reka-core"}, ingress=[peer("cloudflared", 8443, "from")], egress=[dns, pg, internet, peer("llm", 9091, "to"), peer("whisper", 9092, "to"), peer("commerce", 9093, "to")])]
    result += [policy("llm", {"app": "reka-llm"}, ingress=[peer("core", 9091, "from")], egress=[dns, internet, peer("commerce", 9093, "to")])]
    result += [policy("whisper", {"app": "reka-whisper"}, ingress=[peer("core", 9092, "from")], egress=[dns, internet, peer("commerce",9093,"to")])]
    result += [policy("commerce", {"app": "reka-commerce"}, ingress=[peer("core", 9093, "from"), peer("llm", 9093, "from"),peer("whisper",9093,"from"), peer("operator", 9093, "from")], egress=[dns, pg, internet])]
    result += [policy("tunnel", {"app": "reka-cloudflared"}, ingress=[], egress=[dns, internet, peer("core", 8443, "to"), {"to": internet["to"], "ports": [{"protocol": "TCP", "port": 7844}]}])]
    result += [policy("operator", {"app": "reka-operator"}, ingress=[], egress=[dns,pg,internet,peer("commerce",9093,"to")])]
    result += [policy("backup", {"app": "reka-backup"}, ingress=[], egress=[dns, pg, internet])]
    return result


def backups(c):
    resources = [resource("PersistentVolumeClaim", "reka-backup-status", {"accessModes": ["ReadWriteOnce"], "resources": {"requests": {"storage": "16Mi"}}})]
    for action, schedule in [("backup", "0 */12 * * *"), ("restore-check", "0 3 * * 0"), ("watchdog", "15 * * * *")]:
        p = pod("backup", c["images"]["backup"], {"SERVICE_INSTANCE_ID": c.get("instance_id", "reka-hetzner-01"), "BACKUP_STATUS_DIR": "/status", "AWS_DEFAULT_REGION": "auto", "BACKUP_PROVIDER": "cloudflare-r2", "BACKUP_ALERT_WEBHOOK_FILE": "/etc/backup-alert/url", "RESTIC_CACHE_DIR": "/work/cache", "PGSSLROOTCERT": "/etc/pg-ca/ca.crt"}, ("reka-database", "reka-r2-backup"))
        p["restartPolicy"] = "Never"
        p["volumes"].append({"name":"alert","secret":{"secretName":"reka-backup-alert","optional":True,"defaultMode":0o440}})
        ctr = p["containers"][0]
        ctr["volumeMounts"].append({"name":"alert","mountPath":"/etc/backup-alert","readOnly":True})
        ctr["args"] = [action]
        if action=="watchdog":
            ctr["envFrom"]=[]
        ctr["resources"] = {"requests": {"cpu": "50m", "memory": "128Mi"}, "limits": {"cpu": "500m", "memory": "768Mi"}}
        for name, source, target in [("work", {"emptyDir": {"sizeLimit": "4Gi"}}, "/work"), ("status", {"persistentVolumeClaim": {"claimName": "reka-backup-status"}}, "/status"), ("pg-ca", {"configMap": {"name": "reka-ca"}}, "/etc/pg-ca")]:
            p["volumes"].append({"name": name, **source})
            ctr["volumeMounts"].append({"name": name, "mountPath": target, "readOnly": name == "pg-ca"})
        r = resource("CronJob", "reka-" + action, {"schedule": schedule, "timeZone": "Etc/UTC", "concurrencyPolicy": "Forbid", "startingDeadlineSeconds": 3600, "successfulJobsHistoryLimit": 1, "failedJobsHistoryLimit": 2, "jobTemplate": {"spec": {"backoffLimit": 1, "activeDeadlineSeconds": 14400, "template": {"metadata": {"labels": {"app": "reka-backup"}}, "spec": p}}}})
        r["apiVersion"] = "batch/v1"
        resources.append(r)
    return resources


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--release", type=Path, required=True)
    parser.add_argument("--phase", choices=["initialize", "runtime"], default="runtime")
    args = parser.parse_args()
    try:
        objects = render(json.loads(args.release.read_text()), args.phase)
    except (ValueError, KeyError) as exc:
        raise SystemExit("Invalid release configuration: " + str(exc))
    print(json.dumps({"apiVersion": "v1", "kind": "List", "items": objects}, indent=2))


if __name__ == "__main__":
    main()
