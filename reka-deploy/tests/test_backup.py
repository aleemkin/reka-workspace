import datetime as dt
import importlib.util
import json
import os
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

PATH = Path(__file__).resolve().parents[1] / "backup/backup.py"
spec = importlib.util.spec_from_file_location("backup", PATH)
backup = importlib.util.module_from_spec(spec)
spec.loader.exec_module(backup)


class BackupTests(unittest.TestCase):
    def test_r2_repository_and_region(self):
        env = {"DATABASE_URL": "postgres://test@host/test", "RESTIC_REPOSITORY": "s3:https://" + "a" * 32 + ".r2.cloudflarestorage.com/private/reka", "RESTIC_PASSWORD": "test-only", "SERVICE_INSTANCE_ID": "test-instance", "BACKUP_PROVIDER": "cloudflare-r2", "AWS_DEFAULT_REGION": "auto", "AWS_ACCESS_KEY_ID": "fixture", "AWS_SECRET_ACCESS_KEY": "fixture"}
        with patch.dict(os.environ, env, clear=True):
            backup.require_configuration()
            for value in ("s3:http://bad/bucket", "s3:https://evil.example/bucket", "s3:https://user:pass@" + "a" * 32 + ".r2.cloudflarestorage.com/bucket"):
                with patch.dict(os.environ, RESTIC_REPOSITORY=value):
                    with self.assertRaises(ValueError):
                        backup.require_configuration()
            with patch.dict(os.environ, AWS_DEFAULT_REGION="wrong"):
                with self.assertRaises(ValueError):
                    backup.require_configuration()

    def test_overdue_missing_or_wrong_instance_backup_fails_watchdog(self):
        with tempfile.TemporaryDirectory() as directory, patch.dict(os.environ, {"BACKUP_STATUS_DIR": directory, "SERVICE_INSTANCE_ID": "instance"}, clear=True):
            for age, instance, succeeds in ((0, "instance", True), (19, "instance", False), (0, "other", False)):
                timestamp = (dt.datetime.now(dt.timezone.utc) - dt.timedelta(hours=age)).isoformat()
                for name in ("backup", "restore-check"):
                    Path(directory, name + ".json").write_text(json.dumps({"instance_id": instance, "last_success_at": timestamp, "outcome": "success"}))
                if succeeds:
                    backup.watchdog()
                else:
                    with self.assertRaises(SystemExit):
                        backup.watchdog()
            for f in Path(directory).iterdir():
                f.unlink()
            with self.assertRaises(SystemExit):
                backup.watchdog()

    def test_database_url_not_passed_in_command_arguments(self):
        env = backup.database_env("postgres://test:private-password@db:5432/reka?sslmode=verify-full")
        self.assertEqual(env["PGPASSWORD"], "private-password")
        self.assertEqual(env["PGDATABASE"], "reka")
        self.assertEqual(env["PGSSLMODE"], "verify-full")
        with self.assertRaises(ValueError):
            backup.database_env("postgres://test@db/reka?unexpected=unsafe")
