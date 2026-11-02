"""Check bootstrap rejects incomplete operator configuration before host changes."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest


SCRIPT = Path(__file__).resolve().parents[1] / "scripts/bootstrap-host.sh"


class BootstrapTests(unittest.TestCase):
    def run_rejected(self, values, message):
        with tempfile.TemporaryDirectory(prefix="reka-bootstrap-check-") as d:
            # Exercise the real script's preflight as a non-root test process.
            # Any attempt to reach package management fails the assertion.
            root = Path(d)
            (root / "id").write_text("#!/bin/sh\nprintf '0\\n'\n")
            (root / "apt-get").write_text("#!/bin/sh\necho HOST_MUTATION_ATTEMPT >&2\nexit 99\n")
            for p in root.iterdir():
                p.chmod(0o700)
            env = {"PATH": d + os.pathsep + "/usr/bin:/bin", **values}
            result = subprocess.run(["/bin/sh", str(SCRIPT)], env=env, capture_output=True, text=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn(message, result.stderr)
            self.assertNotIn("HOST_MUTATION_ATTEMPT", result.stderr)

    def test_required_settings(self):
        self.run_rejected({}, "K3S_VERSION")
        self.run_rejected({"K3S_VERSION": "v1.34.0+k3s1"}, "K3S_INSTALL_SHA256")
        self.run_rejected({"K3S_VERSION": "v1.34.0+k3s1", "K3S_INSTALL_SHA256": "a" * 64}, "REKA_SECRETS_DIR")

    def test_invalid_settings(self):
        good = {"K3S_VERSION": "v1.34.0+k3s1", "K3S_INSTALL_SHA256": "a" * 64, "REKA_SECRETS_DIR": "/does-not-exist"}
        for key, value, message in (("K3S_VERSION", "latest", "Invalid K3s release"), ("K3S_INSTALL_SHA256", "placeholder", "Invalid install script SHA256"), ("REKA_SECRETS_DIR", "relative", "Absolute secret directory")):
            self.run_rejected({**good, key: value}, message)


if __name__ == "__main__":
    unittest.main()
