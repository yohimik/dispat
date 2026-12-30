"""Remove disposable build data from completed, indexed K2 samples."""

import os
import re
import shutil
import stat
import tempfile
from pathlib import Path

from host import digest, evidence, read_json, require

JOB_PAYLOADS = (
    "src", "package-cache", "ccache", "kde-install", "provider-proof", "provider/kde-install",
)
FLEET_PAYLOADS = ("fleet-checkout", "worker-state")
BUILD_EVIDENCE = (
    "src/JUnitTestResults.xml",
    "src/_build/CMakeCache.txt",
    "src/_build/cmake-trace.log",
    "src/_build/Testing/Temporary/LastTest.log",
    "src/_build/Testing/Temporary/LastTestsFailed.log",
)
SAMPLE_KEYS = ("id", "arm", "cache", "repetition", "exitStatus")


def existing_path(root, relative):
    path = root
    for component in Path(relative).parts:
        path /= component
        try:
            mode = path.lstat().st_mode
        except FileNotFoundError:
            return None
        require(not stat.S_ISLNK(mode), f"prune path traverses a symlink: {path}")
        require(not path.is_mount(), f"prune path traverses a mount: {path}")
    return path


def preserve_build_evidence(job, sources):
    if not sources:
        return
    directory = job / "build-evidence"
    directory.mkdir(exist_ok=True)
    for source in sources:
        destination = directory / source.name
        if destination.exists():
            require(digest(source) == digest(destination), f"preserved build evidence differs: {destination}")
            continue
        with tempfile.NamedTemporaryFile(dir=directory, delete=False) as temporary:
            temporary_path = Path(temporary.name)
            try:
                with source.open("rb") as contents:
                    shutil.copyfileobj(contents, temporary)
                temporary.flush()
                os.replace(temporary_path, destination)
            finally:
                temporary_path.unlink(missing_ok=True)


def prune_sample(campaign, reference, projects):
    """Use only fixed job paths from a successfully validated measurement."""
    identifier = reference["id"]
    require(re.fullmatch(r"sample-[a-z0-9-]+", identifier), "refusing to prune a non-measurement attempt")
    require(reference["samplePath"] == f"attempts/{identifier}/sample.json", "invalid sample path for pruning")
    sample_path = evidence(campaign, reference["samplePath"])
    sample = read_json(sample_path)
    require(all(sample[key] == reference[key] for key in SAMPLE_KEYS)
            and sample["exitStatus"] == 0 and sample["armPath"] == "arm/arm.json"
            and sample["gateActivityPath"] == "gate-activity.jsonl",
            "refusing to prune an unsuccessful or mismatched sample")
    evidence(sample_path.parent, sample["gateActivityPath"])
    arm_path = evidence(sample_path.parent, sample["armPath"])
    arm = read_json(arm_path)
    require(all(arm[key] == sample[key] for key in ("id", "row", "arm", "cache"))
            and set(arm["jobs"]) == set(projects), "arm evidence differs from indexed sample")
    fleet = arm["arm"] == "dispat-fleet"
    require(fleet or arm["arm"] in ("kde-serial", "kde-parallel"), "unknown arm for pruning")
    require(shutil.rmtree.avoids_symlink_attacks, "job pruning requires symlink-safe directory removal")

    jobs = set()
    planned = []
    for index, project in enumerate(projects):
        entry = arm["jobs"][project]
        if fleet:
            node = entry["nodeRole"]
            require(node in (("first-node",) if index == 0 else ("worker-a", "worker-b")),
                    "invalid fleet node for pruning")
            relative = Path("provider" if node == "first-node" else node)
        else:
            relative = Path("jobs") / project
        require(relative not in jobs and entry["resultPath"] == str(relative / "result.json"),
                "result path differs from the fixed job layout")
        jobs.add(relative)

        result = evidence(arm_path.parent, entry["resultPath"])
        job = result.parent
        for filename in ("builder.log", "compile.json", "envelope.json"):
            evidence(job, filename)
        if index:
            require(entry["witnessPath"] == str(relative / "witness.json"), "unexpected consumer witness path")
            for filename in ("witness.json", "witness-detail.json"):
                evidence(job, filename)
        if not index:
            evidence(job, "kde-provider.json")
        if fleet and index:
            transfer = read_json(evidence(job, "host-artifact-transfer.json"))
            pack = Path(transfer["packPath"])
            require(pack.parts and pack.parts[0] == "git-pack-traces", "transfer pack is outside retained evidence")
            evidence(job, pack.as_posix())
        if (fleet and index) or (not fleet and (not index or arm["arm"] == "kde-parallel")):
            for filename in ("provider/archive.tar", "provider/kde-provider.json"):
                evidence(job, filename)

        sources = [path for name in BUILD_EVIDENCE if (path := existing_path(job, name))]
        for source in sources:
            require(source.is_file(), f"unexpected build evidence type: {source}")
            existing_path(job, f"build-evidence/{source.name}")
        payloads = JOB_PAYLOADS + (FLEET_PAYLOADS if fleet else ())
        paths = [path for name in payloads if (path := existing_path(job, name))]
        require(all(path.is_dir() for path in paths), "prune payload is not a directory")
        planned.append((job, sources, paths))

    for job, sources, _ in planned:
        preserve_build_evidence(job, sources)
    for _, _, paths in planned:
        for path in paths:
            shutil.rmtree(path)
