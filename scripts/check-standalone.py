#!/usr/bin/env python3
"""Test an isolated source copy; never consult parent modules or operator data."""
import argparse
import os
from pathlib import Path
import shutil
import subprocess
import tempfile


ROOT = Path(__file__).resolve().parents[1]
EXCLUDED = {".git", ".secrets", ".generated", ".env", "bin", "dist", "__pycache__", ".pytest_cache", "node_modules", ".dart_tool", ".gradle", "build", "key.properties", "local.properties", ".flutter-plugins-dependencies"}


def ignored(directory, names):
    return [n for n in names if n in EXCLUDED or n.startswith(".env.") or n.endswith((".pyc", ".db", ".db-shm", ".db-wal", ".sqlite", ".key", ".pem", ".gguf", ".bin", ".wav", ".jks", ".keystore"))]


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--build", action="store_true", help="also build all static binaries in the temporary copy")
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="reka-standalone-") as directory:
        source = Path(directory) / "workspace"
        shutil.copytree(ROOT, source, ignore=ignored, symlinks=True)
        for p in source.rglob("*"):
            if p.is_symlink() and not p.resolve().is_relative_to(source):
                raise SystemExit("External source symlink: " + str(p.relative_to(source)))
        env = {k: v for k, v in os.environ.items() if k not in {"GOWORK", "GOFLAGS", "DATABASE_URL"}}
        env["GOWORK"] = str(source / "go.work")
        for command in [["./scripts/test-postgres.sh", "make", "test", "vet", "deployment-test"]] + ([["make", "build"]] if args.build else []):
            subprocess.run(command, cwd=source, env=env, check=True)
        for component in ["reka-core", "reka-inference", "reka-commerce", "reka-contracts", "reka-platform"]:
            subprocess.run(["go", "list", "./..."], cwd=source / component,
                           env=env, check=True, stdout=subprocess.DEVNULL)
    print("Standalone source copy passed outside the original repository.")


if __name__ == "__main__":
    main()
