"""Synthetic evidence checks. No Docker commands or KDE inputs are needed."""

import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

import host
from arms import copy_payload, span
from validate import check_phases, check_result


def topology(widths):
    rows = []
    for core, siblings in enumerate(widths):
        rows.extend(f"{cpu},{core},0,Y" for cpu in siblings)
    return "\n".join(rows)


class DriverTests(unittest.TestCase):
    def test_keeps_smt_siblings_together(self):
        rows = topology([(core, core + 16) for core in range(16)])
        slots, topo = host.placement(rows, set(range(32)))
        self.assertEqual(slots[0], [0, 1, 2, 3, 16, 17, 18, 19])
        groups = [{topo[str(cpu)] for cpu in slot} for slot in slots]
        self.assertEqual([len(group) for group in groups], [4] * 4)
        self.assertEqual(len(set.union(*groups)), 16)

    def test_refuses_duplicate_or_unequal_cpu_topology(self):
        rows = topology([(cpu,) for cpu in range(32)])
        with self.assertRaisesRegex(RuntimeError, "duplicate"):
            host.placement(rows + "\n0,42,0,Y", set(range(32)))
        mixed = [(cpu,) for cpu in range(8)] + [(cpu, cpu + 12) for cpu in range(8, 20)]
        with self.assertRaisesRegex(RuntimeError, "unequal"):
            host.placement(topology(mixed), set(range(32)))

    def test_peak_disk_delta_is_derived_from_logged_baseline(self):
        with tempfile.TemporaryDirectory() as root:
            file = Path(root) / "gate-activity.jsonl"
            clean = {"atNs": 1, "gateJobs": [], "unrelatedContainers": []}
            busy = {"atNs": 2, "gateJobs": ["overlap"], "unrelatedContainers": []}
            monitor = host.Monitor(file, "run-id", [])
            with patch.object(host, "gate_activity", side_effect=[clean, busy]), \
                 patch.object(host, "occupied_bytes", side_effect=[50, 75]):
                monitor.sample()
                monitor.sample()
            self.assertEqual(monitor.peak - monitor.baseline, 25)
            self.assertTrue(monitor.invalid)
            self.assertEqual(len(file.read_text().splitlines()), 2)

    def test_archive_copy_counts_bytes_and_refuses_existing_destination(self):
        with tempfile.TemporaryDirectory() as root:
            source = Path(root) / "archive.tar"
            target = Path(root) / "copy.tar"
            source.write_bytes(b"example archive bytes")
            self.assertEqual(copy_payload(source, target), source.stat().st_size)
            self.assertEqual(target.read_bytes(), source.read_bytes())
            with self.assertRaises(FileExistsError):
                copy_payload(source, target)

    def test_transfer_and_verification_evidence(self):
        phases = [span("coordination", "create", 2, 3), span("archive", "archive-checksum", 3, 4)]
        for project in ("one", "two"):
            phases.extend([span("transfer", "local-reuse", 4, 4, project=project, wireBytes=0),
                           span("verification", "verify", 4, 5, project=project)])
        check_phases(phases, ("one", "two"), "kde-serial", 1, 6)
        with self.assertRaisesRegex(RuntimeError, "transferred bytes"):
            check_phases(phases, ("one", "two"), "kde-parallel", 1, 6)
        with self.assertRaisesRegex(RuntimeError, "planning"):
            check_phases(phases, ("one", "two"), "dispat-fleet", 1, 6)

    def test_only_kdevelop_allows_recorded_test_failures(self):
        result = {"project": "kdevelop", "cache": "clean", "buildJobs": 8,
                  "testCounts": {"passed": 5, "failed": 1, "skipped": 1},
                  "testStatus": "allowed-failure", "ccacheHits": 0, "ccacheMisses": 0}
        check_result(result, "kdevelop", "clean", False)
        with self.assertRaisesRegex(RuntimeError, "unaccepted"):
            check_result({**result, "project": "kate"}, "kate", "clean", False)


if __name__ == "__main__":
    unittest.main()
