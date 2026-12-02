"""Exercise host backup repository behavior with real restic and disposable data."""
import importlib.util
import json
import os
from pathlib import Path
import shutil
import subprocess
import tempfile
import unittest


spec = importlib.util.spec_from_file_location("backup", Path(__file__).with_name("backup-coordinated.py"))
backup = importlib.util.module_from_spec(spec)
spec.loader.exec_module(backup)


@unittest.skipUnless(shutil.which("restic"), "restic is required")
class RepositoryTests(unittest.TestCase):
    def setUp(self):
        self.directory = tempfile.TemporaryDirectory(prefix="reka-backup-test-")
        self.addCleanup(self.directory.cleanup)
        self.root = Path(self.directory.name)
        self.env = os.environ.copy()
        for key in list(self.env):
            if key.startswith("RESTIC_"):
                del self.env[key]
        self.env.update(RESTIC_REPOSITORY=str(self.root / "repository"),
                        RESTIC_PASSWORD="fixture-only-password", RESTIC_CACHE_DIR=str(self.root / "cache"))
        backup.initialize_repository(self.env)

    def restic(self, *args):
        result = subprocess.run(["restic", *args], env=self.env, text=True, capture_output=True)
        self.assertEqual(result.returncode, 0, result.stderr)
        return result.stdout

    def snapshots(self, *filters):
        return json.loads(self.restic("snapshots", "--json", *filters))

    def test_initialization_is_repeatable_and_rejects_wrong_password(self):
        config = self.root / "repository" / "config"
        original = config.read_bytes()
        backup.initialize_repository(self.env)
        self.assertEqual(original, config.read_bytes())
        with self.assertRaises(subprocess.CalledProcessError):
            backup.initialize_repository(dict(self.env, RESTIC_PASSWORD="wrong-password"))
        self.assertEqual(original, config.read_bytes())
        self.restic("cat", "config")

    def test_retention_across_staging_paths_keeps_latest_three_and_other_backups(self):
        unrelated = self.root / "unrelated"
        unrelated.mkdir()
        (unrelated / "data").write_text("retain this other backup")
        self.restic("backup", str(unrelated), "--host", "reka-01", "--tag", "reka-postgresql")
        self.restic("backup", str(unrelated), "--host", "other-host", "--tag", "reka-coordinated-v1")
        protected_ids = {snapshot["id"] for snapshot in self.snapshots()}
        ids = []
        contents = {}
        for index in range(5):
            with tempfile.TemporaryDirectory(prefix="snapshot-", dir=self.root) as directory:
                work = Path(directory)
                payload = f"database version {index}"
                (work / "database.dump").write_text(payload)
                (work / "couchdb.tar").write_text(f"couch version {index}")
                backup.store_snapshot(work, self.env)
                current = self.snapshots("--host", "reka-01", "--tag", "reka-coordinated-v1")
                latest = max(current, key=lambda snapshot: snapshot["time"])["id"]
                ids.append(latest)
                contents[latest] = payload
        current_ids = {snapshot["id"] for snapshot in self.snapshots()}
        self.assertEqual(current_ids, protected_ids | set(ids[-3:]))
        # Confirm retained snapshots still restore after pruning removed older data.
        for snapshot_id in ids[-3:]:
            target = self.root / ("restored-" + snapshot_id)
            self.restic("restore", snapshot_id, "--target", str(target))
            dumps = list(target.rglob("database.dump"))
            self.assertEqual(len(dumps), 1)
            self.assertEqual(dumps[0].read_text(), contents[snapshot_id])


class HelperTests(unittest.TestCase):
    def test_pv_path_supports_local_and_hostpath(self):
        with tempfile.TemporaryDirectory(prefix="reka-pv-test-") as directory:
            target = Path(directory).resolve()
            self.assertEqual(backup.pv_path({"spec": {"local": {"path": str(target)}}}), target)
            self.assertEqual(backup.pv_path({"spec": {"hostPath": {"path": str(target)}}}), target)
            with self.assertRaises(KeyError):
                backup.pv_path({"spec": {}})

    def test_parse_database_url_and_pgpass_entry(self):
        dsn = "postgres://reka_user:p%40ss%3Aword%5C1@reka-postgres.reka.svc.cluster.local:5433/reka_db?sslmode=disable"
        port, user, password, dbname = backup.parse_database_url(dsn)
        self.assertEqual((port, user, password, dbname), ("5433", "reka_user", "p@ss:word\\1", "reka_db"))
        self.assertEqual(
            backup.pgpass_entry(port, dbname, user, password),
            "127.0.0.1:5433:reka_db:reka_user:p@ss\\:word\\\\1\n",
        )


if __name__ == "__main__":
    unittest.main()
