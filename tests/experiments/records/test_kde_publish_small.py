"""Offline publication adapter checks with synthetic evidence."""

from contextlib import redirect_stderr
import hashlib
import io
import json
from pathlib import Path
import runpy
import sys
import tempfile
import unittest
from unittest.mock import patch

ADAPTER_PATH = Path(__file__).with_name("adapt-kde.py")
ADAPTER = runpy.run_path(ADAPTER_PATH)
MAIN = ADAPTER["main"]
CANONICAL = ADAPTER["canonical"]


def sha(data):
    return hashlib.sha256(data).hexdigest()


class PublishSmallTests(unittest.TestCase):
    def setUp(self):
        temporary = tempfile.TemporaryDirectory()
        self.addCleanup(temporary.cleanup)
        self.root = Path(temporary.name)
        self.out = self.root / "output"
        resolution = "1" * 64
        harness = "2" * 40
        dispat = "3" * 40
        lock = {
            "schema": "dispat-kde-input-lock/v1",
            "harness": {"commit": harness, "dispat": {"commit": dispat}},
            "archiveResolutionSha256": resolution,
        }
        self.lock_bytes = CANONICAL(lock)
        lock_digest = sha(self.lock_bytes)
        self.record = {
            "schema": "dispat-kde-experiment/v1",
            "campaign": "kde-stable-linux",
            "harnessCommit": harness,
            "dispatCommit": dispat,
            "inputsSha256": lock_digest,
            "rows": [{"id": "small", "inputsSha256": lock_digest, "archiveResolutionSha256": resolution}],
        }
        self.private_bytes = CANONICAL({"releaseReady": False, "record": self.record})
        self.receipt = {
            "schema": "dispat-kde-audit/v1",
            "mode": "private-small",
            "fixture": False,
            "projectionSha256": sha(self.private_bytes),
            "locks": {"small": lock_digest},
            "acceptedSamples": 18,
            "failedAttempts": 0,
            "qualifiedControls": 6,
        }
        self.receipt_digest = sha(CANONICAL(self.receipt))
        self.write_receipt()
        (self.root / "private.json").write_bytes(self.private_bytes)
        (self.root / "lock.json").write_bytes(self.lock_bytes)
        self.args = [
            str(ADAPTER_PATH), str(self.root), str(self.out), "--publish-small",
            "--small", "private.json", "--small-inputs", "lock.json", "--audit", "audit.json",
        ]
        self.pins = {
            "PUBLISH_SMALL_PROJECTION": sha(self.private_bytes),
            "PUBLISH_SMALL_RECEIPT": self.receipt_digest,
            "PUBLISH_SMALL_LOCK": lock_digest,
            "PUBLISH_SMALL_RESOLUTION": resolution,
            "PUBLISH_SMALL_HARNESS": harness,
            "PUBLISH_SMALL_DISPAT": dispat,
        }

    def write_receipt(self, digest=None):
        value = {**self.receipt, "receiptSha256": self.receipt_digest if digest is None else digest}
        (self.root / "audit.json").write_bytes(CANONICAL(value))

    def promote(self, args=None):
        with patch.dict(MAIN.__globals__, self.pins), patch.object(sys, "argv", args or self.args):
            MAIN()

    def test_promotes_losslessly_to_three_canonical_files(self):
        self.promote()
        self.assertEqual({file.name for file in self.out.iterdir()}, {"record.json", "inputs.json", "SHA256SUMS"})
        raw = (self.out / "record.json").read_bytes()
        record = json.loads(raw)
        self.assertEqual(raw, CANONICAL(record))
        self.assertEqual(list(record)[:2], ["schema", "largeRow"])
        self.assertEqual(record["schema"], "dispat-kde-experiment/v2")
        self.assertEqual(record.pop("largeRow"), "not-measured")
        record["schema"] = "dispat-kde-experiment/v1"
        self.assertEqual(CANONICAL({"releaseReady": False, "record": record}), self.private_bytes)
        self.assertEqual((self.out / "inputs.json").read_bytes(), self.lock_bytes)
        self.assertEqual((self.out / "SHA256SUMS").read_text(),
                         f"{sha(raw)}  record.json\n{sha(self.lock_bytes)}  inputs.json\n")

    def test_receipt_digest_is_recomputed_and_pinned(self):
        self.receipt["failedAttempts"] = 1
        for digest in (self.receipt_digest, sha(CANONICAL(self.receipt))):
            with self.subTest(digest=digest):
                self.write_receipt(digest)
                with self.assertRaisesRegex(ValueError, "audit receipt digest"):
                    self.promote()
                self.assertFalse(self.out.exists())

    def test_rejects_projection_or_lock_substitution(self):
        variants = [
            ("private.json", self.private_bytes, {"releaseReady": False, "record": {**self.record, "rows": []}},
             "private projection is not the audited"),
            ("lock.json", self.lock_bytes, {**json.loads(self.lock_bytes), "archiveResolutionSha256": "4" * 64},
             "small lock is not the audited"),
        ]
        for name, old, substitute, error in variants:
            with self.subTest(name=name):
                (self.root / name).write_bytes(CANONICAL(substitute))
                with self.assertRaisesRegex(ValueError, error):
                    self.promote()
                self.assertFalse(self.out.exists())
                (self.root / name).write_bytes(old)

    def test_promotion_requires_exclusive_explicit_arguments(self):
        variants = [
            self.args + ["--inputs", "lock.json"],
            self.args + ["--large", "other.json"],
            self.args + ["--small-only"],
            self.args[:-2],
            self.args[:-4] + self.args[-2:],
        ]
        for arguments in variants:
            with self.subTest(arguments=arguments), redirect_stderr(io.StringIO()):
                with self.assertRaises(SystemExit) as error:
                    self.promote(arguments)
                self.assertEqual(error.exception.code, 2)
                self.assertFalse(self.out.exists())
