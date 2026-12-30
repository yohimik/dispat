"""Pruning tests use temporary fixtures instead of containers or KDE inputs."""

import tempfile
import unittest
from pathlib import Path
from types import SimpleNamespace
from unittest.mock import patch

import driver
from host import read_json, write_json
from prune import BUILD_EVIDENCE, FLEET_PAYLOADS, JOB_PAYLOADS, prune_sample

PROJECTS = driver.ROWS["small"]
CACHE_MARKER = Path("ccache/fixture")
RUN_IDS = {"inputsSha256": "fixture-inputs", "harnessCommit": "fixture-harness", "dispatCommit": "fixture-dispat"}


def touch(path):
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(path.as_posix().encode())


def fixture(campaign, identifier, arm, cache, repetition, code=0):
    attempt = campaign / "attempts" / identifier
    output = attempt / "arm"
    fleet = arm == "dispat-fleet"
    jobs = {}
    for index, project in enumerate(PROJECTS):
        node = ("first-node", "worker-b", "worker-a")[index] if fleet else "local"
        relative = Path(("provider", "worker-b", "worker-a")[index]) if fleet else Path("jobs", project)
        job = output / relative
        files = ("builder.log", "compile.json", "envelope.json", "result.json", "kde-provider.json", "relay.json")
        for name in (*files, *BUILD_EVIDENCE):
            touch(job / name)
        payloads = JOB_PAYLOADS + (FLEET_PAYLOADS if fleet else ())
        for name in payloads:
            touch(job / name / "fixture")
        result = {"resultPath": str(relative / "result.json"), "nodeRole": node}
        if index:
            for name in ("witness.json", "witness-detail.json"):
                touch(job / name)
            result["witnessPath"] = str(relative / "witness.json")
            if fleet:
                pack = "git-pack-traces/fetch-fixture/received.pack"
                touch(job / pack)
                write_json(job / "host-artifact-transfer.json", {"packPath": pack})
        if (fleet and index) or (not fleet and (not index or arm == "kde-parallel")):
            for name in ("provider/archive.tar", "provider/kde-provider.json"):
                touch(job / name)
        jobs[project] = result
    identity = {"id": identifier, "row": "small", "arm": arm, "cache": cache}
    write_json(output / "arm.json", {**identity, "jobs": jobs})
    touch(attempt / "gate-activity.jsonl")
    reference = {"id": identifier, "arm": arm, "cache": cache, "repetition": repetition, "exitStatus": code,
                 "samplePath": str((attempt / "sample.json").relative_to(campaign))}
    write_json(attempt / "sample.json", {**identity, **reference, **RUN_IDS, "armPath": "arm/arm.json" if code == 0 else None,
                                        "gateActivityPath": "gate-activity.jsonl", "peakDiskBytes": 12345})
    return reference, attempt


class PruneTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.directory = Path(temporary.name)

    def test_prunes_all_arm_layouts_and_retains_evidence(self):
        for arm in driver.ARMS:
            with self.subTest(arm=arm):
                reference, attempt = fixture(self.directory, f"sample-{arm}-fixture", arm, "clean", 1)
                record = read_json(attempt / "arm/arm.json")
                retained = (attempt / "sample.json").read_bytes()
                for entry in record["jobs"].values():
                    job = (attempt / "arm" / entry["resultPath"]).parent
                    target = self.directory / "outside"
                    target.mkdir(exist_ok=True)
                    touch(target / "untouched")
                    (job / "src" / "external").symlink_to(target, target_is_directory=True)
                prune_sample(self.directory, reference, PROJECTS)
                prune_sample(self.directory, reference, PROJECTS)
                self.assertEqual((attempt / "sample.json").read_bytes(), retained)
                self.assertTrue((self.directory / "outside/untouched").is_file())
                for entry in record["jobs"].values():
                    job = (attempt / "arm" / entry["resultPath"]).parent
                    for name in JOB_PAYLOADS + (FLEET_PAYLOADS if arm == "dispat-fleet" else ()):
                        self.assertFalse((job / name).exists(), name)
                    self.assertTrue((job / "builder.log").is_file())
                    self.assertTrue((job / "relay.json").is_file())
                    self.assertTrue((job / "kde-provider.json").is_file())
                    for name in BUILD_EVIDENCE:
                        source = job / name
                        self.assertEqual((job / "build-evidence" / source.name).read_bytes(), source.as_posix().encode())
                    if "witnessPath" in entry:
                        self.assertTrue((attempt / "arm" / entry["witnessPath"]).is_file())
                        self.assertTrue((job / "witness-detail.json").is_file())
                    if (job / "host-artifact-transfer.json").is_file():
                        pack = read_json(job / "host-artifact-transfer.json")["packPath"]
                        self.assertTrue((job / pack).is_file())
                archives = list(attempt.rglob("archive.tar"))
                self.assertEqual(len(archives), {"kde-serial": 1, "kde-parallel": 3, "dispat-fleet": 2}[arm])

    def test_refuses_failed_qualification_primer_and_unsafe_paths(self):
        for name, code in (("sample-failed", 1), ("qualification-fixture", 0), ("primer-fixture", 0)):
            reference, attempt = fixture(self.directory, name, "kde-serial", "clean", 1, code)
            with self.assertRaises(RuntimeError):
                prune_sample(self.directory, reference, PROJECTS)
            self.assertTrue((attempt / "arm/jobs/libkdegames" / CACHE_MARKER).exists())
        reference, attempt = fixture(self.directory, "sample-unsafe", "kde-serial", "clean", 1)
        target = self.directory / "outside"
        target.mkdir()
        touch(target / "untouched")
        payload = attempt / "arm/jobs/kfourinline/kde-install"
        payload.rename(payload.with_name("original"))
        payload.symlink_to(target, target_is_directory=True)
        with self.assertRaisesRegex(RuntimeError, "symlink"):
            prune_sample(self.directory, reference, PROJECTS)
        self.assertTrue((target / "untouched").is_file())
        self.assertTrue((attempt / "arm/jobs/libkdegames" / CACHE_MARKER).exists())

    def test_refuses_missing_audit_pack_before_any_removal(self):
        reference, attempt = fixture(self.directory, "sample-missing-pack", "dispat-fleet", "clean", 1)
        job = attempt / "arm/worker-a"
        pack = read_json(job / "host-artifact-transfer.json")["packPath"]
        (job / pack).unlink()
        with self.assertRaisesRegex(RuntimeError, "missing evidence"):
            prune_sample(self.directory, reference, PROJECTS)
        self.assertTrue((attempt / "arm/provider" / CACHE_MARKER).is_file())

    def make_campaign(self):
        campaign = driver.Campaign.__new__(driver.Campaign)
        campaign.directory = self.directory
        campaign.options = SimpleNamespace(row="small", campaign="fixture")
        campaign.identity = RUN_IDS
        campaign.projects = PROJECTS
        collection = {"schema": "dispat-kde-collection/v1", "row": "small", "campaign": "fixture", **RUN_IDS,
                      "qualificationPath": "qualification.json", "attempts": []}
        write_json(self.directory / "qualification.json", {**RUN_IDS, "row": "small",
            "consumerWitnessControls": dict.fromkeys(driver.CONTROLS, "rejected")})
        return campaign, collection

    def test_interrupted_cleanup_resumes_without_rerunning_or_changing_primer(self):
        campaign, collection = self.make_campaign()
        path = self.directory / "collection.json"
        calls = []

        def attempt(kind, arm, cache, repetition, seed=None, primer=False):
            calls.append((kind, arm, cache, repetition))
            if kind == "sample" and cache == "warm":
                for project in PROJECTS:
                    self.assertTrue((seed / project / "fixture").is_file())
            return fixture(self.directory, f"{kind}-{arm}-{cache}-{repetition}", arm, cache, repetition)

        def interrupt(directory, reference, projects):
            self.assertEqual(directory, self.directory)
            self.assertEqual(projects, PROJECTS)
            self.assertEqual(read_json(path)["attempts"], [reference])
            raise OSError("interrupted cleanup")

        campaign.attempt = attempt
        with patch.object(driver, "prune_sample", side_effect=interrupt):
            with self.assertRaisesRegex(OSError, "interrupted cleanup"):
                campaign.collect(collection, path, set(), "kde-serial", "clean", 1)
        pending_payload = self.directory / "attempts/sample-kde-serial-clean-1/arm/jobs/libkdegames" / CACHE_MARKER
        self.assertTrue(pending_payload.is_file())
        with patch.object(driver, "CLEAN_REPETITIONS", 1):
            campaign.measure()
            campaign.measure()
        self.assertFalse(pending_payload.exists())
        self.assertEqual(calls.count(("sample", "kde-serial", "clean", 1)), 1)
        self.assertEqual(calls.count(("primer", "kde-serial", "warm", 1)), 1)
        self.assertEqual(len(read_json(path)["attempts"]), 6)
        self.assertTrue((self.directory / "attempts/primer-kde-serial-warm-1/arm/jobs/libkdegames" / CACHE_MARKER).exists())
        self.assertTrue((self.directory / "warm-seed/libkdegames/fixture").exists())

    def test_failed_collection_retains_payloads_and_index(self):
        campaign, collection = self.make_campaign()
        path = self.directory / "collection.json"
        reference, attempt = fixture(self.directory, "sample-failed", "kde-serial", "clean", 1, 1)
        campaign.attempt = lambda *_args: (reference, attempt)
        with patch.object(driver, "prune_sample") as prune:
            with self.assertRaisesRegex(RuntimeError, "measurement refused"):
                campaign.collect(collection, path, set(), "kde-serial", "clean", 1)
            prune.assert_not_called()
        self.assertEqual(read_json(path)["attempts"], [reference])
        self.assertTrue((attempt / "arm/jobs/libkdegames" / CACHE_MARKER).exists())


if __name__ == "__main__":
    unittest.main()
