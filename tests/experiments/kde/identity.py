#!/usr/bin/env python3
"""Verify the on-disk KDE checkouts and replay the selected public lock offline."""
import hashlib
import json
import os
from pathlib import Path
import stat
import subprocess
import sys


def offline_environment():
    environment = {key: value for key, value in os.environ.items() if not key.startswith("GIT_")}
    environment.update(GIT_CONFIG_GLOBAL=os.devnull, GIT_CONFIG_NOSYSTEM="1", GIT_OPTIONAL_LOCKS="0",
                       GIT_NO_LAZY_FETCH="1", GIT_CONFIG_COUNT="1",
                       GIT_CONFIG_KEY_0="protocol.allow", GIT_CONFIG_VALUE_0="never")
    return environment


def git(directory, *args):
    return subprocess.check_output(
        ["git", "--no-replace-objects", "-c", "safe.directory=" + str(directory),
         "-C", str(directory), *args], env=offline_environment())


def blob_id(path, mode):
    digest = hashlib.sha1(usedforsecurity=False)
    info = path.lstat()
    if mode == b"120000" and stat.S_ISLNK(info.st_mode):
        target = os.fsencode(os.readlink(path))
        digest.update(f"blob {len(target)}\0".encode())
        digest.update(target)
    elif mode in (b"100644", b"100755") and stat.S_ISREG(info.st_mode):
        executable = bool(info.st_mode & stat.S_IXUSR)
        if executable != (mode == b"100755"):
            raise ValueError(f"tracked executable bit differs: {path.name}")
        digest.update(f"blob {info.st_size}\0".encode())
        with path.open("rb") as stream:
            for block in iter(lambda: stream.read(1048576), b""):
                digest.update(block)
    else:
        raise ValueError(f"tracked file type differs: {path.name}")
    return digest.hexdigest().encode()


def verify_tree(directory, identity, separate=None):
    if directory.is_symlink() or not (directory / ".git").is_dir() or (directory / ".git").is_symlink():
        raise ValueError(f"expected local Git directory for {identity['id']}")
    revision, tree = git(directory, "rev-parse", "HEAD", "HEAD^{tree}").decode().splitlines()
    if (revision, tree) != (identity["revision"], identity["tree"]):
        raise ValueError(f"pinned revision/tree changed: {identity['id']}")
    git(directory, "fsck", "--full", "--no-reflogs", "--no-dangling")
    files = set()
    folders = set()
    records = git(directory, "ls-tree", "-rz", "--full-tree", revision).split(b"\0")
    for record in filter(None, records):
        meta, raw = record.split(b"\t", 1)
        mode, kind, expected = meta.split()
        relative = Path(os.fsdecode(raw))
        if kind != b"blob" or relative.is_absolute() or ".." in relative.parts or ".git" in relative.parts:
            raise ValueError(f"unsupported tracked tree entry in {identity['id']}: {relative}")
        for parent in reversed(relative.parents):
            if parent != Path(".") and not stat.S_ISDIR((directory / parent).lstat().st_mode):
                raise ValueError(f"tracked parent is not a directory in {identity['id']}: {parent}")
        if blob_id(directory / relative, mode) != expected:
            raise ValueError(f"tracked bytes differ in {identity['id']}: {relative}")
        files.add(relative)
        folders.update(relative.parents)
    def unreadable(error):
        raise error

    for current, dirs, leaves in os.walk(directory, followlinks=False, onerror=unreadable):
        prefix = Path(current).relative_to(directory)
        for name in list(dirs):
            relative = prefix / name
            if prefix == Path(".") and name in {".git", separate}:
                dirs.remove(name)
            elif (directory / relative).is_symlink() and relative in files:
                dirs.remove(name)
            elif relative not in folders:
                raise ValueError(f"unexpected source directory in {identity['id']}: {relative}")
        for name in leaves:
            relative = prefix / name
            if relative not in files:
                raise ValueError(f"unexpected source file in {identity['id']}: {relative}")


def verify_sources(inputs, public):
    identities = {entry["id"]: entry for entry in public["sources"]}
    expected = {"libkdegames", "kmines", "kfourinline", "ktexteditor", "kate", "kdevelop"}
    if set(identities) != expected or len(public["sources"]) != len(expected):
        raise ValueError("unexpected public source identities")
    sources = inputs / "sources"
    utilities = inputs / "ci-utilities"
    for name in sorted(expected):
        verify_tree(sources / name, identities[name])
    verify_tree(utilities, public["harness"]["ciUtilities"], separate="repo-metadata")
    verify_tree(utilities / "repo-metadata", public["harness"]["repoMetadata"])


SMALL_LOCK_SHA256 = "ab6fe1b0c0e2a194207c8e607f2c47f08ec9f82441e0c3b3c19786135642b0ed"


def verify_mirror_project(inputs, row):
    small = (inputs / "lock-small.json").read_bytes()
    if hashlib.sha256(small).hexdigest() != SMALL_LOCK_SHA256:
        raise ValueError("original small archive lock bytes changed")
    descriptor = json.loads(small)["project"]
    metadata = (inputs / "mirror/project.json").read_bytes()
    if len(metadata) != descriptor["bytes"] or hashlib.sha256(metadata).hexdigest() != descriptor["sha256"]:
        raise ValueError("mirror project metadata differs from the pinned small archive lock")
    large = inputs / "lock-large.json"
    if (row == "large" or large.exists()) and json.loads(large.read_bytes())["project"] != descriptor:
        raise ValueError("large archive lock disagrees with the pinned mirror project metadata")


def verify_phase(root, checkout, public_path, row, dispat):
    old = public_path.read_bytes()
    public = json.loads(old)
    harness = git(checkout, "rev-parse", "HEAD").decode().strip()
    if harness != public["harness"]["commit"]:
        raise ValueError("checkout HEAD differs from the public harness")
    if git(checkout, "status", "--porcelain=v1", "--untracked-files=all", "--", "tests/experiments/kde"):
        raise ValueError("benchmark harness working files changed")
    inputs = root / "inputs"
    verify_mirror_project(inputs, row)
    verify_sources(inputs, public)
    projector = checkout / "tests/experiments/kde/input/public-lock.py"
    regenerated = subprocess.check_output([
        sys.executable, "-B", str(projector), str(inputs),
        str(root / "vm-image/rpm-inventory.tsv"), harness,
        str(dispat), "small" if row == "small" else "combined",
    ], env=offline_environment())
    if regenerated != old or public_path.read_bytes() != old:
        raise ValueError("active row lock and public input lock no longer produce the same exact bytes")
    return public, hashlib.sha256(old).hexdigest(), harness
