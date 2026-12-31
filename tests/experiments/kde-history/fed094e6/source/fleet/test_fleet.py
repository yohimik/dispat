import hashlib
import json
import os
import subprocess
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import fleet


class FleetTest(unittest.TestCase):
    def setUp(self):
        scratch = tempfile.TemporaryDirectory()
        self.addCleanup(scratch.cleanup)
        self.root = Path(scratch.name)
        self.supply = self.root / "supply"
        self.install = self.supply / "kde-install"
        self.install.mkdir(parents=True)
        (self.install / "libexample.so.1").write_bytes(b"current")
        (self.install / "libexample.so.1").chmod(0o644)
        (self.install / "libexample.so").symlink_to("libexample.so.1")
        self.manifest = self.supply / "kde-provider.json"
        self.manifest.write_text("{}\n", encoding="utf-8")
        self.manifest.chmod(0o644)

    def test_provider_handoff_and_consumer_staging(self):
        handoff = self.root / fleet.HANDOFF
        destination = self.root / "provider"
        produced = fleet.stage_outputs(self.supply, handoff)
        consumed = fleet.stage_outputs(handoff, destination)
        self.assertEqual(3, produced["files"])
        self.assertEqual(len(b"currentlibexample.so.1{}\n"), produced["payloadBytes"])
        self.assertEqual(produced["providerManifestSha256"], consumed["providerManifestSha256"])
        self.assertEqual("libexample.so.1", os.readlink(destination / "kde-install/libexample.so"))

    def test_refuses_missing_manifest_and_existing_destination(self):
        destination = self.root / "provider"
        destination.mkdir()
        with self.assertRaises(FileExistsError):
            fleet.stage_outputs(self.supply, destination)
        destination.rmdir()
        self.manifest.unlink()
        with self.assertRaises(FileNotFoundError):
            fleet.stage_outputs(self.supply, destination)
        self.assertFalse(destination.exists())

    def test_refuses_escape_and_unsupported_mode(self):
        outside = self.supply / "outside"
        outside.write_bytes(b"external")
        link = self.install / "escape"
        link.symlink_to("../outside")
        with self.assertRaisesRegex(ValueError, "leaves its root"):
            fleet.stage_outputs(self.supply, self.root / "provider")
        link.unlink()
        (self.install / "libexample.so.1").chmod(0o600)
        with self.assertRaisesRegex(ValueError, "artifact mode"):
            fleet.stage_outputs(self.supply, self.root / "provider")

    def test_config_places_provider_and_workers_and_declares_one_root(self):
        projects = fleet.ROWS["small"]
        provider, consumer, _ = projects
        entry = fleet.config(provider, projects, self.root)
        peer = fleet.config(consumer, projects, self.root)
        self.assertEqual(list(fleet.NODES), [x["name"] for x in entry["execution"]["choreographers"]])
        self.assertEqual("orchestrator", entry["packages"][provider]["runOnly"])
        self.assertEqual([fleet.HANDOFF], entry["packages"][provider]["buildOutputs"])
        self.assertEqual(["choreographer", "orchestrator"], peer["packages"][consumer]["runOnly"])
        self.assertEqual({consumer: [provider]}, peer["dependencies"])
        self.assertEqual(2, len(peer["repositories"]))
        self.assertTrue(all(link["url"].startswith("file:///") for link in peer["repositories"]))

    def test_stock_environment_removes_capture_and_signer_state(self):
        with patch.dict(os.environ, {
            "PATH": "/job/git-pack-traces/bin:/usr/bin",
            "KDE_TRACE_DIR": "/job/git-pack-traces", "GIT_TRACE2_EVENT": "log",
            "KDE_FLEET_SECRET": "private", "GIT_ALLOW_PROTOCOL": "file",
        }, clear=True):
            self.assertEqual({"PATH": "/usr/bin", "GIT_ALLOW_PROTOCOL": "file"}, fleet.stock_environment())

    def test_row_lock_rejects_wrong_digest_and_override(self):
        small = self.root / "lock-small.json"
        large = self.root / "lock-large.json"
        small.write_bytes(b"small lock")
        large.write_bytes(b"large lock")
        digest = hashlib.sha256(small.read_bytes()).hexdigest()
        with patch.object(fleet, "INPUTS", self.root), patch.dict(os.environ, {}, clear=True):
            fleet.verify_input_lock("small", digest)
            with self.assertRaisesRegex(RuntimeError, "differs from the task source descriptor"):
                fleet.verify_input_lock("large", digest)
            with patch.dict(os.environ, {"KDE_INPUT_LOCK": str(large)}):
                with self.assertRaisesRegex(RuntimeError, "differs from the stock job"):
                    fleet.verify_input_lock("small", digest)

    def test_consumer_uses_only_the_composed_input_before_launch(self):
        checkout = self.root / "checkout"
        project = "kmines"
        consumer = checkout / ".links" / project
        consumer.mkdir(parents=True)
        (checkout / "dispat.json").write_text('{"repository":"libkdegames"}', encoding="utf-8")
        (consumer / "experiment-source.json").write_text(json.dumps({
            "project": project, "row": "small", "inputLockSha256": None,
        }), encoding="utf-8")
        job = self.root / "job"
        job.mkdir()
        fleet.stage_outputs(self.supply, checkout / fleet.HANDOFF)

        def stock(command, cwd, env):
            self.assertEqual(["python3", str(fleet.STOCK), project, "clean"], command)
            self.assertEqual(job, cwd)
            self.assertEqual(b"current", (job / "provider/kde-install/libexample.so").read_bytes())
            return subprocess.CompletedProcess(command, 0)

        with patch.object(fleet, "JOB", job), patch.object(Path, "cwd", return_value=consumer), \
             patch.object(fleet, "sample_data", return_value={
                 "row": "small", "mode": "clean", "projects": fleet.ROWS["small"],
             }), patch.dict(os.environ, {"KDE_FLEET_NODE": "worker-b"}), \
             patch.object(fleet.subprocess, "run", side_effect=stock) as launch:
            self.assertEqual(0, fleet.task(project))
            launch.assert_called_once()
        record = fleet.read_json(job / "fleet-job.json")
        self.assertEqual("worker-b", record["node"])
        self.assertEqual(project, record["project"])
        self.assertLess(record["startedNs"], record["endedNs"])
        self.assertEqual(0, record["exitCode"])


if __name__ == "__main__":
    unittest.main()
