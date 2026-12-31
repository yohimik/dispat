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
import arms


class AttemptTests(unittest.TestCase):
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

    def test_positive_attempt_bound_requires_finite_value(self):
        for value in ("0", "-1", "inf", "nan", "abc"):
            with self.subTest(value=value), self.assertRaises(driver.argparse.ArgumentTypeError):
                driver.positive_seconds(value)
        self.assertEqual(driver.positive_seconds("1800"), 1800)


    def test_baseline_init_required_in_create_and_inspect(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            launcher = arms.Arms(SimpleNamespace(root=root, checkout=root, image="fixture"), [], [])
            with patch.object(arms, "command", side_effect=["fixture", json.dumps([{"HostConfig": {}}])]) as command, \
                 patch.object(arms.subprocess, "run") as cleanup:
                with self.assertRaisesRegex(RuntimeError, "no PID 1 init"):
                    launcher.docker_job(root, [0], "fixture", ["/entrypoint"])
            self.assertEqual(command.call_args_list[0].args.count("--init"), 1)
            self.assertEqual(cleanup.call_args.args[0], ["docker", "rm", "-f", "fixture"])


class MagicMonitor:
    def __init__(self, path, *_):
        self.path = path

    def __enter__(self):
        return self

    def __exit__(self, *_):
        return False


if __name__ == "__main__":
    unittest.main()
