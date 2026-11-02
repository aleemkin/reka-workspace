#!/usr/bin/env python3
"""Apply protected local secrets through kubectl stdin; never print their values."""
import argparse
import base64
import json
import os
from pathlib import Path
import stat
import subprocess
from urllib.parse import quote


def read(path):
    if path.is_symlink() or not path.is_file() or stat.S_IMODE(path.stat().st_mode) & 0o077:
        raise ValueError(str(path) + " must be a private regular file (0600)")
    return path.read_bytes()


def obj(name, data, kind="Secret"):
    result = {"apiVersion": "v1", "kind": kind, "metadata": {"name": name, "namespace": "reka"}}
    result["data"] = {k: base64.b64encode(v).decode() for k, v in data.items()} if kind == "Secret" else {k: v.decode() for k, v in data.items()}
    return result


def cloud_authorization(directory):
    path = directory / "telemetry-cloud-authorization"
    if not path.exists() and not path.is_symlink():
        return None
    value = read(path)
    value = value.removesuffix(b"\r\n") if value.endswith(b"\r\n") else value.removesuffix(b"\n")
    if not value.strip() or any(character < 32 or character > 126 for character in value):
        raise ValueError("cloud telemetry authorization must be a nonempty printable single-line header")
    return obj("reka-telemetry-cloud", {"authorization": value})


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--directory", type=Path, required=True)
    p.add_argument("--kubectl", default="kubectl")
    args = p.parse_args()
    d = args.directory.resolve()
    objects = []
    ca = read(d / "pki/ca.crt")
    for role in ("core", "llm", "whisper", "commerce", "operator", "telemetry"):
        objects.append(obj("reka-" + role + "-tls", {"tls.crt": read(d / "pki" / role / "tls.crt"), "tls.key": read(d / "pki" / role / "tls.key"), "ca.crt": ca}))
    if (d / "grafana-admin-password").exists():
        objects.append(obj("reka-grafana", {"admin-password": read(d / "grafana-admin-password").strip()}))
    cloud_secret = cloud_authorization(d)
    if cloud_secret is not None:
        objects.append(cloud_secret)
    objects.append(obj("reka-ca", {"ca.crt": ca}, "ConfigMap"))
    password = read(d / "database-password").decode().strip()
    if len(password) < 32:
        raise ValueError("database password needs at least 32 characters")
    dsn = "postgres://reka:" + quote(password, safe="") + "@reka-postgres.reka.svc.cluster.local:5432/reka?sslmode=verify-full&connect_timeout=5"
    objects.append(obj("reka-database", {"DATABASE_URL": dsn.encode()}))
    for name in ("core", "llm", "commerce", "r2-backup"):
        values = json.loads(read(d / (name + ".json")))
        if not isinstance(values, dict) or any(not isinstance(v, str) for v in values.values()):
            raise ValueError("secret configuration must map names to strings")
        objects.append(obj("reka-" + name + ("-config" if name != "r2-backup" else ""), {k: v.encode() for k, v in values.items()}))
    if (d / "backup-alert-url").exists():
        objects.append(obj("reka-backup-alert", {"url": read(d / "backup-alert-url")}))
    credentials = read(d / "tunnel-credentials.json")
    parsed = json.loads(credentials)
    if not all(parsed.get(k) for k in ("AccountTag", "TunnelSecret", "TunnelID")):
        raise ValueError("invalid locally-managed tunnel credentials")
    objects += [obj("reka-tunnel", {"credentials.json": credentials}), obj("reka-workers-ai", {"token": read(d / "workers-ai-token").strip()})]
    subprocess.run([args.kubectl, "apply", "-f", "-"], input=json.dumps({"apiVersion": "v1", "kind": "List", "items": objects}), text=True, check=True)


if __name__ == "__main__":
    try:
        main()
    except (ValueError, OSError, subprocess.CalledProcessError):
        raise SystemExit("Secret application failed. Check protected files, permissions, and cluster access.")
