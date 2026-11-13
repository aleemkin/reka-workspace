#!/usr/bin/env python3
"""Overlay a validated static service binary on a digest-pinned local runtime.

Run on the k3s host as root. This offline release path reuses existing runtime
layers (including ffmpeg/CA certificates); normal CI builds use Dockerfile.
Produces an OCI archive and prints the immutable image reference. After import,
register that reference with `k3s ctr -n k8s.io images tag TAG PINNED_REF` so
Kubernetes can resolve the digest from the local image cache. No credentials
are read. Containerd validates all content when importing the resulting archive.
"""
import argparse
import copy
import datetime
import gzip
import hashlib
import io
import json
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile


def encoded(value):
    return json.dumps(value, separators=(",", ":"), sort_keys=True).encode()


def digest(data):
    return "sha256:" + hashlib.sha256(data).hexdigest()


def content(ref):
    if not re.fullmatch(r"sha256:[0-9a-f]{64}", ref):
        raise ValueError("Invalid content digest")
    data = subprocess.check_output(["k3s", "ctr", "-n", "k8s.io", "content", "get", ref])
    if digest(data) != ref:
        raise ValueError("Containerd content digest mismatch")
    return data


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--base", required=True)
    parser.add_argument("--binary", type=Path, required=True)
    parser.add_argument("--name", required=True)
    parser.add_argument("--output", type=Path, required=True)
    args = parser.parse_args()
    if not re.fullmatch(r".+@sha256:[0-9a-f]{64}", args.base):
        raise ValueError("Base must be pinned by digest")
    if args.binary.name not in {"reka-core", "reka-commerce", "reka-inference"}:
        raise ValueError("Only Reka service binaries are supported")
    manifest = json.loads(content(args.base.split("@", 1)[1]))
    while "manifests" in manifest:
        candidates = [item for item in manifest["manifests"] if item.get("platform", {}).get("architecture") == "amd64" and item.get("platform", {}).get("os") == "linux"]
        if len(candidates) != 1:
            raise ValueError("Image index does not identify exactly one linux/amd64 runtime")
        manifest = json.loads(content(candidates[0]["digest"]))
    config = json.loads(content(manifest["config"]["digest"]))
    if config["config"]["Entrypoint"] != ["/usr/local/bin/" + args.binary.name]:
        raise ValueError("Runtime entrypoint differs from supplied binary")
    if args.binary.read_bytes()[:4] != b"\x7fELF":
        raise ValueError("Supplied binary is not ELF")
    with tempfile.TemporaryDirectory(prefix="reka-image-") as temporary:
        directory = Path(temporary)
        layer_tar = directory / "binary.tar"
        with tarfile.open(layer_tar, "w") as archive:
            item = tarfile.TarInfo("usr/local/bin/" + args.binary.name)
            item.size = args.binary.stat().st_size
            item.mode = 0o755
            item.uid = item.gid = 0
            item.mtime = 0
            with args.binary.open("rb") as binary:
                archive.addfile(item, binary)
        raw = layer_tar.read_bytes()
        layer = gzip.compress(raw, compresslevel=6, mtime=0)
        config = copy.deepcopy(config)
        config["created"] = datetime.datetime.now(datetime.timezone.utc).isoformat()
        config["rootfs"]["diff_ids"].append(digest(raw))
        config.setdefault("history", []).append({"created": config["created"], "created_by": "Reka validated static binary overlay"})
        config_data = encoded(config)
        manifest["config"]["digest"] = digest(config_data)
        manifest["config"]["size"] = len(config_data)
        layer_type = "application/vnd.oci.image.layer.v1.tar+gzip" if "oci" in manifest["mediaType"] else "application/vnd.docker.image.rootfs.diff.tar.gzip"
        manifest["layers"].append({"mediaType": layer_type, "digest": digest(layer), "size": len(layer)})
        manifest_data = encoded(manifest)
        ref = digest(manifest_data)
        descriptor = {"mediaType": manifest["mediaType"], "digest": ref, "size": len(manifest_data), "annotations": {"org.opencontainers.image.ref.name": args.name}}
        blobs = {digest(config_data): config_data, digest(layer): layer, ref: manifest_data}
        for previous in manifest["layers"][:-1]:
            blobs[previous["digest"]] = content(previous["digest"])
        with tarfile.open(args.output, "w") as archive:
            files = {"oci-layout": encoded({"imageLayoutVersion": "1.0.0"}), "index.json": encoded({"schemaVersion": 2, "manifests": [descriptor]})}
            files.update({"blobs/sha256/" + key.split(":")[1]: value for key, value in blobs.items()})
            for name, value in files.items():
                item = tarfile.TarInfo(name)
                item.size = len(value)
                item.mode = 0o644
                archive.addfile(item, io.BytesIO(value))
        print(args.name.split(":")[0] + "@" + ref)


if __name__ == "__main__":
    main()
