import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


SCRIPT = Path(__file__).with_name("orphans.py")


def run(agents):
    result = subprocess.run(
        [sys.executable, "-I", str(SCRIPT), "--agents", json.dumps(agents)],
        check=True,
        capture_output=True,
        text=True,
    )
    return json.loads(result.stdout)


class TestOrphans(unittest.TestCase):
    def test_dossier_existant_ignore(self):
        with tempfile.TemporaryDirectory() as d:
            out = run([{"label": "devzone-ports-workspace-a", "workspace_dir": d}])
        self.assertEqual(out["remove"], [])
        self.assertEqual(out["keep_warn"], [])

    def test_dossier_supprime_sous_tmp_retire(self):
        with tempfile.TemporaryDirectory() as parent:
            missing = os.path.join(parent, "projet-supprime")
            out = run(
                [{"label": "devzone-ports-workspace-b", "workspace_dir": missing}]
            )
        self.assertEqual(out["remove"], ["devzone-ports-workspace-b"])
        self.assertEqual(out["keep_warn"], [])

    def test_volume_demonte_conserve_avec_avertissement(self):
        out = run(
            [
                {
                    "label": "devzone-ports-workspace-c",
                    "workspace_dir": "/Volumes/absent-xyz/projet",
                }
            ]
        )
        self.assertEqual(out["remove"], [])
        self.assertEqual(len(out["keep_warn"]), 1)
        self.assertEqual(out["keep_warn"][0]["label"], "devzone-ports-workspace-c")
        self.assertIn("volume démonté", out["keep_warn"][0]["reason"])

    def test_variable_absente_conserve_avec_avertissement(self):
        out = run([{"label": "devzone-ports-workspace-d", "workspace_dir": ""}])
        self.assertEqual(out["remove"], [])
        self.assertEqual(len(out["keep_warn"]), 1)
        self.assertEqual(out["keep_warn"][0]["label"], "devzone-ports-workspace-d")


if __name__ == "__main__":
    unittest.main()
