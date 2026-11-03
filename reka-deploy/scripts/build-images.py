#!/usr/bin/env python3
"""Build workspace images; optional explicit push records immutable coordinates."""
import argparse
import json
from pathlib import Path
import re
import subprocess
import tempfile


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--registry", default="ghcr.io/aleemkin")
    p.add_argument("--tag", default="workspace")
    p.add_argument("--push", action="store_true")
    p.add_argument("--platform", help="linux/amd64 or linux/arm64; a comma-separated multi-platform build requires --push")
    p.add_argument("--build-network", choices=["default","host"], default="default")
    p.add_argument("--output", type=Path)
    a = p.parse_args()
    platforms = a.platform.split(",") if a.platform else []
    if any(p not in ("linux/amd64", "linux/arm64") for p in platforms) or (len(platforms) > 1 and not a.push):
        p.error("invalid platform; multiple platforms require --push")
    if not re.fullmatch(r"[a-zA-Z0-9./_-]+", a.registry) or not re.fullmatch(r"[a-zA-Z0-9_.-]+", a.tag):
        raise SystemExit("Invalid registry or tag")
    workspace = Path(__file__).resolve().parents[2]
    images = {}
    for name, folder, service in [("core", "reka-core", None), ("llm", "reka-inference", "server"), ("whisper", "reka-inference", "whisper"), ("commerce", "reka-commerce", None), ("backup", "reka-deploy/backup", None), ("collector", "reka-deploy/observability/collector", None)]:
        image = a.registry + "/reka-" + name + ":" + a.tag
        cmd = ["docker", *( ["buildx", "build"] if a.push else ["build"] ), "--network", a.build_network, "-f", str(workspace / folder / "Dockerfile"), "-t", image]
        if a.platform:
            cmd += ["--platform", a.platform]
        if service:
            cmd += ["--build-arg", "SERVICE=" + service]
        context = str(workspace / folder if name in ("backup", "collector") else workspace)
        with tempfile.TemporaryDirectory(prefix="reka-image-metadata-") as temporary:
            metadata = Path(temporary) / "image.json"
            if a.push:
                cmd += ["--push", "--metadata-file", str(metadata)]
            subprocess.run(cmd + [context], check=True)
            if a.push:
                digest = json.loads(metadata.read_text()).get("containerimage.digest", "")
                if not re.fullmatch(r"sha256:[a-f0-9]{64}", digest):
                    raise SystemExit("Published image digest missing")
                images[name] = a.registry + "/reka-" + name + "@" + digest
    if a.output:
        a.output.parent.mkdir(parents=True, exist_ok=True)
        a.output.write_text(json.dumps({"images": images}, indent=2) + "\n")


if __name__ == "__main__":
    main()
