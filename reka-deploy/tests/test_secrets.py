"""Keep cloud exporter credentials private and optional for other deployment modes."""
import base64
import contextlib
import importlib.util
import io
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

SCRIPT = Path(__file__).resolve().parents[1] / "scripts/apply-secrets.py"
spec = importlib.util.spec_from_file_location("apply_secrets", SCRIPT)
secrets = importlib.util.module_from_spec(spec)
spec.loader.exec_module(secrets)


def private_file(directory, name, value):
    path = directory / name
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(value)
    path.chmod(0o600)
    return path


class SecretTests(unittest.TestCase):
    def test_apply_optional_cloud_header_through_stdin(self):
        with tempfile.TemporaryDirectory() as temporary:
            directory = Path(temporary)
            files = {"pki/ca.crt": b"test-ca", "database-password": b"p" * 32,
                     "workers-ai-token": b"test-token", "tunnel-credentials.json":
                     json.dumps(dict.fromkeys(("AccountTag", "TunnelSecret", "TunnelID"), "test")).encode()}
            files.update({name + ".json": b"{}" for name in ("core", "llm", "commerce", "r2-backup")})
            for role in ("core", "llm", "whisper", "commerce", "operator", "telemetry"):
                files.update({f"pki/{role}/{name}": b"test-tls" for name in ("tls.crt", "tls.key")})
            for name, value in files.items():
                private_file(directory, name, value)
            for header in (None, b"Basic dGVzdDp0ZXN0\n", b"Bearer test-token\r\n", b"Bearer no-newline"):
                with self.subTest(header_present=header is not None):
                    if header is not None:
                        private_file(directory, "telemetry-cloud-authorization", header)
                    output = io.StringIO()
                    with patch("sys.argv", [str(SCRIPT), "--directory", str(directory), "--kubectl", "test-kubectl"]), \
                            patch.object(secrets.subprocess, "run") as run, \
                            contextlib.redirect_stdout(output), contextlib.redirect_stderr(output):
                        secrets.main()
                    self.assertEqual(output.getvalue(), "")
                    self.assertEqual(run.call_args.args, (["test-kubectl", "apply", "-f", "-"],))
                    items = json.loads(run.call_args.kwargs["input"])["items"]
                    cloud = [item for item in items if item["metadata"]["name"] == "reka-telemetry-cloud"]
                    self.assertEqual(len(cloud), int(header is not None))
                    if header is not None:
                        self.assertEqual(cloud[0]["metadata"]["namespace"], "reka")
                        self.assertEqual(base64.b64decode(cloud[0]["data"]["authorization"]), header.rstrip(b"\r\n"))
                        self.assertTrue(all("authorization" not in item["data"] for item in items if item is not cloud[0]))

    def test_invalid_headers_are_rejected_without_disclosing_contents(self):
        with tempfile.TemporaryDirectory() as temporary:
            directory = Path(temporary)
            for header in (b"", b" \n", b"Bearer private\nInjected: value", b"Bearer private\rInjected: value",
                           b"Bearer private\n\n", b"Bearer private\r", b"Bearer\tprivate", b"Bearer private\x00", b"Bearer \xff"):
                with self.subTest(header_length=len(header)):
                    private_file(directory, "telemetry-cloud-authorization", header)
                    with self.assertRaisesRegex(ValueError, "nonempty printable single-line header") as caught:
                        secrets.cloud_authorization(directory)
                    self.assertNotIn("private", str(caught.exception))

    def test_cloud_header_requires_a_private_regular_file(self):
        with tempfile.TemporaryDirectory() as temporary:
            directory = Path(temporary)
            path = private_file(directory, "telemetry-cloud-authorization", b"Bearer test")
            path.chmod(0o644)
            with self.assertRaisesRegex(ValueError, "private regular file"):
                secrets.cloud_authorization(directory)
            path.unlink()
            for target in (private_file(directory, "target", b"Bearer test"), directory / "missing"):
                path.symlink_to(target)
                with self.assertRaisesRegex(ValueError, "private regular file"):
                    secrets.cloud_authorization(directory)
                path.unlink()
