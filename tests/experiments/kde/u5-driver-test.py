import contextlib
import io
import json
from pathlib import Path
import tempfile
import time
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

import attempt_limit
import driver


class AttemptTests(unittest.TestCase):
    def test_default_attempt_runs_inline(self):
        value = object()
        cleanup = Mock()
        self.assertIs(attempt_limit.bounded_attempt(lambda: value, None, cleanup), value)
        cleanup.assert_not_called()

    def test_bounded_success_and_cleanup_selector(self):
        cleanup = Mock()
        self.assertEqual(attempt_limit.bounded_attempt(lambda: "done", 3, cleanup), "done")
        cleanup.assert_not_called()
        with patch.object(attempt_limit.subprocess, "check_output", return_value="job-one\n") as inspect, \
             patch.object(attempt_limit.subprocess, "run") as remove:
            attempt_limit.remove_attempt_containers("fixture")
        self.assertIn("label=kde.run=fixture", inspect.call_args.args[0])
        self.assertEqual(remove.call_args.args[0], ["docker", "container", "rm", "--force", "job-one"])

    def test_attempt_deadline_keeps_failed_sample_and_own_cleanup(self):
        with tempfile.TemporaryDirectory() as tmp:
            campaign = driver.Campaign.__new__(driver.Campaign)
            campaign.directory = Path(tmp)
            campaign.options = SimpleNamespace(row="small", attempt_timeout_seconds=0.1)
            campaign.disk_mounts = []
            campaign.identity = {}
            campaign.arms = SimpleNamespace(baseline=lambda *_: time.sleep(10))
            monitor = MagicMonitor
            with patch.object(driver, "Monitor", monitor), patch.object(driver, "remove_attempt_containers") as clean, \
                 contextlib.redirect_stdout(io.StringIO()):
                attempt, path = campaign.attempt("sample", "kde-serial", "clean", 1)
            self.assertEqual(attempt["exitStatus"], 1)
            clean.assert_called_once_with(attempt["id"])
            self.assertIn("whole-attempt deadline exceeded", (path / "failure.txt").read_text())
            self.assertIsNone(json.loads((path / "sample.json").read_bytes())["armPath"])

    def test_second_qualification_refuses_existing_evidence(self):
        with tempfile.TemporaryDirectory() as tmp:
            campaign = driver.Campaign.__new__(driver.Campaign)
            campaign.directory = Path(tmp)
            campaign.attempt = Mock()
            for item in ("qualification.json", "qualification-controls.json", "collection.json"):
                with self.subTest(item=item):
                    path = campaign.directory / item
                    path.write_bytes(b"existing")
                    with self.assertRaisesRegex(RuntimeError, "use a new campaign ID"):
                        campaign.qualify()
                    self.assertEqual(path.read_bytes(), b"existing")
                    path.unlink()
            campaign.attempt.assert_not_called()


class MagicMonitor:
    def __init__(self, path, *_):
        self.path = path

    def __enter__(self):
        return self

    def __exit__(self, *_):
        return False


if __name__ == "__main__":
    unittest.main()
