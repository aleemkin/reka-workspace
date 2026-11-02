#!/usr/bin/env python3
"""Check production dependency boundaries independently of integration-test fixtures."""
from pathlib import Path
import subprocess

ROOT = Path(__file__).resolve().parents[1]


def dependencies(*packages):
    return subprocess.check_output(["go", "list", "-deps", *packages], cwd=ROOT, text=True).splitlines()


def reject(label, packages, forbidden):
    # UUID support uses the standard driver.Value interface without a SQL pool or registered driver.
    violations = [dep for dep in dependencies(*packages) if any(dep == prefix or (prefix != "database/sql" and dep.startswith(prefix + "/")) for prefix in forbidden)]
    if violations:
        raise SystemExit(label + " crosses its dependency boundary:\n" + "\n".join(violations))


def main():
    reject("Inference", ["./reka-inference/cmd/server", "./reka-inference/cmd/whisper"],
           ["database/sql", "github.com/jackc/pgx", "modernc.org/sqlite", "github.com/aleemkin/reka-core", "github.com/aleemkin/reka-commerce"])
    reject("Production test infrastructure",
           ["./reka-core/cmd/server", "./reka-inference/cmd/server", "./reka-inference/cmd/whisper",
            "./reka-commerce/cmd/server", "./reka-platform/cmd/health", "./reka-platform/cmd/pki"],
           ["github.com/aleemkin/reka-core/internal/testkit", "github.com/aleemkin/reka-core/internal/store/testdb",
            "github.com/aleemkin/reka-inference/internal/testkit", "github.com/aleemkin/reka-platform/testdb",
            "github.com/aleemkin/reka-platform/transport/testkit"])
    # Core may import only the explicit shared PostgreSQL coordination packages.
    core = dependencies("./reka-core/cmd/server")
    allowed = {"github.com/aleemkin/reka-commerce/bootstrap", "github.com/aleemkin/reka-commerce/coordination"}
    violations = [dep for dep in core if dep.startswith("github.com/aleemkin/reka-commerce") and dep not in allowed]
    if violations:
        raise SystemExit("Core imports Commerce implementation:\n" + "\n".join(violations))
    reject("Contracts", ["./reka-contracts/..."],
           ["database/sql", "github.com/aleemkin/reka-core", "github.com/aleemkin/reka-inference", "github.com/aleemkin/reka-commerce", "github.com/aleemkin/reka-platform"])
    reject("Platform", ["./reka-platform/..."],
           ["github.com/aleemkin/reka-core", "github.com/aleemkin/reka-inference", "github.com/aleemkin/reka-commerce", "github.com/aleemkin/reka-contracts"])
    print("Production module dependency boundaries passed.")


if __name__ == "__main__":
    main()
