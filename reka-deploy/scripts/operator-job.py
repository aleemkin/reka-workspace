#!/usr/bin/env python3
"""Run a bounded operator command with a separately mounted operator identity."""
import argparse
import json
import subprocess
import uuid


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--kubectl", default="kubectl")
    p.add_argument("command", nargs=argparse.REMAINDER)
    a = p.parse_args()
    if not a.command or a.command[0] not in ("billing", "token", "vault"):
        raise SystemExit("Select a billing, token, or vault operator command; never pass secrets in arguments")
    role = "commerce" if a.command[0] == "billing" else "core"
    source = json.loads(subprocess.check_output([a.kubectl, "-n", "reka", "get", "deployment", "reka-" + role, "-o", "json"], text=True))
    template = source["spec"]["template"]
    template["metadata"] = {"labels": {"app": "reka-operator"}}
    pod = template["spec"]
    pod["restartPolicy"] = "Never"
    for volume in pod["volumes"]:
        if volume["name"] == "rpc":
            volume["secret"]["secretName"] = "reka-operator-tls"
    container = pod["containers"][0]
    container["args"] = a.command
    for key in ("startupProbe", "readinessProbe", "livenessProbe", "ports"):
        container.pop(key, None)
    name = "reka-operator-" + uuid.uuid4().hex[:10]
    job = {"apiVersion": "batch/v1", "kind": "Job", "metadata": {"namespace": "reka", "name": name}, "spec": {"activeDeadlineSeconds": 300, "backoffLimit": 0, "ttlSecondsAfterFinished": 86400, "template": template}}
    subprocess.run([a.kubectl, "create", "-f", "-"], input=json.dumps(job), text=True, check=True)
    print("Inspect protected operator job status/logs:", name)


if __name__ == "__main__":
    main()
