#!/usr/bin/env python3
"""Whole-database encrypted backups and isolated PostgreSQL restore exercises."""
import argparse
import datetime as dt
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import tempfile
import time
from http.server import BaseHTTPRequestHandler, HTTPServer
from urllib.parse import parse_qsl, unquote, urlparse
from urllib.request import Request, urlopen


def run(*args, env=None, capture=False):
    return subprocess.run(args, env=env, check=True, text=True, stdout=subprocess.PIPE if capture else None)


def now():
    return dt.datetime.now(dt.timezone.utc).isoformat()


def database_env(dsn):
    """Use libpq environment fields; PGDATABASE does not expand URL conninfo."""
    parsed = urlparse(dsn)
    if parsed.scheme not in ("postgres", "postgresql"):
        raise ValueError("PostgreSQL connection URL required")
    # Connection fields come only from the URL. Certificate file locations are
    # deployment settings (mounted secrets), so they may come from the environment.
    inherited = ("PGSSLROOTCERT", "PGSSLCERT", "PGSSLKEY", "PGSSLCRL", "PGSSLCRLDIR")
    env = {key: value for key, value in os.environ.items() if not key.startswith("PG") or key in inherited}
    fields = {"PGHOST": parsed.hostname or "", "PGDATABASE": unquote(parsed.path.lstrip("/")),
              "PGUSER": unquote(parsed.username or ""), "PGPASSWORD": unquote(parsed.password or "")}
    if parsed.port:
        fields["PGPORT"] = str(parsed.port)
    parameters = {"host": "PGHOST", "hostaddr": "PGHOSTADDR", "port": "PGPORT", "user": "PGUSER", "password": "PGPASSWORD", "dbname": "PGDATABASE",
                  "sslmode": "PGSSLMODE", "sslrootcert": "PGSSLROOTCERT", "sslcert": "PGSSLCERT", "sslkey": "PGSSLKEY", "sslcrl": "PGSSLCRL",
                  "sslcrldir": "PGSSLCRLDIR", "connect_timeout": "PGCONNECT_TIMEOUT", "channel_binding": "PGCHANNELBINDING",
                  "target_session_attrs": "PGTARGETSESSIONATTRS", "options": "PGOPTIONS", "application_name": "PGAPPNAME"}
    seen = set()
    for key, value in parse_qsl(parsed.query, keep_blank_values=True):
        if key not in parameters or key in seen:
            raise ValueError("unsupported or duplicate PostgreSQL backup connection option")
        seen.add(key)
        fields[parameters[key]] = value
    env.update({key: value for key, value in fields.items() if value})
    if not env.get("PGDATABASE"):
        raise ValueError("PostgreSQL database name required")
    return env


def write_status(kind, started, outcome):
    path = Path(os.getenv("BACKUP_STATUS_DIR", "/status"))
    path.mkdir(parents=True, exist_ok=True)
    record = {"time": now(), "operation": kind, "outcome": outcome, "started": started,
              "instance_id": os.environ["SERVICE_INSTANCE_ID"]}
    target = path / (kind + ".json")
    record["last_success_at"] = record["time"] if outcome == "success" else None
    if outcome != "success":
        try:
            previous = json.loads(target.read_text())
            if previous.get("instance_id") == record["instance_id"]:
                record["last_success_at"] = previous.get("last_success_at") or (previous.get("time") if previous.get("outcome") == "success" else None)
        except (OSError, ValueError):
            pass
    temporary = target.with_suffix(".tmp")
    temporary.write_text(json.dumps(record) + "\n")
    temporary.replace(target)
    print(json.dumps(record), flush=True)


def require_configuration():
    for key in ("DATABASE_URL", "RESTIC_REPOSITORY", "RESTIC_PASSWORD", "SERVICE_INSTANCE_ID"):
        if not os.getenv(key):
            raise ValueError(key + " must be configured")
    if not os.environ["RESTIC_REPOSITORY"].startswith("s3:https://"):
        raise ValueError("an off-host HTTPS S3 restic repository is required")
    if os.getenv("BACKUP_PROVIDER") == "cloudflare-r2":
        endpoint = urlparse(os.environ["RESTIC_REPOSITORY"][3:])
        if endpoint.scheme != "https" or not re.fullmatch(r"[a-f0-9]{32}\.r2\.cloudflarestorage\.com", endpoint.hostname or "") or endpoint.username or endpoint.password or endpoint.query or not endpoint.path.strip("/"):
            raise ValueError("valid private R2 S3 repository required")
        if os.getenv("AWS_DEFAULT_REGION") != "auto" or not os.getenv("AWS_ACCESS_KEY_ID") or not os.getenv("AWS_SECRET_ACCESS_KEY"):
            raise ValueError("R2 requires bucket credentials and region auto")
    if not re.fullmatch(r"[a-zA-Z0-9_.-]{1,80}", os.environ["SERVICE_INSTANCE_ID"]):
        raise ValueError("invalid instance identity")


def backup(work):
    dump = work / "database.dump"
    env = database_env(os.environ["DATABASE_URL"])
    run("pg_dump", "--format=custom", "--no-owner", "--no-acl", "--file", str(dump), env=env)
    (work / "manifest.json").write_text(json.dumps({"format": 1, "created_at": now(), "instance_id": env["SERVICE_INSTANCE_ID"],
                                                    "scope": "whole database; core and llm commerce namespaces"}))
    run("restic", "backup", str(work), "--host", env["SERVICE_INSTANCE_ID"], "--tag", "reka-postgresql", "--json")
    run("restic", "check")
    run("restic", "forget", "--host", env["SERVICE_INSTANCE_ID"], "--tag", "reka-postgresql",
        "--keep-within", "14d", "--keep-weekly", "8", "--prune")


def restore_check(work, snapshot):
    started = time.monotonic()
    dump = recovered_snapshot(work, snapshot)
    pg = work / "postgres"
    socket = work / "socket"
    socket.mkdir(mode=0o700)
    run("initdb", "--pgdata", str(pg), "--auth-local=trust", "--no-locale")
    run("pg_ctl", "--pgdata", str(pg), "--log", str(work / "postgres.log"), "--options",
        "-c listen_addresses='' -c unix_socket_directories=" + str(socket), "--wait", "start")
    env = os.environ.copy()
    env.update({"PGHOST": str(socket), "PGDATABASE": "postgres", "PGUSER": os.getenv("USER", "reka")})
    env.pop("DATABASE_URL", None)
    try:
        run("pg_restore", "--exit-on-error", "--no-owner", "--no-acl", "--dbname", "postgres", str(dump), env=env)
        # pg_restore validates object/data restoration. Force reads through every application table.
        query = "SELECT format('SELECT count(*) FROM %I.%I;', schemaname, tablename) FROM pg_tables WHERE schemaname NOT IN ('pg_catalog','information_schema') ORDER BY schemaname,tablename;"
        statements = run("psql", "--tuples-only", "--no-align", "--command", query, env=env, capture=True).stdout
        if not statements.strip():
            raise ValueError("restored database contains no application tables")
        for statement in statements.splitlines():
            if statement.strip():
                run("psql", "--set", "ON_ERROR_STOP=1", "--command", statement, env=env, capture=True)
        verify_financial_state(env)
        if time.monotonic() - started > 4 * 3600:
            raise ValueError("restore exceeded the four-hour recovery objective")
    finally:
        run("pg_ctl", "--pgdata", str(pg), "--mode", "fast", "--wait", "stop")


def verify_financial_state(env):
    exists = run("psql", "--tuples-only", "--no-align", "--command", "SELECT to_regclass('commerce_entries') IS NOT NULL", env=env, capture=True).stdout.strip()
    if exists == "t":
        invalid = run("psql", "--tuples-only", "--no-align", "--command", "SELECT count(*) FROM (SELECT journal_id FROM commerce_entries GROUP BY journal_id HAVING SUM(amount_units)<>0) bad", env=env, capture=True).stdout.strip()
        if invalid != "0":
            raise ValueError("restored financial journal is unbalanced")


def recovered_snapshot(work, snapshot):
    run("restic", "restore", snapshot, "--host", os.environ["SERVICE_INSTANCE_ID"], "--tag", "reka-postgresql", "--target", str(work / "restore"))
    dumps = list((work / "restore").rglob("database.dump"))
    manifests = list((work / "restore").rglob("manifest.json"))
    if len(dumps) != 1 or len(manifests) != 1:
        raise ValueError("snapshot must contain exactly one dump and manifest")
    manifest = json.loads(manifests[0].read_text())
    if manifest.get("format") != 1 or manifest.get("instance_id") != os.environ["SERVICE_INSTANCE_ID"]:
        raise ValueError("backup format or instance identity does not match")
    return dumps[0]


def restore(work, snapshot):
    destination = os.getenv("RESTORE_DATABASE_URL")
    if not destination or destination == os.environ["DATABASE_URL"]:
        raise ValueError("RESTORE_DATABASE_URL must select a distinct, empty recovery database")
    env = database_env(destination)
    tables = run("psql", "--tuples-only", "--no-align", "--command", "SELECT count(*) FROM pg_tables WHERE schemaname NOT IN ('pg_catalog','information_schema')", env=env, capture=True).stdout.strip()
    if tables != "0":
        raise ValueError("recovery destination is not empty")
    dump = recovered_snapshot(work, snapshot)
    # Never expose restored activation or open billing gates between commits.
    # psql wraps both the restored objects/data and the pause in one transaction;
    # any SQL, gate, or journal validation failure rolls back the entire restore.
    sql = work / "restore.sql"
    sql.touch(mode=0o600, exist_ok=False)
    run("pg_restore", "--exit-on-error", "--no-owner", "--no-acl", "--file", str(sql), str(dump), env=env)
    pause = """SET LOCAL search_path = public, pg_catalog;
UPDATE commerce_control SET recovery_ok=0,reconciliation_ok=0,
updated_at=(EXTRACT(EPOCH FROM clock_timestamp())*1000)::BIGINT WHERE id=1;
DO $$ BEGIN
  IF (SELECT count(*) FROM commerce_control WHERE id=1 AND recovery_ok=0 AND reconciliation_ok=0) <> 1 THEN
    RAISE EXCEPTION 'restored billing controls are invalid';
  END IF;
  IF EXISTS (SELECT journal_id FROM commerce_entries GROUP BY journal_id HAVING SUM(amount_units)<>0) THEN
    RAISE EXCEPTION 'restored financial journal is unbalanced';
  END IF;
END $$;"""
    run("psql", "--no-psqlrc", "--set", "ON_ERROR_STOP=1", "--single-transaction", "--file", str(sql), "--command", pause, env=env)
    verify_financial_state(env)
    print("Restore complete. Both billing recovery gates are paused. Reconcile before reopening paid work.")


def serve_metrics():
    class Handler(BaseHTTPRequestHandler):
        def do_GET(self):
            if self.path != "/metrics":
                self.send_error(404)
                return
            lines = []
            status = Path(os.getenv("BACKUP_STATUS_DIR", "/status"))
            for kind, metric in (("backup", "backup"), ("restore-check", "recovery")):
                try:
                    record = json.loads((status / (kind + ".json")).read_text())
                    success = record.get("last_success_at") or (record["time"] if record["outcome"] == "success" else None)
                    value = dt.datetime.fromisoformat(success).timestamp() if success else 0
                except (OSError, ValueError, KeyError):
                    value = 0
                lines.append(f"reka_{metric}_last_success_timestamp_seconds {value}")
            body = ("\n".join(lines) + "\n").encode()
            self.send_response(200)
            self.send_header("Content-Type", "text/plain; version=0.0.4")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)
        def log_message(self, *args):
            pass
    HTTPServer(("0.0.0.0", 9465), Handler).serve_forever()


def watchdog():
    path = Path(os.getenv("BACKUP_STATUS_DIR", "/status"))
    current = dt.datetime.now(dt.timezone.utc)
    missing = []
    for name, limit in (("backup", 18 * 3600), ("restore-check", 8 * 86400)):
        try:
            record = json.loads((path / (name + ".json")).read_text())
            if record.get("instance_id") != os.environ["SERVICE_INSTANCE_ID"]:
                raise ValueError("instance mismatch")
            timestamp = record.get("last_success_at") or (record["time"] if record["outcome"] == "success" else None)
            age = (current - dt.datetime.fromisoformat(timestamp)).total_seconds()
            if age > limit or age < -300:
                missing.append(name)
        except (OSError, ValueError, TypeError, KeyError):
            missing.append(name)
    if not missing:
        return
    summary = "Reka backups (%s): overdue %s" % (os.getenv("SERVICE_INSTANCE_ID"), ", ".join(missing))
    # "text" and "content" let Slack and Discord webhooks display the alert.
    alert = {"event": "reka_recovery_overdue", "instance_id": os.getenv("SERVICE_INSTANCE_ID"), "operations": missing, "time": now(),
             "text": summary, "content": summary}
    print(json.dumps(alert), flush=True)
    destination = os.getenv("BACKUP_ALERT_WEBHOOK_FILE")
    if destination and Path(destination).is_file():
        endpoint = Path(destination).read_text().strip()
        parsed = urlparse(endpoint)
        if parsed.scheme != "https" or not parsed.hostname or parsed.username or parsed.password:
            raise ValueError("alert destination must use HTTPS")
        request = Request(endpoint, data=json.dumps(alert).encode(), headers={"Content-Type": "application/json"}, method="POST")
        with urlopen(request, timeout=10) as response:
            response.read(4096)
    raise SystemExit("Backup/recovery verification is overdue")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("action", choices=["init", "backup", "restore-check", "restore", "metrics", "watchdog"])
    parser.add_argument("--snapshot", default="latest")
    args = parser.parse_args()
    if args.action == "watchdog":
        watchdog()
        return
    if args.action == "metrics":
        serve_metrics()
        return
    require_configuration()
    started = now()
    if args.action == "init":
        run("restic", "init")
        return
    try:
        with tempfile.TemporaryDirectory(prefix="reka-backup-", dir="/work") as directory:
            work = Path(directory)
            if args.action == "backup":
                backup(work)
            elif args.action == "restore-check":
                restore_check(work, args.snapshot)
            else:
                restore(work, args.snapshot)
        write_status(args.action, started, "success")
    except Exception:
        write_status(args.action, started, "failure")
        raise SystemExit("Recovery operation failed; inspect protected operator diagnostics")


if __name__ == "__main__":
    main()
