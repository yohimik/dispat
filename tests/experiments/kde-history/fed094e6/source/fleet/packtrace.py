"""Measure received Git pack bytes for one verified provider artifact transfer."""

import json
import os
from pathlib import Path
import re
import shlex
import shutil
import struct
import subprocess
import sys
import tempfile
import time

TRACE_DIR = "git-pack-traces"


def measurement_environment(job, provider_mailbox_url, env):
    """Install an invocation-local Git shim in the worker's existing environment."""
    job = Path(job).resolve()
    if not provider_mailbox_url.startswith("file:///"):
        raise ValueError("provider mailbox must be a local file URL")
    real_git = shutil.which("git", path=env.get("PATH", os.defpath))
    if real_git is None:
        raise RuntimeError("worker requires Git")
    trace_dir = job / TRACE_DIR
    trace_dir.mkdir(mode=0o700)
    shim_dir = trace_dir / "bin"
    shim_dir.mkdir(mode=0o700)
    command = shlex.join([sys.executable, str(Path(__file__).resolve())])
    shim = shim_dir / "git"
    shim.write_text(
        """#!/bin/sh
unset GIT_TRACE_PACKFILE
saw_fetch=
saw_remote=
for arg do
    case "$arg" in
        fetch) saw_fetch=yes ;;
        "$KDE_TRACE_REMOTE") saw_remote=yes ;;
    esac
done
if [ "$saw_fetch" = yes ] && [ "$saw_remote" = yes ]; then
"""
        + f'    exec {command} "$@"\n'
        + 'fi\nexec "$KDE_TRACE_GIT" "$@"\n',
        encoding="utf-8",
    )
    shim.chmod(0o700)
    return dict(
        env, PATH=str(shim_dir) + os.pathsep + env.get("PATH", os.defpath),
        KDE_TRACE_GIT=str(Path(real_git).resolve()), KDE_TRACE_REMOTE=provider_mailbox_url,
        KDE_TRACE_DIR=str(trace_dir), GIT_ALLOW_PROTOCOL="file",
    )


def fetch_checkout(args, remote):
    """Recognize the local Git runner's explicit provider fetch arguments."""
    checkout = Path.cwd()
    index = 0
    while index < len(args) and args[index] in ("-c", "-C"):
        option, value = args[index:index + 2]
        if option == "-C" and value:
            checkout /= value
        index += 2
    if args[index:index + 1] == ["fetch"] and remote in args[index + 1:]:
        return checkout.resolve()
    return None


def git_shim(args):
    git = os.environ["KDE_TRACE_GIT"]
    env = dict(os.environ)
    env.pop("GIT_TRACE_PACKFILE", None)
    checkout = fetch_checkout(args, env["KDE_TRACE_REMOTE"])
    if checkout is None:
        os.execve(git, [git, *args], env)
    capture = Path(tempfile.mkdtemp(prefix="fetch-", dir=env["KDE_TRACE_DIR"]))
    path = capture / "received.pack"
    env["GIT_TRACE_PACKFILE"] = str(path)
    started = time.monotonic_ns()
    result = subprocess.run([git, *args], env=env)
    ended = time.monotonic_ns()
    event = {
        "checkout": str(checkout), "startedNs": started, "endedNs": ended,
        "status": result.returncode,
    }
    staged = capture / ".event.json"
    staged.write_text(json.dumps(event) + "\n", encoding="utf-8")
    staged.replace(capture / "event.json")
    return result.returncode if result.returncode >= 0 else 128 - result.returncode


def plumbing(repository, *args, env=None, stdin=None):
    if env is None:
        env = {key: value for key, value in os.environ.items() if not key.startswith("GIT_")}
    result = subprocess.run(
        ["git", "-C", str(repository), *args], env=env, stdin=stdin,
        text=True, stdout=subprocess.PIPE, stderr=subprocess.PIPE,
    )
    if result.returncode:
        detail = next((line.strip() for line in result.stderr.splitlines() if line.strip()), "")
        raise RuntimeError(f"git {args[0]} exited {result.returncode}: {detail[:300]}")
    return result.stdout.strip()


def wire_objects(pack, checkout, temporary):
    """Index a private copy; exclude any bases Git adds while fixing a thin pack."""
    size = pack.stat().st_size
    object_format = plumbing(checkout, "rev-parse", "--show-object-format")
    checksum_size = {"sha1": 20, "sha256": 32}[object_format]
    object_dir = plumbing(checkout, "rev-parse", "--path-format=absolute", "--git-path", "objects")
    env = {key: value for key, value in os.environ.items() if not key.startswith("GIT_")}
    # Alternate path syntax uses double-quoted C escapes.
    env["GIT_ALTERNATE_OBJECT_DIRECTORIES"] = json.dumps(object_dir, ensure_ascii=False)
    # Git inherits the raw descriptor and must start at the first pack byte.
    with pack.open("rb", buffering=0) as source:
        header = source.read(12)
        if len(header) != 12 or size < 12 + checksum_size:
            raise RuntimeError("received Git pack is incomplete")
        signature, version, wire_count = struct.unpack(">4sII", header)
        if signature != b"PACK" or version not in (2, 3):
            raise RuntimeError("unexpected received Git pack header")
        source.seek(0)
        plumbing(temporary, "init", "--quiet", "--bare", "--object-format=" + object_format)
        outcome = plumbing(temporary, "index-pack", "--stdin", "--fix-thin", env=env, stdin=source)
    pack_id = outcome.split()[-1]
    if not re.fullmatch(r"[0-9a-f]{%d}" % (2 * checksum_size), pack_id):
        raise RuntimeError("git index-pack did not report a pack ID")
    index = temporary / "objects" / "pack" / f"pack-{pack_id}.idx"
    decoded = plumbing(temporary, "verify-pack", "-v", str(index), env=env)
    objects = {}
    for row in decoded.splitlines():
        fields = row.split()
        if len(fields) >= 5 and re.fullmatch(r"[0-9a-f]{%d}" % (2 * checksum_size), fields[0]):
            if int(fields[4]) < size - checksum_size:
                objects[fields[0]] = fields[1]
    if len(objects) != wire_count:
        raise RuntimeError("verified object count differs from received pack header")
    return objects, env


def subtree_objects(repository, tree, env):
    listing = plumbing(repository, "ls-tree", "-r", "-t", "-z", tree, env=env)
    return {tree, *(item.split("\t", 1)[0].split()[2]
                             for item in listing.split("\0") if item)}


def measure_transfer(job, manifest_path, marker_path="outputs/kde-supply/kde-provider.json",
                     container_job=Path("/job")):
    """Return one attributable pack observation or fail closed on missing evidence."""
    job = Path(job).resolve()
    verified_started = time.monotonic_ns()
    trace = job / TRACE_DIR
    matches = []
    references = set()
    supply_path = Path(marker_path).parent
    install_path = (supply_path / "kde-install").as_posix()
    for capture in sorted(trace.glob("fetch-*")):
        pack = capture / "received.pack"
        if not pack.exists() or not pack.stat().st_size:
            continue
        event = json.loads((capture / "event.json").read_text(encoding="utf-8"))
        checkout = job / Path(event["checkout"]).relative_to(container_job)
        if not checkout.resolve().is_relative_to(job):
            raise RuntimeError("worker Git checkout escaped its job root")
        marker_oid = plumbing(checkout, "hash-object", "--no-filters", "--", str(manifest_path))
        with tempfile.TemporaryDirectory(prefix="verify-", dir=trace) as directory:
            repository = Path(directory)
            objects, env = wire_objects(pack, checkout, repository)
            carriers = {}
            for oid, kind in objects.items():
                if kind != "commit":
                    continue
                entry = plumbing(repository, "ls-tree", oid, "--", marker_path, env=env)
                if entry.split("\t", 1)[0].split()[1:] != ["blob", marker_oid]:
                    continue
                install = plumbing(repository, "ls-tree", oid, "--", install_path, env=env)
                install = install.split("\t", 1)[0].split()
                if len(install) != 3 or install[:2] != ["040000", "tree"]:
                    raise RuntimeError("provider carrier lacks its kde-install tree")
                supply = plumbing(repository, "rev-parse", oid + ":" + supply_path.as_posix(), env=env)
                carriers[oid] = (supply, install[2])
            if not carriers:
                if marker_oid in objects:
                    raise RuntimeError("provider pack transferred its marker without a carrier")
                continue
            carrier_trees = set(carriers.values())
            if len(carrier_trees) != 1 or type(event["status"]) is not int or event["status"] != 0:
                raise RuntimeError("provider pack lacks a unique successful artifact transfer")
            supply, install_tree = carrier_trees.pop()
            payload_objects = objects.keys() & subtree_objects(repository, supply, env)
            if not payload_objects - {supply}:
                references.add(supply)
                continue
            install_payload = objects.keys() & subtree_objects(repository, install_tree, env)
            if (marker_oid not in payload_objects
                    or not any(objects[oid] == "blob" for oid in install_payload - {marker_oid})):
                raise RuntimeError("provider pack lacks its marker or kde-install payload")
            matches.append({
                "startedNs": event["startedNs"], "endedNs": event["endedNs"],
                "wireBytes": pack.stat().st_size, "carrierOids": sorted(carriers),
                "transport": "git-receive-packfile", "timingBasis": "git-fetch-envelope",
                "supplyTreeOid": supply, "manifestOid": marker_oid,
                "packPath": pack.relative_to(job).as_posix(),
                "artifactObjectCount": len(payload_objects),
                "otherObjectCount": len(objects) - len(payload_objects),
            })
    if len(matches) != 1:
        raise RuntimeError(f"expected one attributable provider pack, found {len(matches)}")
    if references - {matches[0]["supplyTreeOid"]}:
        raise RuntimeError("reference-only provider pack names a different supply tree")
    return dict(matches[0], verificationStartedNs=verified_started,
                verificationEndedNs=time.monotonic_ns())


if __name__ == "__main__":
    sys.exit(git_shim(sys.argv[1:]))
