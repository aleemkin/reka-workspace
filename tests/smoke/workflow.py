#!/usr/bin/env python3
"""Exercise a running Reka deployment using a disposable test vault."""
import argparse
import hashlib
import io
import json
import os
from pathlib import Path
import time
import urllib.error
import urllib.request
import uuid
import wave


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--url", default="http://localhost:8080")
    parser.add_argument("--recording", type=Path, help="A spoken WAV for deployments using real transcription")
    parser.add_argument("--pause-after-confirm", action="store_true")
    args = parser.parse_args()
    token = os.environ.get("REKA_SMOKE_TOKEN")

    def api(method, path, body=None, status=200):
        headers = {"Authorization": f"Bearer {token}"} if token else {}
        payload = None if body is None else json.dumps(body).encode()
        if payload is not None:
            headers["Content-Type"] = "application/json"
        request = urllib.request.Request(args.url.rstrip("/") + "/api/v1/" + path, payload, headers, method=method)
        try:
            with urllib.request.urlopen(request, timeout=25) as response:
                if response.status != status:
                    raise RuntimeError(f"Unexpected HTTP status {response.status} on {path}")
                return json.load(response)
        except urllib.error.HTTPError as error:
            raise RuntimeError(f"HTTP {error.code} on {path}") from None

    if not token:
        token = api("POST", "auth/development", {})["token"]
    name = "smoke-" + uuid.uuid4().hex
    api("POST", "vaults", {"vault_id": name, "name": name})
    vault = "vaults/" + name
    note = {
        "_id": "Respiration.md",
        "note_id": "smoke-note",
        "content": "# Cellular respiration\n\nMitochondria generate ATP during cellular respiration. ATP supplies energy for many cellular processes.",
    }
    replicated = api("POST", vault + "/sync/_bulk_docs", {"docs": [note]}, status=201)
    if not replicated[0].get("ok") or api("GET", vault + "/sync/Respiration.md")["content"] != note["content"]:
        raise RuntimeError("The test note did not replicate")

    deadline = time.monotonic() + 180
    while True:
        question = api("POST", vault + "/practice/acquire", {})
        if not question["done"]:
            break
        if time.monotonic() >= deadline:
            raise RuntimeError("The synchronized note did not produce a question")
        time.sleep(2)

    target = "attempts/" + question["attempt_id"]
    with io.BytesIO() as buffer:
        with wave.open(buffer, "wb") as audio:
            audio.setparams((1, 2, 16000, 0, "NONE", "not compressed"))
            audio.writeframes(b"\0\0" * 48000)
        recording = args.recording.read_bytes() if args.recording else buffer.getvalue()
    grant = api("POST", target + "/recording", {"size": len(recording), "sha256": hashlib.sha256(recording).hexdigest()})
    request = urllib.request.Request(grant["url"], recording, {"If-None-Match": "*", "Content-Type": "application/octet-stream"}, method="PUT")
    try:
        with urllib.request.urlopen(request, timeout=25):
            pass
    except urllib.error.HTTPError as error:
        raise RuntimeError(f"Recording bucket returned HTTP {error.code}") from None
    for _ in range(2):
        api("POST", target + "/recording/confirm", {"key": grant["key"]}, status=202)
    if args.pause_after_confirm:
        input("Recording confirmed. Start or restart transcription, then press Enter. ")
    deadline = time.monotonic() + 180
    while True:
        status = api("GET", target + "/status?wait=0")
        if status["status"] == "completed":
            break
        if status["status"] == "failed" or time.monotonic() >= deadline:
            raise RuntimeError(f"Practice did not complete. State {status.get('pipeline_state')}")
        time.sleep(2)
    feedback = api("GET", target + "/evaluation")
    analytics = api("GET", vault + "/analytics")
    if not feedback.get("review") or not feedback.get("transcript") or analytics["total_reviews"] != 1:
        raise RuntimeError("Expected one graded transcript and one FSRS review")
    print(f"Passed replication, question generation, recording replay, and FSRS for {name}.")


if __name__ == "__main__":
    main()
