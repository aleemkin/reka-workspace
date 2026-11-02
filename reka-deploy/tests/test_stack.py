#!/usr/bin/env python3
"""Run real compiled services against an isolated PG schema; no paid calls."""
import argparse
import json
import os
from pathlib import Path
import secrets
import socket
import ssl
import subprocess
import tempfile
import time
from urllib.error import HTTPError, URLError
from urllib.parse import parse_qsl, unquote, urlencode, urlparse, urlunparse
from urllib.request import urlopen
import uuid


def port():
    with socket.socket() as s:
        s.bind(("127.0.0.1", 0))
        return s.getsockname()[1]


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--database-env", default="REKA_TEST_POSTGRES_DSN")
    args = p.parse_args()
    dsn = os.environ.get(args.database_env)
    if not dsn:
        raise SystemExit("Set an isolated PostgreSQL test DSN")
    root = Path(__file__).resolve().parents[2]
    binaries = root / "bin"
    for name in ("reka-server", "reka-llm", "reka-whisper", "reka-commerce", "rpc-health", "reka-pki"):
        if not (binaries / name).is_file():
            raise SystemExit("Run make build first")
    parsed = urlparse(dsn)
    pg = os.environ.copy()
    pg.update(PGHOST=parsed.hostname or "", PGPORT=str(parsed.port or 5432), PGUSER=unquote(parsed.username or ""), PGPASSWORD=unquote(parsed.password or ""), PGDATABASE=unquote(parsed.path.lstrip("/")))
    for key, value in parse_qsl(parsed.query):
        if key in ("host", "port", "sslmode", "sslrootcert"):
            pg[{"host": "PGHOST", "port": "PGPORT", "sslmode": "PGSSLMODE", "sslrootcert": "PGSSLROOTCERT"}[key]] = value
    schema = "stack_" + uuid.uuid4().hex
    def sql(text):
        return subprocess.run(["psql", "--no-psqlrc", "--set", "ON_ERROR_STOP=1"], input=text, env=pg, text=True, check=True, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE)
    sql("CREATE SCHEMA " + schema + ";")
    params = dict(parse_qsl(parsed.query))
    params["options"] = "-c search_path=" + schema
    isolated = urlunparse(parsed._replace(query=urlencode(params)))
    processes = []
    with tempfile.TemporaryDirectory(prefix="reka-grpc-stack-") as directory:
        work = Path(directory)
        try:
            subprocess.run([str(binaries / "reka-pki"), "--out", str(work / "pki")], check=True)
            base = {k: v for k, v in os.environ.items() if not k.startswith(("DATABASE_", "LLM_", "WHISPER_", "BILLING_", "RAZORPAY_", "GOOGLE_", "RPC_", "GEMINI_", "OTEL_", "PUBLIC_", "TRUSTED_", "DEPLOYMENT_", "TLS_", "MODEL", "CORE_DB_", "WORKER_", "CLOUDFLARE_"))}
            base.update(DEPLOYMENT_MODE="hosted", BILLING_MODE="shadow", GEMINI_PROJECT="test-project", STARTER_MODEL="test-model", BALANCED_MODEL="test-model", FLAGSHIP_MODEL="test-model", GOMAXPROCS="2")
            database = {**base, "DATABASE_URL": isolated}
            subprocess.run([str(binaries / "reka-server"), "db", "migrate"], env=database, check=True, stdout=subprocess.DEVNULL)
            for command in ("migrate", "activate"):
                subprocess.run([str(binaries / "reka-commerce"), "db", command], env=database, check=True, stdout=subprocess.DEVNULL)
            ports = {name: port() for name in ("core", "llm", "whisper", "commerce")}
            def env(role, extra):
                e = {**base, "RPC_CERT_FILE": str(work / "pki" / role / "tls.crt"), "RPC_KEY_FILE": str(work / "pki" / role / "tls.key"), "RPC_CA_FILE": str(work / "pki/ca.crt"), **extra}
                return e
            def start(name, e, arguments=()):
                log = (work / (name + ".log")).open("w+")
                proc = subprocess.Popen([str(binaries / name), *arguments], env=e, stdout=log, stderr=log)
                processes.append((proc, log))
                return proc
            commerce_env = env("commerce", {"DATABASE_URL": isolated, "RPC_LISTEN": "127.0.0.1:" + str(ports["commerce"]),"CLOUDFLARE_ACCOUNT_ID":"a"*32, "BILLING_CHECKPOINT_KEY": __import__("base64").b64encode(secrets.token_bytes(32)).decode()})
            start("reka-commerce", commerce_env)
            def wait_rpc(role, e):
                deadline = time.monotonic() + 20
                while time.monotonic() < deadline:
                    if subprocess.run([str(binaries / "rpc-health"), "--target", "127.0.0.1:" + str(ports[role])], env=e, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL).returncode == 0:
                        return
                    time.sleep(0.15)
                raise AssertionError(role + " did not become healthy")
            wait_rpc("commerce", commerce_env)
            llm_env = env("llm", {"RPC_LISTEN": "127.0.0.1:" + str(ports["llm"]), "COMMERCE_RPC_TARGET": "127.0.0.1:" + str(ports["commerce"]), "GEMINI_API_KEYS": "fixture-never-dispatched"})
            start("reka-llm", llm_env)
            token = work / "workers-ai-token"
            token.write_text("fixture-never-dispatched")
            token.chmod(0o600)
            whisper_env = env("whisper", {"RPC_LISTEN": "127.0.0.1:" + str(ports["whisper"]), "CLOUDFLARE_ACCOUNT_ID": "a" * 32, "CLOUDFLARE_AI_TOKEN_FILE": str(token),"COMMERCE_RPC_TARGET":"127.0.0.1:"+str(ports["commerce"])})
            whisper = start("reka-whisper", whisper_env)
            wait_rpc("llm", llm_env)
            wait_rpc("whisper", whisper_env)
            core_env = env("core", {"DATABASE_URL": isolated, "LLM_RPC_TARGET": "127.0.0.1:" + str(ports["llm"]), "WHISPER_RPC_TARGET": "127.0.0.1:" + str(ports["whisper"]), "COMMERCE_RPC_TARGET": "127.0.0.1:" + str(ports["commerce"]), "TLS_CERT_FILE": str(work / "pki/core/tls.crt"), "TLS_KEY_FILE": str(work / "pki/core/tls.key"), "PUBLIC_BASE_URL": "https://reka.aleemk.in"})
            start("reka-server", core_env, ("serve", "--data", str(work / "core"), "--https-addr", "127.0.0.1:" + str(ports["core"])))
            tls = ssl.create_default_context(cafile=str(work / "pki/ca.crt"))
            def request(path):
                try:
                    with urlopen("https://127.0.0.1:" + str(ports["core"]) + path, context=tls, timeout=3) as r:
                        return r.status, r.read(65536)
                except HTTPError as e:
                    return e.code, e.read(65536)
                except (URLError, TimeoutError):
                    return 0, b""
            def wait_status(path, code):
                deadline = time.monotonic() + 20
                while time.monotonic() < deadline:
                    if request(path)[0] == code:
                        return
                    time.sleep(0.15)
                raise AssertionError(path + " did not reach " + str(code))
            wait_status("/readyz", 200)
            if request("/api/v1/vaults")[0] != 401:
                raise AssertionError("public API accepted unauthenticated access")
            status, body = request("/healthz")
            if status != 200 or b'"tls_mode":"webpki"' not in body.replace(b" ", b""):
                raise AssertionError("hosted public TLS metadata incorrect")
            whisper.terminate()
            whisper.wait(timeout=10)
            wait_status("/readyz", 503)
            if request("/livez")[0] != 200:
                raise AssertionError("sidecar outage killed Core liveness")
            start("reka-whisper", whisper_env)
            wait_status("/readyz", 200)
            print("Real Core/LLM/Whisper/Commerce gRPC startup, mTLS, auth, readiness, dependency loss and recovery passed; no upstream calls.")
        except Exception:
            for proc, log in processes:
                if proc.poll() is not None:
                    log.flush()
                    log.seek(0)
                    print(log.read()[-4000:])
            raise
        finally:
            for proc, log in reversed(processes):
                if proc.poll() is None:
                    proc.terminate()
                    try:
                        proc.wait(timeout=35)
                    except subprocess.TimeoutExpired:
                        proc.kill()
                        proc.wait()
                log.close()
            sql("DROP SCHEMA " + schema + " CASCADE;")


if __name__ == "__main__":
    main()
