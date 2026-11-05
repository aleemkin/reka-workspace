#!/usr/bin/env python3
"""Create private configuration stubs; supply gateway/Cloudflare keys out of band."""
import argparse
import base64
import json
import os
from pathlib import Path
import secrets


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--directory", type=Path, required=True)
    a = p.parse_args()
    os.umask(0o077)
    a.directory.mkdir(mode=0o700, parents=True, exist_ok=True)
    files = {
        "database-password": secrets.token_urlsafe(36),
        "grafana-admin-password": secrets.token_urlsafe(36),
        "workers-ai-token": "REPLACE_WITH_ACCOUNT_SCOPED_WORKERS_AI_TOKEN",
        "core.json": json.dumps({"GOOGLE_CLIENT_ID": "", "GOOGLE_CLIENT_SECRET": "", "NATIVE_CLIENTS": json.dumps([
            {"client_id": "obsidian", "redirect_uris": ["obsidian://reka/auth"]},
            {"client_id": "android", "redirect_uris": ["in.aleemk.reka://oauth/callback"]},
        ], separators=(",", ":"))}, indent=2),
        "llm.json": json.dumps({"GEMINI_API_KEYS": "REPLACE_WITH_GEMINI_API_KEY"}, indent=2),
        "commerce.json": json.dumps({"BILLING_CHECKPOINT_KEY": base64.b64encode(secrets.token_bytes(32)).decode(), "BILLING_RATES_JSON": "[]", "RAZORPAY_ENVIRONMENT": "test", "RAZORPAY_KEY_ID": "", "RAZORPAY_KEY_SECRET": "", "RAZORPAY_WEBHOOK_SECRET": ""}, indent=2),
        "r2-backup.json": json.dumps({"RESTIC_REPOSITORY": "s3:https://REPLACE_ACCOUNT_ID.r2.cloudflarestorage.com/REPLACE_BUCKET/reka", "RESTIC_PASSWORD": secrets.token_urlsafe(48), "AWS_ACCESS_KEY_ID": "REPLACE_WITH_BUCKET_SCOPED_ACCESS_KEY", "AWS_SECRET_ACCESS_KEY": "REPLACE_WITH_BUCKET_SCOPED_SECRET_KEY", "AWS_DEFAULT_REGION": "auto"}, indent=2),
    }
    for name, value in files.items():
        target = a.directory / name
        if target.exists():
            continue
        with target.open("x") as f:
            f.write(value + "\n")
    print("Private stubs prepared. Replace placeholders and add tunnel-credentials.json before applying.")


if __name__ == "__main__":
    main()
