"""Synthetic arm evidence. No benchmark measurements or publishable outputs."""

import copy
import hashlib
from pathlib import Path
import runpy
import tempfile
import unittest

adapter = runpy.run_path(Path(__file__).with_name("adapt-kde.py"))
MS = 1_000_000


class AdapterTests(unittest.TestCase):
    def test_measured_union(self):
        self.assertEqual(adapter["union_ms"]([(2*MS, 5*MS), (3*MS, 7*MS), (9*MS, 10*MS)]), 6)

    def test_reject_symlink_or_traversal(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root / "actual").write_text("{}")
            (root / "link").symlink_to(root / "actual")
            for relative in ("../actual", "link", "/actual"):
                with self.assertRaises(ValueError):
                    adapter["read_json"](root, relative)

    def test_gate_samples_refuse_unrelated_work(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            attempt = dict(gateActivityPath="gate.jsonl", peakDiskBytes=20)
            file = root / "gate.jsonl"
            quiet = dict(atNs=1, gateJobs=[], unrelatedContainers=[], filesystemAllocatedBytes=100)
            last = {**quiet, "atNs": 2, "filesystemAllocatedBytes": 120}
            file.write_bytes(adapter["canonical"](quiet) + adapter["canonical"](last))
            adapter["validate_gate_activity"](root, attempt, (0, 3))
            for field in ("gateJobs", "unrelatedContainers"):
                file.write_bytes(adapter["canonical"]({**quiet, field: ["unrelated"]}))
                with self.assertRaisesRegex(ValueError, "shared the host"):
                    adapter["validate_gate_activity"](root, attempt, (0, 3))

    def test_qualification_requires_the_witness_specific_exit(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            stamp = "2026-12-30T00:00:00Z"
            locked = "a" * 64
            required = {name: "rejected" for name in ("missing", "tampered", "shadowed")}
            row = dict(schema="dispat-kde-qualification/v1", row="small", inputsSha256=locked,
                       startedAt=stamp, endedAt=stamp, startedNs=0, endedNs=MS,
                       archiveIntegrity="passed", cacheIsolation="passed", consumerWitnessControls=required,
                       controlsPath="controls.json", samples=["sample.json"])
            (root / "qualification.json").write_bytes(adapter["canonical"](row))
            (root / "sample.json").write_bytes(adapter["canonical"]({
                "schema": "dispat-kde-sample/v1", "row": "small", "inputsSha256": locked,
                "exitStatus": 0, "startedNs": 0, "endedNs": MS,
            }))
            raw = {key: row[key] for key in ("row", "inputsSha256", "startedAt", "startedNs",
                                             "endedNs", "archiveIntegrity", "cacheIsolation")}
            raw["controls"] = {}
            for control in required:
                raw["controls"][control] = {}
                for consumer in ("kmines", "kfourinline"):
                    name = f"{control}-{consumer}.json"
                    (root / name).write_bytes(adapter["canonical"](dict(
                        consumer=consumer, control=control, rejected=True, reason="synthetic witness rejection",
                    )))
                    raw["controls"][control][consumer] = dict(
                        status="rejected", exitStatus=3, diagnostic="synthetic witness rejection", evidencePath=name,
                    )
            path = root / "controls.json"
            path.write_bytes(adapter["canonical"](raw))
            adapter["qualify"](root, "small", "qualification.json", locked)
            outcome = raw["controls"]["missing"]["kmines"]
            for exit_status in (0, 1, 2, 4):
                outcome["exitStatus"] = exit_status
                path.write_bytes(adapter["canonical"](raw))
                with self.subTest(exit_status=exit_status), self.assertRaisesRegex(ValueError, "observed rejection"):
                    adapter["qualify"](root, "small", "qualification.json", locked)
            outcome["exitStatus"] = 3
            path.write_bytes(adapter["canonical"](raw))
            (root / outcome["evidencePath"]).write_bytes(adapter["canonical"](dict(
                consumer="kmines", control="shadowed", rejected=True, reason=outcome["diagnostic"],
            )))
            with self.assertRaisesRegex(ValueError, "raw witness control"):
                adapter["qualify"](root, "small", "qualification.json", locked)

    def test_fleet_witness_resources_and_phases(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            stamp = "2026-12-30T00:00:00Z"
            attempt = dict(id="fixture", row="small", arm="dispat-fleet", cache="clean", repetition=1,
                           exitStatus=0, startedNs=0, endedNs=100*MS, startedAt=stamp, endedAt=stamp,
                           schema="dispat-kde-sample/v1", armPath="arm.json", peakDiskBytes=100, buildsCompletedNs=50*MS)
            arm = {**attempt, "jobs": {}, "providerPayloadBytes": 50, "egressDenied": True, "privateInputCopies": True,
                   "cpuTopology": {str(i): f"0:{i}" for i in range(24)},
                   "providerManifestSha256": "a"*64, "spans": [
                       dict(category="planning", operation="prepare", startedNs=MS, endedNs=2*MS),
                       dict(category="coordination", operation="assign", startedNs=MS, endedNs=2*MS),
                       dict(category="verification", operation="prepare-provider-archive", project="libkdegames",
                            startedNs=10*MS, endedNs=12*MS),
                       dict(category="archive", operation="provider-archive-checksum", project="libkdegames",
                            startedNs=12*MS, endedNs=13*MS),
                   ]}
            for project, node, base in (("libkdegames", "first-node", 0),
                                        ("kmines", "worker-b", 16), ("kfourinline", "worker-a", 8)):
                provider = base == 0
                result = dict(project=project, cache="clean", buildStartedNs=(2 if provider else 30)*MS,
                              buildEndedNs=(15 if provider else 50)*MS, compileStartedNs=(3 if provider else 31)*MS,
                              compileEndedNs=(14 if provider else 49)*MS, buildJobs=8, peakRssBytes=500,
                              ccacheHits=0, providerPayloadBytes=50 if provider else 0, testCounts=dict(passed=1, failed=0, skipped=0),
                              testStatus="passed", witnessPassed=not provider, witnessPath="witness.json")
                job = dict(role="provider" if provider else "dependant", nodeRole=node,
                           requestedCpus=list(range(base, base+8)), cpus=list(range(base, base+8)),
                           memoryBytes=16*1024**3, egressDenied=True, privateInputCopies=True, cacheIsolated=True,
                           startedNs=0 if provider else 21*MS, endedNs=(20 if provider else 55)*MS,
                           cpuNs=10*MS, peakMemoryBytes=800, peakRssBytes=510, stockPeakRssBytes=500, buildJobs=8,
                           buildStartedNs=result["buildStartedNs"], buildEndedNs=result["buildEndedNs"],
                           resultPath=f"{project}.json",
                           witnessPath=f"{project}-witness.json", witnessPassed=not provider)
                (root / job["resultPath"]).write_bytes(adapter["canonical"](result))
                arm["jobs"][project] = job
                if not provider:
                    witness = dict(consumer=project, providerManifestSha256="a"*64,
                                   servedArchiveSha256="b"*64, installedManifestSha256="a"*64,
                                   configure="passed", compileHeader="passed", linkLibrary="passed",
                                   runtimeLibrary="passed", runtimeMethod="test")
                    (root / job["witnessPath"]).write_bytes(adapter["canonical"](witness))
                    arm["spans"].append(dict(category="transfer", operation="receive", project=project,
                                             startedNs=19*MS, endedNs=21*MS, wireBytes=12))
                    arm["spans"].append(dict(category="verification", operation="verify", project=project,
                                             startedNs=20*MS, endedNs=21*MS))
            def adapt(value):
                (root / "arm.json").write_bytes(adapter["canonical"](value))
                return adapter["project_sample"](root, attempt)

            sample = adapt(arm)
            self.assertEqual(sample["transferAndVerificationMs"], 5)
            self.assertEqual(sample["wallMs"], 50)
            self.assertEqual(sample["envelopeMs"], 100)
            self.assertEqual(sample["jobs"][1]["peakRssBytes"], 500)
            self.assertEqual(sample["jobs"][1]["peakCgroupMemoryBytes"], 800)
            with self.assertRaises(ValueError):
                adapt({**arm, "cpuTopology": {**arm["cpuTopology"], "16": "0:8"}})
            for job_key, bad in (("witnessPassed", False), ("nodeRole", "worker-a"),
                                 ("memoryBytes", 1024), ("peakRssBytes", 0),
                                 ("witnessPath", "../outside.json")):
                broken = copy.deepcopy(arm)
                broken["jobs"]["kmines"][job_key] = bad
                with self.subTest(field=job_key), self.assertRaises(ValueError):
                    adapt(broken)
            with self.assertRaises(ValueError):
                adapt({**arm, "spans": arm["spans"][:-1]})
            lock = adapter["canonical"]({"archiveResolutionSha256": "a"*64})
            (root / "collection.json").write_bytes(adapter["canonical"]({
                "schema": "dispat-kde-collection/v1", "row": "small",
                "inputsSha256": hashlib.sha256(lock).hexdigest(),
                "harnessCommit": "a"*40, "dispatCommit": "b"*40, "attempts": [],
            }))
            with self.assertRaisesRegex(ValueError, "sample grid"):
                adapter["project_campaign"](root, ["collection.json"], {"small": lock}, small_only=True)


if __name__ == "__main__":
    unittest.main()
