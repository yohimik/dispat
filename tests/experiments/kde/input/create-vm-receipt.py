"""Create the immutable campaign receipt after operator VM preflight."""
import json
from pathlib import Path
import sys

from provider import digest
from vm_image import PLATFORM, REFERENCE, QT_VERSION, validate


def main(stage, inventory, destination):
    qcow2 = stage / "suse-qt612.qcow2"
    qcow2_sha256 = digest(qcow2)
    if (stage / "qcow2.sha256").read_text().split()[0] != qcow2_sha256:
        raise ValueError("QCOW2 bytes differ from the acquisition digest")
    rootfs_sha256, rootfs_bytes = (stage / "rootfs.identity").read_text().split()
    if (stage / "qt-version.txt").read_text().splitlines() != [QT_VERSION] * 3:
        raise ValueError("runtime Qt, private RPM and pkg-config versions must agree")
    receipt = validate(dict(
        reference=REFERENCE, platform=PLATFORM,
        qcow2=dict(sha256=qcow2_sha256, bytes=qcow2.stat().st_size),
        rootfs=dict(sha256=rootfs_sha256, bytes=int(rootfs_bytes)),
        dockerImageId=(stage / "image.id").read_text().strip(),
        packageInventorySha256=digest(inventory), qtVersion=QT_VERSION,
    ))
    with destination.open("x") as stream:
        json.dump(receipt, stream, indent=2)
        stream.write("\n")


if __name__ == "__main__":
    main(*(Path(arg) for arg in sys.argv[1:]))
