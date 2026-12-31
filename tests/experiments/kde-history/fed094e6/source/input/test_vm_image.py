import json
import unittest
from unittest.mock import Mock

from vm_image import PLATFORM, QCOW2_BYTES, QT_VERSION, REFERENCE, validate, verify_local


class VMImageTests(unittest.TestCase):
    def setUp(self):
        self.image_id = "sha256:" + "a" * 64
        self.receipt = dict(reference=REFERENCE, platform=PLATFORM, qtVersion=QT_VERSION,
                            qcow2=dict(sha256="b" * 64, bytes=QCOW2_BYTES),
                            rootfs=dict(sha256="c" * 64, bytes=1000),
                            dockerImageId=self.image_id, packageInventorySha256="d" * 64)

    def test_local_only_accepts_exact_id_and_platform(self):
        docker = Mock(return_value=json.dumps([dict(Id=self.image_id, Os="linux", Architecture="amd64")]))
        verify_local(validate(self.receipt), self.image_id, docker)
        docker.assert_called_once_with("image", "inspect", self.image_id)
        with self.assertRaisesRegex(ValueError, "does not match the VM receipt"):
            verify_local(self.receipt, "suse-qt612:latest", docker)
        docker.return_value = json.dumps([dict(Id=self.image_id, Os="linux", Architecture="arm64")])
        with self.assertRaisesRegex(ValueError, "local Docker image identity"):
            verify_local(self.receipt, self.image_id, docker)

    def test_receipt_refuses_legacy_container_or_wrong_disk(self):
        with self.assertRaisesRegex(ValueError, "fields"):
            validate({"manifest": {"sha256": "a" * 64}})
        self.receipt["qcow2"]["bytes"] -= 1
        with self.assertRaisesRegex(ValueError, "length"):
            validate(self.receipt)
