#!/usr/bin/env python3
"""Build static Linux artifacts for AMD64 and ARM64 without publishing."""
import argparse
import gzip
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parents[1]
COMMANDS = {"reka-server": "reka-core/cmd/server", "reka-llm": "reka-inference/cmd/server",
            "reka-whisper": "reka-inference/cmd/whisper", "reka-commerce": "reka-commerce/cmd/server",
            "rpc-health": "reka-platform/cmd/health", "reka-pki": "reka-platform/cmd/pki"}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--version", default="workspace")
    parser.add_argument("--arch", choices=["amd64", "arm64", "all"], default="all")
    parser.add_argument("--output", type=Path, default=ROOT / "dist")
    args = parser.parse_args()
    if not re.fullmatch(r"[a-zA-Z0-9._-]+", args.version):
        raise SystemExit("Invalid release version")
    args.output.mkdir(parents=True, exist_ok=True)
    metadata = {"version": args.version, "artifacts": {}}
    with tempfile.TemporaryDirectory(prefix="reka-release-") as directory:
        for arch in (["amd64", "arm64"] if args.arch == "all" else [args.arch]):
            work = Path(directory) / arch
            work.mkdir()
            env = {**os.environ, "CGO_ENABLED": "0", "GOOS": "linux", "GOARCH": arch, "GOWORK": str(ROOT / "go.work")}
            for name, source in COMMANDS.items():
                binary = work / name
                subprocess.run(["go", "build", "-trimpath", '-ldflags=-s -w', "-o", str(binary), "./" + source], cwd=ROOT, env=env, check=True)
                for flag, marker in [("-l", "INTERP"), ("-d", "NEEDED")]:
                    if marker in subprocess.check_output(["readelf", flag, str(binary)], text=True):
                        raise SystemExit(name + " has a dynamic dependency")
            archive = args.output / ("reka-" + args.version + "-linux-" + arch + ".tar.gz")
            with archive.open("wb") as out, gzip.GzipFile(filename="", fileobj=out, mode="wb", mtime=0) as zipped, tarfile.open(fileobj=zipped, mode="w") as tar:
                for binary in sorted(work.iterdir()):
                    info = tar.gettarinfo(str(binary), arcname=binary.name)
                    info.uid = info.gid = info.mtime = 0
                    info.uname = info.gname = ""
                    with binary.open("rb") as source:
                        tar.addfile(info, source)
            metadata["artifacts"][arch] = {"file": archive.name, "sha256": hashlib.sha256(archive.read_bytes()).hexdigest()}
    (args.output / "SHA256SUMS").write_text("".join(v["sha256"] + "  " + v["file"] + "\n" for v in metadata["artifacts"].values()))
    (args.output / "release.json").write_text(json.dumps(metadata, indent=2) + "\n")
    print("Static release archives and checksums written to " + str(args.output))


if __name__ == "__main__":
    main()
