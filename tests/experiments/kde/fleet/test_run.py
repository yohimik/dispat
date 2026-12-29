"""Host-driver checks with synthetic topology, mounts and placement evidence."""

import argparse
import json
from pathlib import Path
import tempfile
import unittest
from unittest.mock import patch

import run


class HostTopologyTest(unittest.TestCase):
    def simulate(self, split=False):
        def topology(path):
            if path.name == "online":
                return "0-31"
            cpu = int(path.parts[-3][3:])
            if path.name == "thread_siblings_list":
                partner = cpu ^ (8 if split else 1)
                return f"{min(cpu, partner)},{max(cpu, partner)}"
            if path.name == "physical_package_id":
                return "0"
            if path.name == "core_id":
                return str(cpu // 2)
            raise AssertionError(path)

        with (patch.object(run.platform, "system", return_value="Linux"),
              patch.object(run.platform, "machine", return_value="x86_64"),
              patch.object(Path, "read_text", topology)):
            return run.host_cpu_proof(run.CPU_DEFAULTS)

    def test_distinct_physical_cores(self):
        proof = self.simulate()
        self.assertEqual(proof["cpuTopology"]["0"], proof["cpuTopology"]["1"])
        self.assertNotEqual(proof["cpuTopology"]["0"], proof["cpuTopology"]["8"])

    def test_cross_slot_smt_rejected(self):
        with self.assertRaisesRegex(RuntimeError, "physical-core sibling"):
            self.simulate(split=True)


class DockerIsolationTest(unittest.TestCase):
    def test_distinct_row_inputs(self):
        self.assertEqual(run.lock_name("small"), "lock-small.json")
        self.assertEqual(run.lock_name("large"), "lock-large.json")

    def test_node_setup_leaves_stock_home_for_stock_to_create(self):
        with tempfile.TemporaryDirectory() as directory:
            work = Path(directory) / "provider"
            run.setup_node_work(run.Node("provider", "0-7", work))
            self.assertTrue((work / run.FLEET_HOME.name).is_dir())
            stock_home = work / "home"
            self.assertFalse(stock_home.exists())
            stock_home.mkdir()
            self.assertTrue(stock_home.is_dir())

    def test_inspect_requires_private_network_and_current_run_label(self):
        args = argparse.Namespace(
            inputs=Path("/srv/test/inputs"), tools=Path("/srv/test/kde/input"),
            dispat=Path("/srv/test/dispat"), cache="clean", run_id="example",
        )
        node = run.Node("worker-a", "8-15", Path("/srv/test/out/worker-a"))
        shared = Path("/srv/test/out/fleet")
        inspection = {
            "Id": "fixture", "Image": "fixture", "Config": {
                "User": f"{run.os.getuid()}:{run.os.getgid()}",
                "Labels": {"kde.run": args.run_id}, "Env": ["example-secret=fixture"],
            },
            "HostConfig": {
                "NetworkMode": "none", "PortBindings": {}, "Privileged": False,
                "PidMode": "", "IpcMode": "private", "CgroupnsMode": "private",
                "CpusetCpus": "8-15", "Memory": run.MEMORY, "MemorySwap": run.MEMORY,
            },
            "Mounts": [
                {"Source": str(src), "Destination": dest, "RW": not ro}
                for dest, (src, ro) in run.mounts_for(args, node, shared).items()
            ],
        }
        with patch.object(run, "docker", side_effect=lambda *a: json.dumps([inspection])):
            proof = run.verify_container("fixture", node, args, shared)
            self.assertNotIn("example-secret", json.dumps(proof))
            inspection["HostConfig"]["NetworkMode"] = "bridge"
            with self.assertRaisesRegex(RuntimeError, "unsafe Docker isolation"):
                run.verify_container("fixture", node, args, shared)
            inspection["HostConfig"]["NetworkMode"] = "none"
            inspection["Config"]["Labels"]["kde.run"] = "previous-attempt"
            with self.assertRaisesRegex(RuntimeError, "label differs"):
                run.verify_container("fixture", node, args, shared)


class PlacementEvidenceTest(unittest.TestCase):
    def test_actual_consumer_assignment_and_witness(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve()
            node = run.Node("worker-b", "16-23", root / "worker-b")
            node.work.mkdir()
            args = argparse.Namespace(out=root, cache="clean")
            digest = "a" * 64
            run.write_json(node.work / "fleet-job.json", {
                "node": "worker-b", "role": "consumer", "project": "kmines", "exitCode": 0,
                "startedNs": 10, "endedNs": 90, "providerManifestSha256": digest,
            })
            run.write_json(node.work / "envelope.json", {
                "project": "kmines", "startedNs": 12, "buildJobEndedNs": 84, "endedNs": 86,
                "cpuNs": 1000, "peakMemoryBytes": 2048, "peakRssBytes": 1536,
                "cpus": list(range(16, 24)), "memoryBytes": run.MEMORY, "exitStatus": 0,
            })
            run.write_json(node.work / "result.json", {
                "project": "kmines", "cache": "clean", "buildStartedNs": 20, "buildEndedNs": 80,
                "compileStartedNs": 30, "compileEndedNs": 70,
                "peakRssBytes": 1024, "buildJobs": 8, "witnessPath": "witness.json",
                "witnessPassed": True,
            })
            run.write_json(node.work / "node-proof.json", {
                "affinity": list(range(16, 24)), "effectiveCpuset": "16-23",
                "memoryBytes": run.MEMORY, "swapBytes": 0, "interfaces": ["lo"],
                "timeNamespace": "time:[1]", "observedNs": 5,
            })
            witness = {
                "consumer": "kmines", "providerManifestSha256": digest,
                "installedManifestSha256": digest, "servedArchiveSha256": "b" * 64, "configure": "passed",
                "compileHeader": "passed", "linkLibrary": "passed",
                "runtimeLibrary": "passed", "runtimeMethod": "test",
            }
            witness_path = node.work / "witness.json"
            run.write_json(witness_path, witness)
            with patch.object(run.os, "readlink", return_value="time:[1]"):
                project, job, manifest = run.read_job(args, node, (1, 100))
                self.assertEqual((project, job["nodeRole"], manifest), ("kmines", "worker-b", digest))
                self.assertEqual(job["witnessPath"], "worker-b/witness.json")
                self.assertEqual((job["compileStartedNs"], job["compileEndedNs"]), (30, 70))
                self.assertEqual((job["stockPeakRssBytes"], job["peakRssBytes"]), (1024, 1536))
                witness["runtimeLibrary"] = "failed"
                run.write_json(witness_path, witness)
                with self.assertRaisesRegex(RuntimeError, "mismatched consumed-library witness"):
                    run.read_job(args, node, (1, 100))


    def test_stock_job_overlap_without_compile_overlap_is_rejected(self):
        first = {"buildStartedNs": 10, "buildEndedNs": 100,
                 "compileStartedNs": 20, "compileEndedNs": 40}
        second = {"buildStartedNs": 30, "buildEndedNs": 110,
                  "compileStartedNs": 40, "compileEndedNs": 60}
        with self.assertRaisesRegex(RuntimeError, "CMake compile intervals did not overlap"):
            run.require_compile_overlap(first, second)
        second["compileStartedNs"] = 39
        run.require_compile_overlap(first, second)


class PhaseEvidenceTest(unittest.TestCase):
    def test_planning_and_coordination_are_measured_and_missing_receipt_is_blocked(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory).resolve()
            nodes = [
                run.Node(role, cpus, root / role)
                for role, cpus in (("provider", "0-7"), ("worker-a", "8-15"), ("worker-b", "16-23"))
            ]
            for node in nodes:
                node.work.mkdir()
            provider = nodes[0].work
            run.write_json(provider / "orchestrator-invocation.json", {
                "startedNs": 10, "endedNs": 99, "exitCode": 0,
            })
            run.write_json(provider / "fleet-job.json", {"startedNs": 25})
            observations = provider / "orchestrator-observations.jsonl"
            observations.write_text(json.dumps({
                "observedNs": 20, "event": {"message": "release plan ready"},
            }) + "\n")
            jobs = {
                "libkdegames": {"nodeRole": "first-node", "role": "provider",
                               "startedNs": 25, "endedNs": 44},
                "kmines": {"nodeRole": "worker-a", "role": "dependant", "endedNs": 90},
                "kfourinline": {"nodeRole": "worker-b", "role": "dependant", "endedNs": 88},
            }
            spans, unavailable = [], {}
            with patch("packtrace.measure_transfer", side_effect=RuntimeError("missing pack")):
                run.add_phase_evidence(nodes, jobs, spans, (1, 100), unavailable)
                self.assertEqual(
                    [(span["category"], span["startedNs"], span["endedNs"]) for span in spans],
                    [("planning", 10, 20), ("coordination", 20, 25)],
                )
                self.assertEqual(unavailable["kmines.transferAndVerification"], "missing pack")
                self.assertEqual(unavailable["kfourinline.transferAndVerification"], "missing pack")
                observations.unlink()
                spans, unavailable = [], {}
                run.add_phase_evidence(nodes, jobs, spans, (1, 100), unavailable)
                self.assertEqual(spans, [])
                self.assertIn("planningAndCoordination", unavailable)


if __name__ == "__main__":
    unittest.main()
