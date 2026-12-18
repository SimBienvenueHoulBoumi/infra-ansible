import json
import os
import subprocess
import sys
import tempfile
import unittest
from pathlib import Path


SCRIPT = Path(__file__).with_name("orphans.py")


def run(agents, fmt=None):
    argv = [sys.executable, "-I", str(SCRIPT), "--agents", json.dumps(agents)]
    if fmt is not None:
        argv.extend(["--format", fmt])
    result = subprocess.run(
        argv,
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


class TestOrphansExtraction(unittest.TestCase):
    def test_launchctl_chemin_avec_espaces(self):
        with tempfile.TemporaryDirectory(prefix="Mes Projets ") as d:
            raw = (
                "environment = {\n\tDEVZONE_PORTS_WORKSPACE_DIR => "
                + d
                + "\n\tPATH => /usr/bin:/bin\n}\n"
            )
            out = run(
                [{"label": "devzone-ports-workspace-sp", "raw": raw}], fmt="launchctl"
            )
        self.assertEqual(out["remove"], [])
        self.assertEqual(out["keep_warn"], [])

    def test_systemd_chemin_avec_espaces(self):
        with tempfile.TemporaryDirectory(prefix="Mes Projets ") as d:
            raw = 'PATH=/usr/bin DEVZONE_PORTS_WORKSPACE_DIR="' + d + '" HOME=/home/x'
            out = run(
                [{"label": "devzone-ports-workspace-sp", "raw": raw}], fmt="systemd"
            )
        self.assertEqual(out["remove"], [])
        self.assertEqual(out["keep_warn"], [])

    def test_chemin_simple(self):
        with tempfile.TemporaryDirectory() as d:
            raw = "environment = {\n\tDEVZONE_PORTS_WORKSPACE_DIR => " + d + "\n}\n"
            out = run(
                [{"label": "devzone-ports-workspace-simple", "raw": raw}],
                fmt="launchctl",
            )
        self.assertEqual(out["remove"], [])
        self.assertEqual(out["keep_warn"], [])

    def test_variable_absente_conserve_avec_avertissement(self):
        raw = "environment = {\n\tPATH => /usr/bin:/bin\n}\n"
        out = run(
            [{"label": "devzone-ports-workspace-novar", "raw": raw}], fmt="launchctl"
        )
        self.assertEqual(out["remove"], [])
        self.assertEqual(len(out["keep_warn"]), 1)
        self.assertEqual(out["keep_warn"][0]["label"], "devzone-ports-workspace-novar")
        self.assertIn("DEVZONE_PORTS_WORKSPACE_DIR", out["keep_warn"][0]["reason"])

    def test_sortie_vide_agent_non_charge_conserve(self):
        out = run(
            [{"label": "devzone-ports-workspace-empty", "raw": ""}], fmt="launchctl"
        )
        self.assertEqual(out["remove"], [])
        self.assertEqual(len(out["keep_warn"]), 1)
        self.assertEqual(out["keep_warn"][0]["label"], "devzone-ports-workspace-empty")


if __name__ == "__main__":
    unittest.main()
