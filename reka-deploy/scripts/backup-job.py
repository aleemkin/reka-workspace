#!/usr/bin/env python3
"""Run one backup/recovery operation using the existing protected job template."""
import argparse
import json
import subprocess
import uuid


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("action", choices=["init", "backup", "restore-check", "watchdog"])
    p.add_argument("--kubectl", default="kubectl")
    a = p.parse_args()
    source = "reka-" + a.action if a.action in ("restore-check", "watchdog") else "reka-backup"
    template = json.loads(subprocess.check_output([a.kubectl, "-n", "reka", "get", "cronjob", source, "-o", "json"], text=True))
    spec = template["spec"]["jobTemplate"]["spec"]
    spec["backoffLimit"] = 0
    spec["template"]["spec"]["containers"][0]["args"] = [a.action]
    name = "reka-" + a.action + "-" + uuid.uuid4().hex[:10]
    job = {"apiVersion": "batch/v1", "kind": "Job", "metadata": {"name": name, "namespace": "reka"}, "spec": spec}
    subprocess.run([a.kubectl, "create", "-f", "-"], input=json.dumps(job), text=True, check=True)
    subprocess.run([a.kubectl,"-n","reka","wait","--for=condition=complete","job/"+name,"--timeout=14400s"],check=True)
    print("Operation completed. Inspect protected logs:", name)


if __name__ == "__main__":
    main()
