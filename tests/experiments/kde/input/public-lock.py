"""Project both private archive locks into the exact public K2 schema."""
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys

from provider import digest
from vm_image import SMALL_LOCK_SHA256, load

def read(file):
    return json.loads(file.read_bytes())

def emit(data):
    return (json.dumps(data, separators=(",", ":"), ensure_ascii=False) + "\n").encode()

def identity(file):
    return {"sha256": digest(file), "bytes": file.stat().st_size}

def main(inputs, inventory, wrapper_commit, binary, selection="combined"):
    script = Path(__file__).parent
    binary_sha256 = digest(binary)
    if binary_sha256 != "f0d208e1e42fbc4ee82afcc1c94f04aefb27f96cdfbf2ee03bbab7b1e6d556b6":
        raise ValueError("dispat executable differs from the verified Q10 rc.22 Linux amd64 asset")
    rows = {"small": ("small",), "combined": ("small", "large")}[selection]
    row_locks = [read(inputs / f"lock-{row}.json") for row in rows]
    pins = [line.split("\t") for line in (script / "pins.tsv").read_text().splitlines()]
    image = load(inputs)
    if digest(inventory) != image["packageInventorySha256"]:
        raise ValueError("RPM inventory differs from the VM image receipt")
    if digest(inputs / "lock-small.json") != SMALL_LOCK_SHA256:
        raise ValueError("original small archive lock bytes changed")
    expected_image = (script / "image.txt").read_text().strip()
    sources = {}
    for name, upstream, ref, revision, channel in pins:
        entry = row_locks[0]["sources"][name]
        if any(lock["sources"][name] != entry for lock in row_locks) or entry["revision"] != revision:
            raise ValueError(f"source identity mismatch: {name}")
        utilities = inputs / "ci-utilities"
        directory = utilities if name == "ci-utilities" else utilities / name if name == "repo-metadata" else inputs / "sources" / name
        command = ["git", "-c", "safe.directory=" + str(directory), "-C", directory, "archive", "--format=tar", revision]
        sha = hashlib.sha256()
        length = 0
        with subprocess.Popen(command, stdout=subprocess.PIPE) as process:
            for chunk in iter(lambda: process.stdout.read(1048576), b""):
                sha.update(chunk)
                length += len(chunk)
            if process.wait():
                raise ValueError(f"cannot render source archive: {name}")
        sources[name] = dict(id=name, url=entry["url"], ref=ref, revision=revision, channel=channel,
                             tree=entry["tree"], payload=dict(sha256=sha.hexdigest(), bytes=length))
    archives = {}
    for row, lock in zip(rows, row_locks, strict=True):
        if lock["image"] != (expected_image if row == "small" else image):
            raise ValueError(f"{row} archive lock has unexpected image provenance")
        for key, entry in lock["archives"].items():
            name, version = key.split("/")
            item = dict(identifier=name, channel=entry["branch"], version=version, revision=entry["revision"])
            for public, private in (("metadata", "metadata.json"), ("archive", "archive.tar")):
                item[public] = identity(inputs / "mirror" / key / private)
                if any(item[public][field] != entry[private][field] for field in ("sha256", "bytes")):
                    raise ValueError(f"archive bytes no longer match the lock: {key}/{private}")
            previous = archives.get(key)
            if previous and {k: v for k, v in previous.items() if k != "projects"} != item:
                raise ValueError(f"competing archive identity: {key}")
            item["projects"] = sorted(set((previous or {}).get("projects", [])) |
                                      {project for project, job in lock["jobs"].items() if key in job["archives"]})
            archives[key] = item
    if not re.fullmatch(r"[0-9a-f]{40}", wrapper_commit):
        raise ValueError("wrapper commit must be a complete SHA")
    resolution = {name: lock["jobs"][name] for lock in row_locks for name in sorted(lock["jobs"])}
    result = dict(schema="dispat-kde-input-lock/v1", image=image, sources=[
        source for name, source in sources.items() if name not in ("ci-utilities", "repo-metadata")],
        harness=dict(commit=wrapper_commit, dispat=dict(version="1.11.0-rc.22",
            commit="72f5a05d5a4174d5e7635d4102552dceeba279aa", platform="linux/amd64", sha256=binary_sha256),
            ciUtilities=sources["ci-utilities"], repoMetadata=sources["repo-metadata"]),
        archiveResolutionSha256=hashlib.sha256(emit(resolution)).hexdigest(),
        archives=[archives[key] for key in sorted(archives)])
    sys.stdout.buffer.write(emit(result))

if __name__ == "__main__":
    main(Path(sys.argv[1]), Path(sys.argv[2]), sys.argv[3], Path(sys.argv[4]), *sys.argv[5:])
