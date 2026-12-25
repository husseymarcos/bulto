"""Offline regression checks. Run with python3 -m unittest discover -s evals."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch

import run


class RunnerTest(unittest.TestCase):
    def test_limit_stops_queue_and_exits_incomplete(self):
        with tempfile.TemporaryDirectory() as root:
            (Path(root) / "arm/project").mkdir(parents=True)
            result = {"valid": False, "final": "You've hit your weekly limit"}
            with patch.object(run, "ARMS", Path(root)), patch.object(run, "RESULTS", Path(root)), \
                    patch.object(run, "one", return_value=result) as one, patch.object(run, "report"), \
                    patch("sys.argv", ["run.py", "run", "arm", "-j", "1"]), patch("sys.stderr"):
                with self.assertRaisesRegex(SystemExit, "Incomplete eval"):
                    run.main()
                one.assert_called_once()

    def test_build_only_writes_inside_workspace(self):
        with tempfile.TemporaryDirectory() as root:
            repo = Path(root) / "ws/bulto"
            repo.mkdir(parents=True)
            go = repo / "go"
            go.symlink_to(run.HERE / "shims/shim.py")
            env = dict(os.environ, EVAL_REPO=str(repo), EVAL_STATE=root, EVAL_CASE="smoke",
                       EVAL_LOG=str(repo / "log"), EVAL_FILES=str(run.HERE))
            outside = Path(root) / "existing"
            outside.write_text("original")
            (repo / "link").symlink_to(outside)
            for target in [outside, repo / "link", repo / "app"]:
                p = subprocess.run([go, "build", "-o", target, "."], env=env, capture_output=True)
                self.assertEqual(p.returncode == 0, target == repo / "app", p.stderr)
            self.assertTrue((repo / "app").is_file())
            self.assertEqual(outside.read_text(), "original")
