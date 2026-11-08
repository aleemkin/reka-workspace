#!/usr/bin/env python3
"""Run inside the backup image with --network none; all data and keys are disposable."""
import importlib.util
import json
import os
from pathlib import Path
import subprocess
import tempfile
import threading
import time

spec = importlib.util.spec_from_file_location("backup", "/usr/local/lib/reka-backup.py")
backup = importlib.util.module_from_spec(spec)
spec.loader.exec_module(backup)

# The chart supplies the CA file through PGSSLROOTCERT; stray connection fields
# from the environment must still be ignored in favor of the URL.
os.environ.update({"PGSSLROOTCERT": "/etc/postgres-ca/ca.crt", "PGPASSWORD": "stray"})
checked = backup.database_env("postgres://reka:secret@db.example/reka?sslmode=verify-full")
assert checked["PGSSLROOTCERT"] == "/etc/postgres-ca/ca.crt", "CA file location dropped"
assert checked["PGPASSWORD"] == "secret" and checked["PGSSLMODE"] == "verify-full", "URL fields not applied"
del os.environ["PGSSLROOTCERT"], os.environ["PGPASSWORD"]

with tempfile.TemporaryDirectory(prefix="reka-recovery-test-", dir="/work") as directory:
    base = Path(directory)
    pg = base / "source"
    socket = base / "socket"
    socket.mkdir(mode=0o700)
    backup.run("initdb", "--pgdata", str(pg), "--auth-local=trust", "--no-locale")
    backup.run("pg_ctl", "--pgdata", str(pg), "--log", str(base / "source.log"), "--options", "-c listen_addresses='' -c unix_socket_directories=" + str(socket), "--wait", "start")
    for listener_table in ("/proc/net/tcp", "/proc/net/tcp6"):
        assert all(line.split()[3] != "0A" for line in Path(listener_table).read_text().splitlines()[1:]), listener_table
    source = "postgres://reka@/postgres?host=" + str(socket)
    os.environ.update({"DATABASE_URL": source, "RESTIC_REPOSITORY": str(base / "encrypted-repository"),
                       "RESTIC_PASSWORD": "ephemeral-test-key-never-used-in-production", "SERVICE_INSTANCE_ID": "recovery-test"})
    os.environ.update(backup.database_env(source))
    try:
        # Local encrypted restic is a deliberate fixture. Production validation
        # still requires an independent HTTPS S3 repository and operator keys.
        backup.run("restic", "init")
        backup.run("psql", "--set", "ON_ERROR_STOP=1", "--command", """
CREATE TABLE notes(id TEXT PRIMARY KEY,content TEXT NOT NULL,audio BYTEA NOT NULL,schedule DOUBLE PRECISION NOT NULL);
INSERT INTO notes VALUES('fixture','private-test-content',decode('000102ff','hex'),1.23456789012345);
CREATE TABLE usage_fixture(id TEXT PRIMARY KEY,model TEXT NOT NULL,neurons BIGINT NOT NULL);
INSERT INTO usage_fixture VALUES('call','fixture-model',42);
CREATE TABLE commerce_control(id INTEGER PRIMARY KEY,recovery_ok INTEGER,reconciliation_ok INTEGER,updated_at BIGINT);
INSERT INTO commerce_control VALUES(1,1,1,0);
CREATE TABLE commerce_entries(journal_id TEXT,account TEXT,amount_units BIGINT);
INSERT INTO commerce_entries VALUES('entry','customer:fixture',100),('entry','platform:funding',-100);
""")
        snapshot = base / "snapshot"
        snapshot.mkdir()
        backup.backup(snapshot)
        check = base / "check"
        check.mkdir()
        backup.restore_check(check, "latest")
        backup.run("createdb", "--maintenance-db", source, "recovered")
        destination = "postgres://reka@/recovered?host=" + str(socket)
        os.environ["RESTORE_DATABASE_URL"] = destination
        recovery = base / "recover"
        recovery.mkdir()
        env = backup.database_env(destination)
        observations = []
        stop = threading.Event()
        def observe_controls():
            while not stop.is_set():
                result = subprocess.run(["psql", "--no-psqlrc", "--tuples-only", "--no-align", "--command", "SELECT recovery_ok,reconciliation_ok FROM commerce_control WHERE id=1"], env=env, text=True, capture_output=True)
                if result.returncode == 0 and result.stdout.strip():
                    observations.append(result.stdout.strip())
                stop.wait(0.03)
        original_run = backup.run
        def delayed_restore(*args, **kwargs):
            result = original_run(*args, **kwargs)
            if args[0] == "pg_restore":
                if "--file" in args:
                    # Keep the restored objects uncommitted long enough for a
                    # separate connection to catch any exposed open controls.
                    with Path(args[args.index("--file") + 1]).open("a") as sql:
                        sql.write("\nSELECT pg_sleep(1);\n")
                else:
                    # This exposes the previous commit-then-pause implementation.
                    time.sleep(1)
            return result
        observer = threading.Thread(target=observe_controls)
        observer.start()
        backup.run = delayed_restore
        try:
            backup.restore(recovery, "latest")
            time.sleep(0.15)
        finally:
            backup.run = original_run
            stop.set()
            observer.join(timeout=10)
        assert observations and set(observations) == {"0|0"}, observations
        values = backup.run("psql", "--tuples-only", "--no-align", "--command", "SELECT content,encode(audio,'hex'),schedule FROM notes", env=env, capture=True).stdout.strip()
        assert values == "private-test-content|000102ff|1.23456789012345", values
        gates = backup.run("psql", "--tuples-only", "--no-align", "--command", "SELECT recovery_ok,reconciliation_ok FROM commerce_control WHERE id=1", env=env, capture=True).stdout.strip()
        assert gates == "0|0", gates
        # Repeating recovery over a nonempty destination must fail before writes.
        try:
            backup.restore(recovery, "latest")
        except ValueError:
            pass
        else:
            raise AssertionError("nonempty destination was accepted")
        # A failed validation must roll back restored data and activation too.
        backup.run("createdb", "--maintenance-db", source, "rejected")
        rejected = "postgres://reka@/rejected?host=" + str(socket)
        os.environ["RESTORE_DATABASE_URL"] = rejected
        def invalid_journal(*args, **kwargs):
            result = original_run(*args, **kwargs)
            if args[0] == "pg_restore" and "--file" in args:
                with Path(args[args.index("--file") + 1]).open("a") as sql:
                    sql.write("\nINSERT INTO public.commerce_entries VALUES('unbalanced','fixture',1);\n")
            return result
        backup.run = invalid_journal
        rollback = base / "rollback"
        rollback.mkdir()
        try:
            try:
                backup.restore(rollback, "latest")
            except subprocess.CalledProcessError:
                pass
            else:
                raise AssertionError("unbalanced journal restore was accepted")
        finally:
            backup.run = original_run
        env = backup.database_env(rejected)
        tables = backup.run("psql", "--tuples-only", "--no-align", "--command", "SELECT count(*) FROM pg_tables WHERE schemaname NOT IN ('pg_catalog','information_schema')", env=env, capture=True).stdout.strip()
        assert tables == "0", tables
        print("PASS: encrypted backup, retention, isolated zero-TCP restore, complete namespaces, exact blob/float data, atomically paused billing gates, rollback on unbalanced journal, nonempty destination rejection")
    finally:
        backup.run("pg_ctl", "--pgdata", str(pg), "--mode", "fast", "--wait", "stop")
