#!/usr/bin/env python3
"""Package standalone source without credentials, runtime data or build outputs."""
import argparse
import gzip
import hashlib
from pathlib import Path
import re
import tarfile

ROOT = Path(__file__).resolve().parents[1]
EXCLUDED = {".git", ".secrets", ".generated", ".env", "bin", "dist", "__pycache__", ".pytest_cache"}


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--output", type=Path, default=ROOT / "dist")
    p.add_argument("--version", required=True)
    args = p.parse_args()
    if not re.fullmatch(r"[a-zA-Z0-9._-]+", args.version):
        p.error("invalid version")
    args.output.mkdir(parents=True, exist_ok=True)
    output_root = args.output.resolve()
    if ROOT.is_relative_to(output_root):
        p.error("output must not be the source root or its ancestor")
    archive = args.output / ("reka-" + args.version + "-source.tar.gz")
    with archive.open("wb") as output, gzip.GzipFile(filename="", fileobj=output, mode="wb", mtime=0) as zipped, tarfile.open(fileobj=zipped, mode="w") as tar:
        for source in sorted(ROOT.rglob("*")):
            if source.resolve().is_relative_to(output_root):
                continue
            relative = source.relative_to(ROOT)
            if any(x in EXCLUDED or x.startswith(".env.") for x in relative.parts) or source.suffix in (".pyc", ".db", ".sqlite", ".key", ".pem", ".gguf", ".bin", ".wav"):
                continue
            if source.is_symlink():
                raise SystemExit("Source packages do not include symlinks: " + str(relative))
            if source.is_file():
                info = tar.gettarinfo(str(source), arcname="reka-workspace/" + str(relative))
                info.uid = info.gid = info.mtime = 0
                info.uname = info.gname = ""
                with source.open("rb") as content:
                    tar.addfile(info, content)
    digest = hashlib.sha256(archive.read_bytes()).hexdigest()
    (args.output / (archive.name + ".sha256")).write_text(digest + "  " + archive.name + "\n")
    print("Standalone source archive written to " + str(archive))


if __name__ == "__main__":
    main()
