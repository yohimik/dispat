"""Identity checks for the imported KDE VM root filesystem."""
import json
import re

REFERENCE = "https://s3.kde.org/ci-vm-images/suse-qt612.qcow2"
PLATFORM = "linux/amd64"
QT_VERSION = "6.12.1"
QCOW2_BYTES = 14308540416
SMALL_LOCK_SHA256 = "ab6fe1b0c0e2a194207c8e607f2c47f08ec9f82441e0c3b3c19786135642b0ed"
DIGEST = re.compile(r"[0-9a-f]{64}")


def validate(receipt):
    fields = {"reference", "platform", "qcow2", "rootfs", "dockerImageId",
              "packageInventorySha256", "qtVersion"}
    if set(receipt) != fields:
        raise ValueError("VM image receipt fields do not match the approved schema")
    if (receipt["reference"], receipt["platform"], receipt["qtVersion"]) != (REFERENCE, PLATFORM, QT_VERSION):
        raise ValueError("VM image source, platform or Qt version differs from the approved input")
    for field in ("qcow2", "rootfs"):
        blob = receipt[field]
        if (not isinstance(blob, dict) or set(blob) != {"sha256", "bytes"}
                or not isinstance(blob["sha256"], str) or not DIGEST.fullmatch(blob["sha256"])
                or type(blob["bytes"]) is not int or blob["bytes"] <= 0):
            raise ValueError(f"invalid VM image {field} descriptor")
    if receipt["qcow2"]["bytes"] != QCOW2_BYTES:
        raise ValueError("QCOW2 length differs from the approved publication")
    if not isinstance(receipt["dockerImageId"], str) or not re.fullmatch(r"sha256:[0-9a-f]{64}", receipt["dockerImageId"]):
        raise ValueError("VM image must have a complete immutable local Docker ID")
    if not isinstance(receipt["packageInventorySha256"], str) or not DIGEST.fullmatch(receipt["packageInventorySha256"]):
        raise ValueError("invalid VM image package inventory SHA-256")
    return receipt


def load(inputs):
    return validate(json.loads((inputs / "vm-image.json").read_bytes()))


def verify_local(receipt, image_id, docker):
    if image_id != receipt["dockerImageId"]:
        raise ValueError("requested Docker image ID does not match the VM receipt")
    image, = json.loads(docker("image", "inspect", image_id))
    if (image["Id"], image["Os"], image["Architecture"]) != (image_id, "linux", "amd64"):
        raise ValueError("local Docker image identity does not match the approved VM image")
