"""Exercise carrier attribution with isolated real Git packs."""

import json
from pathlib import Path
import subprocess
import tempfile
import unittest

import packtrace
import test_packtrace


SUPPLY = "outputs/kde-supply"
INSTALL = f"{SUPPLY}/kde-install"
NEW_FILE = f"{INSTALL}/bin/new"
SHARED_FILE = f"{INSTALL}/bin/shared"
SIBLING = f"{SUPPLY}/control"
SHARED = b"already in the checkout\n"


class PackCarrierTest(unittest.TestCase):
    def setUp(self):
        directory = tempfile.TemporaryDirectory(prefix="kde-carriers-")
        self.addCleanup(directory.cleanup)
        self.git = test_packtrace.PackTraceTest()
        (self.provider, self.job, self.checkout, self.marker,
         self.manifest, self.env) = self.git.fixture(Path(directory.name))
        self.trace = self.job / packtrace.TRACE_DIR

    def setup_carrier(self):
        self.carrier = self.git.commit(self.provider, {
            self.marker: self.manifest.read_bytes(),
            NEW_FILE: b"new install payload\n",
            SHARED_FILE: SHARED,
            SIBLING: b"outside the install\n",
        })
        self.marker_oid = self.oid(self.marker)
        self.payload_oid = self.oid(NEW_FILE)

    def oid(self, path):
        return self.git.git(self.provider, "rev-parse", f"{self.carrier}:{path}")

    def seed_checkout(self):
        self.git.git(self.checkout, "fetch", "--no-tags", self.provider.as_uri(),
                     "HEAD:refs/heads/fixture-base")

    def capture(self, name, *objects, status=0, start=10, end=20):
        capture = self.trace / f"fetch-{name}"
        capture.mkdir()
        pack = capture / "received.pack"
        with pack.open("wb") as output:
            subprocess.run(
                ["git", "-C", str(self.provider), "pack-objects", "--stdout"],
                input="\n".join(dict.fromkeys(objects)) + "\n", text=True,
                stdout=output, stderr=subprocess.PIPE, check=True,
            )
        (capture / "event.json").write_text(json.dumps(dict(
            checkout=str(self.checkout), startedNs=start, endedNs=end, status=status,
        )), encoding="utf-8")
        return pack

    def measure(self):
        return packtrace.measure_transfer(self.job, self.manifest, self.marker, container_job=self.job)

    def test_transfer_with_preexisting_blob_then_late_references_preserves_spans(self):
        self.git.commit(self.provider, {"preexisting": SHARED})
        self.git.fetch(self.checkout, self.provider, self.env, "HEAD:refs/heads/shared")
        self.setup_carrier()
        self.git.fetch(self.checkout, self.provider, self.env, "HEAD:refs/heads/carrier")
        transfer = self.measure()
        supply = self.oid(SUPPLY)
        self.assertEqual(transfer["carrierOids"], [self.carrier])
        self.assertEqual(transfer["supplyTreeOid"], supply)

        late_commits = [
            self.git.commit(self.provider, {"ledger": b"decision\n"}),
            self.git.commit(self.provider, {"ledger": b"published\n"}),
        ]
        self.git.fetch(self.checkout, self.provider, self.env, "HEAD:refs/heads/ledger")
        report = self.measure()
        self.assertEqual(report["packPath"], transfer["packPath"])
        for key in ("startedNs", "endedNs", "wireBytes", "carrierOids",
                    "supplyTreeOid", "manifestOid", "artifactObjectCount", "otherObjectCount"):
            self.assertEqual(report[key], transfer[key])
        self.assertLessEqual(report["verificationStartedNs"], report["verificationEndedNs"])

        decoded = []
        for pack in sorted(self.trace.glob("fetch-*/received.pack")):
            with tempfile.TemporaryDirectory() as directory:
                objects, _ = packtrace.wire_objects(pack, self.checkout, Path(directory))
            decoded.append(objects)
        by_carrier = next(objects for objects in decoded if self.carrier in objects)
        self.assertNotIn(self.oid(SHARED_FILE), by_carrier)
        self.assertIn(self.marker_oid, by_carrier)
        self.assertIn(self.payload_oid, by_carrier)
        by_reference = next(objects for objects in decoded if late_commits[-1] in objects)
        self.assertTrue(set(late_commits) <= by_reference.keys())
        self.assertFalse({self.marker_oid, self.payload_oid} & by_reference.keys())

    def test_reference_only_does_not_prove_transfer(self):
        self.setup_carrier()
        self.seed_checkout()
        self.capture("reference", self.carrier, self.oid(SUPPLY))
        with self.assertRaisesRegex(RuntimeError, "found 0"):
            self.measure()

    def test_two_payload_packs_are_ambiguous(self):
        self.setup_carrier()
        self.seed_checkout()
        for name in ("first", "second"):
            self.capture(name, self.carrier, self.marker_oid, self.payload_oid)
        with self.assertRaisesRegex(RuntimeError, "found 2"):
            self.measure()

    def test_failed_payload_pack_is_not_eligible(self):
        self.setup_carrier()
        self.seed_checkout()
        self.capture("failed", self.carrier, self.marker_oid, self.payload_oid, status=1)
        with self.assertRaisesRegex(RuntimeError, "unique successful"):
            self.measure()

    def test_marker_and_install_payload_cannot_be_split_across_carriers(self):
        self.setup_carrier()
        self.seed_checkout()
        self.capture("a", self.carrier, self.payload_oid)
        self.capture("b", self.carrier, self.marker_oid)
        with self.assertRaisesRegex(RuntimeError, "marker or kde-install payload"):
            self.measure()

    def test_sibling_blob_and_install_tree_do_not_supply_install_file_bytes(self):
        self.setup_carrier()
        self.seed_checkout()
        self.capture("marker", self.carrier, self.marker_oid, self.oid(INSTALL), self.oid(SIBLING))
        with self.assertRaisesRegex(RuntimeError, "marker or kde-install payload"):
            self.measure()

    def test_references_to_another_supply_tree_cannot_be_skipped(self):
        self.setup_carrier()
        changed = self.git.commit(self.provider, {SIBLING: b"different supply identity\n"})
        self.seed_checkout()
        self.capture("reference-first", changed)
        self.capture("transfer", self.carrier, self.marker_oid, self.payload_oid)
        self.capture("reference-last", changed)
        with self.assertRaisesRegex(RuntimeError, "different supply tree"):
            self.measure()

    def test_one_pack_cannot_mix_conflicting_supply_carriers(self):
        self.setup_carrier()
        changed = self.git.commit(self.provider, {SIBLING: b"different supply identity\n"})
        self.seed_checkout()
        self.capture("conflict", self.carrier, changed, self.marker_oid, self.payload_oid)
        with self.assertRaisesRegex(RuntimeError, "unique successful"):
            self.measure()

    def test_marker_without_carrier_cannot_be_borrowed(self):
        self.setup_carrier()
        self.seed_checkout()
        self.capture("a", self.marker_oid)
        self.capture("b", self.carrier, self.payload_oid)
        with self.assertRaisesRegex(RuntimeError, "marker without a carrier"):
            self.measure()
