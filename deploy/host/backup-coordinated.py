#!/usr/bin/env python3
"""Stop writers briefly and encrypt both authoritative stores in off-host restic."""
import argparse
import base64
import datetime
import fcntl
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import time
from urllib.parse import unquote, urlparse

API = "deployment/reka-api"
WORKERS = ("deployment/reka-ingest", "deployment/reka-learning", "deployment/reka-transcribe")
COUCH = "statefulset/reka-couchdb"
POSTGRES = "statefulset/reka-postgres"
STAGED_FILES = {"database.dump", "couchdb.tar", "private-values.yaml", "release.json", "manifest.json"}

def run(*args, **kwargs):
    return subprocess.run(args, check=True, **kwargs)

def kube(*args, timeout=30):
    return subprocess.check_output(["k3s", "kubectl", "-n", "reka", *args], text=True, timeout=timeout)

def wait_for_pods_to_stop(group, components, timeout):
    selector = f"app.kubernetes.io/name=reka,app.kubernetes.io/component in ({components})"
    deadline = time.monotonic() + timeout
    while True:
        observed = True
        for resource in group:
            current = workload(resource)
            if current["spec"]["replicas"] != 0:
                raise RuntimeError(f"{resource} was scaled up during backup")
            if current["status"].get("observedGeneration") != current["metadata"]["generation"]:
                observed = False
        if observed and not kube("get", "pods", "-l", selector, "-o", "name").strip():
            return
        if time.monotonic() >= deadline:
            raise TimeoutError(f"Pods still draining: {components}")
        time.sleep(1)

def sync_directory(directory):
    fd = os.open(directory, os.O_RDONLY | os.O_DIRECTORY)
    try:
        os.fsync(fd)
    finally:
        os.close(fd)

def write_json(path, value):
    temporary = path.with_suffix(".tmp")
    with temporary.open("w") as output:
        json.dump(value, output)
        output.write("\n")
        output.flush()
        os.fsync(output.fileno())
    temporary.replace(path)
    sync_directory(path.parent)

def clear_abandoned_staging(state):
    # Called only under the backup lock, before creating a new staging directory.
    for temporary in ("recovery.tmp", "last-success.tmp"):
        (state / temporary).unlink(missing_ok=True)
    for directory in state.glob("snapshot-*"):
        if not re.fullmatch(r"snapshot-[a-z0-9_]{8}", directory.name):
            continue
        if directory.is_symlink() or not directory.is_dir():
            continue
        info = directory.stat()
        if info.st_uid != 0 or info.st_mode & 0o077:
            continue
        files = list(directory.iterdir())
        if any(f.name not in STAGED_FILES or f.is_symlink() or not f.is_file() for f in files):
            continue
        for f in files:
            f.unlink()
        directory.rmdir()

def workload(resource):
    return json.loads(kube("get", resource, "-o", "json"))

def scale(resource, uid, expected, target):
    patch = [
        {"op": "test", "path": "/metadata/uid", "value": uid},
        {"op": "test", "path": "/spec/replicas", "value": expected},
        {"op": "replace", "path": "/spec/replicas", "value": target},
    ]
    kube("patch", resource, "--type=json", "-p", json.dumps(patch))

def pause_workloads(journal, resources):
    for group, components, timeout in (
        ((API,), "api", 420),
        (WORKERS, "ingest,learning,transcribe", 420),
        ((COUCH,), "couchdb", 120),
    ):
        for resource in group:
            entry = resources[resource]
            if entry["replicas"]:
                # The API server may commit the scale even if its reply never reaches us.
                entry["restore"] = True
                write_json(journal, resources)
                scale(resource, entry["uid"], entry["replicas"], 0)
        wait_for_pods_to_stop(group, components, timeout)

def recover(journal):
    if not journal.exists():
        return
    resources = json.loads(journal.read_text())
    for group in ((COUCH,), (*WORKERS, API)):
        pending = [resource for resource in group if resources[resource]["restore"]]
        started = []
        errors = []
        for resource in pending:
            entry = resources[resource]
            try:
                current = workload(resource)
                if current["metadata"]["uid"] != entry["uid"]:
                    raise RuntimeError(f"{resource} was replaced during backup; inspect {journal}")
                if current["spec"]["replicas"] == 0:
                    scale(resource, entry["uid"], 0, entry["replicas"])
                started.append(resource)
            except (subprocess.SubprocessError, RuntimeError) as error:
                errors.append(str(error))
        for resource in started:
            try:
                kube("rollout", "status", resource, "--timeout=180s", timeout=195)
            except subprocess.SubprocessError as error:
                errors.append(str(error))
                continue
            resources[resource]["restore"] = False
            write_json(journal, resources)
        if errors:
            raise RuntimeError("Backup recovery incomplete: " + "\n".join(errors))
    journal.unlink()
    sync_directory(journal.parent)

def repository_env(state):
    credentials = json.loads(kube("get", "secret", "reka-backup", "-o", "json"))["data"]
    env = os.environ.copy()
    for key in ("RESTIC_REPOSITORY", "RESTIC_PASSWORD", "AWS_ACCESS_KEY_ID", "AWS_SECRET_ACCESS_KEY"):
        env[key] = base64.b64decode(credentials[key]).decode()
        if not env[key]:
            raise ValueError(key + " must be configured")
    env.update(AWS_DEFAULT_REGION="auto", RESTIC_CACHE_DIR=str(state / "cache"))
    return env

def initialize_repository(env):
    configured = subprocess.run(["restic", "cat", "config"], env=env, stdout=subprocess.DEVNULL)
    if configured.returncode != 0:
        run("restic", "init", env=env)

def pv_path(volume):
    spec = volume["spec"]
    for key in ("local", "hostPath"):
        entry = spec.get(key)
        if isinstance(entry, dict) and entry.get("path"):
            return Path(entry["path"]).resolve(strict=True)
    raise KeyError("PersistentVolume has neither local nor hostPath path")

def parse_database_url(dsn):
    parsed = urlparse(dsn)
    if parsed.scheme not in ("postgres", "postgresql") or not parsed.username or parsed.password is None:
        raise ValueError("Invalid DATABASE_URL in reka-database secret")
    dbname = parsed.path.lstrip("/")
    if not dbname:
        raise ValueError("DATABASE_URL is missing database name")
    return str(parsed.port or 5432), unquote(parsed.username), unquote(parsed.password), dbname

def pgpass_entry(port, dbname, user, password):
    def escape(value):
        return value.replace("\\", "\\\\").replace(":", "\\:")
    return f"127.0.0.1:{port}:{escape(dbname)}:{escape(user)}:{escape(password)}\n"

def dump_database(output):
    secret = json.loads(kube("get", "secret", "reka-database", "-o", "json"))["data"]
    dsn = base64.b64decode(secret["DATABASE_URL"]).decode()
    port, user, password, dbname = parse_database_url(dsn)
    script = 'pgpass=$(mktemp); trap "rm -f \\"$pgpass\\"" EXIT; chmod 600 "$pgpass"; cat >"$pgpass"; PGPASSFILE="$pgpass" exec pg_dump -h 127.0.0.1 -p "$1" -U "$2" -Fc --no-owner --no-acl "$3"'
    run(
        "k3s", "kubectl", "-n", "reka", "exec", "-i", POSTGRES, "--",
        "sh", "-ec", script, "_", port, user, dbname,
        input=pgpass_entry(port, dbname, user, password).encode(),
        stdout=output,
    )

def store_snapshot(work, env):
    run("restic", "backup", str(work), "--host", "reka-01", "--tag", "reka-coordinated-v1", env=env)
    run("restic", "check", "--read-data-subset=5%", env=env)
    run("restic", "forget", "--host", "reka-01", "--tag", "reka-coordinated-v1", "--group-by", "host,tags", "--keep-last", "3", "--prune", env=env)

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--recover", action="store_true", help="Resume workloads paused by an interrupted backup")
    mode.add_argument("--init", action="store_true", help="Initialize the restic repository, or verify it already exists")
    args = parser.parse_args()
    if os.getuid() != 0:
        raise SystemExit("Run as root on the Reka VPS.")
    state = Path("/var/lib/reka-backup")
    state.mkdir(mode=0o700, exist_ok=True)
    os.umask(0o077)
    with (state / "lock").open("w") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        journal = state / "recovery.json"
        if not args.init:
            try:
                recover(journal)
            finally:
                clear_abandoned_staging(state)
        if args.recover:
            return
        env = repository_env(state)
        if args.init:
            initialize_repository(env)
            return
        # Check access before stopping application writers.
        run("restic", "cat", "config", env=env, stdout=subprocess.DEVNULL)
        with tempfile.TemporaryDirectory(prefix="snapshot-", dir=state) as directory:
            work = Path(directory)
            claim = json.loads(kube("get", "pvc", "data-reka-couchdb-0", "-o", "json"))
            volume = json.loads(kube("get", "pv", claim["spec"]["volumeName"], "-o", "json"))
            data = pv_path(volume)
            if Path("/var/lib/rancher/k3s/storage") not in data.parents or not data.is_dir():
                raise ValueError("Unexpected CouchDB volume location")
            shutil.copy2("/opt/reka/private-values.yaml", work / "private-values.yaml")
            shutil.copy2("/opt/reka/release.json", work / "release.json")
            (work / "manifest.json").write_text(json.dumps({
                "format": 1, "scope": "PostgreSQL, CouchDB revision trees, deployment credentials",
                "created_at": datetime.datetime.now(datetime.timezone.utc).isoformat(),
                "restore": "Restore both stores with all application writers stopped; use the matching release and credential key.",
            }) + "\n")
            resources = {}
            for resource in (API, *WORKERS, COUCH):
                current = workload(resource)
                resources[resource] = {"uid": current["metadata"]["uid"],
                                       "replicas": current["spec"]["replicas"], "restore": False}
            write_json(journal, resources)
            try:
                pause_workloads(journal, resources)
                with (work / "database.dump").open("wb") as output:
                    dump_database(output)
                run("tar", "--numeric-owner", "-C", str(data), "-cpf", str(work / "couchdb.tar"), ".")
            finally:
                recover(journal)
            store_snapshot(work, env)
            write_json(state / "last-success.json", {
                "time": datetime.datetime.now(datetime.timezone.utc).isoformat(), "status": "success",
            })

if __name__ == "__main__":
    main()
