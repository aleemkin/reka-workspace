"""Ensure operator documentation and release assets resolve inside this folder."""
import importlib.util
from pathlib import Path
import re
import unittest

WORKSPACE = Path(__file__).resolve().parents[2]


class StandaloneTests(unittest.TestCase):
    def test_markdown_references_stay_in_workspace(self):
        for document in WORKSPACE.rglob("*.md"):
            if any(p in ("dist", ".secrets", ".generated", "node_modules") for p in document.relative_to(WORKSPACE).parts):
                continue
            for target in re.findall(r"\]\(([^)]+)\)", document.read_text()):
                path = target.split("#")[0]
                if not path or "://" in path or path.startswith("mailto:"):
                    continue
                resolved = (document.parent / path).resolve()
                self.assertTrue(resolved.is_relative_to(WORKSPACE), (document, target))
                self.assertTrue(resolved.exists(), (document, target))

    def test_source_copy_excludes_operator_and_runtime_files(self):
        spec = importlib.util.spec_from_file_location("standalone_copy", WORKSPACE / "scripts/check-standalone.py")
        checker = importlib.util.module_from_spec(spec);spec.loader.exec_module(checker)
        names = [".env", ".env.production", ".secrets", ".generated", "dist", "bin", "audio.wav", "key.properties", "upload.jks", "upload.keystore", "local.properties", ".dart_tool", ".gradle", "node_modules", "build", "main.go", "go.mod"]
        ignored = checker.ignored("unused", names)
        self.assertEqual(set(ignored), set(names) - {"main.go", "go.mod"})


if __name__ == "__main__":
    unittest.main()
