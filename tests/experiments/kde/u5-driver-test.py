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
        with patch.object(attempt_limit.subprocess, "check_output", side_effect=["job-one\n", "job-late\n", "", ""]) as inspect, \
             patch.object(attempt_limit.subprocess, "run") as remove:
            attempt_limit.remove_attempt_containers("fixture")
        self.assertIn("label=kde.run=fixture", inspect.call_args.args[0])
        self.assertEqual([call.args[0][-1] for call in remove.call_args_list], ["job-one", "job-late"])
        self.assertEqual(inspect.call_count, 4)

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

    def test_cleanup_runs_even_if_process_group_stop_fails(self):
        cleanup = Mock()
        with patch.object(attempt_limit, "stop_group", side_effect=RuntimeError("stop failed")):
            self.assertEqual(attempt_limit.abort_attempt(Mock(), cleanup),
                             ["attempt process group cleanup failed: stop failed"])
        cleanup.assert_called_once_with()

    def test_controls_timeout_records_failure_without_success_receipt(self):
        with tempfile.TemporaryDirectory() as tmp:
            campaign = driver.Campaign.__new__(driver.Campaign)
            campaign.directory = Path(tmp)
            campaign.options = SimpleNamespace(attempt_timeout_seconds=0.1)
            campaign.disk_mounts = []
            campaign.arms = SimpleNamespace(controls=lambda *_: time.sleep(10))
            with patch.object(driver, "Monitor", MagicMonitor), patch.object(driver, "remove_attempt_containers") as clean:
                with self.assertRaisesRegex(RuntimeError, "whole-attempt deadline exceeded"):
                    campaign.qualification_controls(Path(tmp))
            attempt, = campaign.directory.glob("qualification-controls-*")
            self.assertIn("whole-attempt deadline exceeded", (attempt / "failure.txt").read_text())
            self.assertFalse((campaign.directory / "qualification-controls.json").exists())
            clean.assert_called_once_with(attempt.name)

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
