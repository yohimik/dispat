#!/usr/bin/env python3
"""Qualify and measure the three KDE arms on the approved Linux host."""

import argparse
import fcntl
import json
import math
import os
import platform
import re
import shutil
import signal
import stat
import subprocess
import sys
import uuid
from pathlib import Path

sys.dont_write_bytecode = True
os.environ["PYTHONDONTWRITEBYTECODE"] = "1"

from arms import Arms, CONTROLS
from attempt_limit import bounded_attempt, remove_attempt_containers
from host import Monitor, command, digest, evidence, now, placement, read_json, require, utc, write_json
from prune import prune_sample
from validate import validate_arm
from input.vm_image import load as load_vm_image, verify_local

ROWS = {"small": ("libkdegames", "kmines", "kfourinline"),
        "large": ("ktexteditor", "kate", "kdevelop")}
ARMS = ("kde-serial", "kde-parallel", "dispat-fleet")
CLEAN_REPETITIONS = 5
ID_PATTERN = re.compile(r"^[A-Za-z0-9][A-Za-z0-9-]*$")


class Campaign:
    def __init__(self, options):
        self.options = options
        self.projects = ROWS[options.row]
        self.directory = options.root / "runs" / options.row / options.campaign
        self.directory.mkdir(parents=True, exist_ok=True)
        self.slots, self.topology = placement(command("lscpu", "--physical", "-p=CPU,CORE,SOCKET,ONLINE"),
                                              os.sched_getaffinity(0))
        public_lock = read_json(options.public_inputs)
        require(public_lock["schema"] == "dispat-kde-input-lock/v1", "public inputs are not a frozen KDE lock")
        receipt = load_vm_image(options.root / "inputs")
        require(receipt == public_lock["image"], "public image does not match the VM receipt")
        verify_local(receipt, options.image, lambda *args: command("docker", *args))
        dispat = public_lock["harness"]["dispat"]
        require(digest(options.dispat) == dispat["sha256"], "dispat binary does not match the input lock")
        self.identity = {
            "inputsSha256": digest(options.public_inputs),
            "harnessCommit": command("git", "-C", str(options.checkout), "rev-parse", "HEAD"),
            "dispatCommit": dispat["commit"],
        }
        require(self.identity["harnessCommit"] == public_lock["harness"]["commit"],
                "checkout does not match the frozen harness commit")
        require(not command("git", "-C", str(options.checkout), "status", "--porcelain", "--", "tests/experiments/kde"),
                "the benchmark harness has uncommitted changes")
        docker_root = Path(command("docker", "info", "--format", "{{.DockerRootDir}}"))
        self.disk_mounts = list({options.root.stat().st_dev: options.root, docker_root.stat().st_dev: docker_root}.values())
        self.arms = Arms(options, self.slots, self.projects)
        os.sched_setaffinity(0, set(self.slots[-1]))

    def attempt(self, kind, arm, cache, repetition, seed=None, primer=False):
        identifier = f"{kind}-{arm}-{cache}-{repetition}-{uuid.uuid4().hex[:10]}"
        directory = self.directory / "attempts" / identifier
        output = directory / "arm"
        directory.mkdir(parents=True)
        monitor = Monitor(directory / "gate-activity.jsonl", identifier, self.disk_mounts)
        started_at, started = utc(), now()

        def run_arm():
            failure = None
            completed = None
            try:
                with monitor:
                    if arm == "dispat-fleet":
                        record = self.arms.fleet(output, identifier, cache, seed)
                    else:
                        output.mkdir()
                        record = self.arms.baseline(output, identifier, arm, cache, seed)
                ended, ended_at = now(), utc()
                if monitor.invalid:
                    raise RuntimeError("; ".join(dict.fromkeys(monitor.invalid)))
                reported_topology = record.get("cpuTopology")
                if reported_topology is not None:
                    require(all(self.topology.get(str(cpu)) == reported_topology.get(str(cpu))
                                for job in record["jobs"].values() for cpu in job["cpus"]),
                            "fleet topology differs from the host observation")
                record["cpuTopology"] = self.topology
                completed = validate_arm(record, output, self.projects, self.slots,
                                         (identifier, self.options.row, arm, cache), started, ended, primer)
                write_json(output / "arm.json", record)
            except (OSError, ValueError, TypeError, KeyError, RuntimeError, subprocess.SubprocessError) as error:
                ended, ended_at = now(), utc()
                failure = str(error)
            observed_disk = None if monitor.peak is None else monitor.peak - monitor.baseline
            return ended, ended_at, failure, completed, observed_disk

        try:
            ended, ended_at, failure, completed, observed_disk = bounded_attempt(
                run_arm, self.options.attempt_timeout_seconds, lambda: remove_attempt_containers(identifier))
        except RuntimeError as error:
            ended, ended_at = now(), utc()
            failure, completed = str(error), None
            observed_disk = partial_disk_usage(monitor.path)
        else:
            if failure is not None:
                try:
                    remove_attempt_containers(identifier)
                except (OSError, RuntimeError, subprocess.SubprocessError) as error:
                    failure += f"; attempt container cleanup failed: {error}"
        if failure is not None:
            (directory / "failure.txt").write_text(failure + "\n")
        sample = {
            "schema": "dispat-kde-sample/v1", **self.identity, "id": identifier, "row": self.options.row,
            "arm": arm, "cache": cache, "repetition": repetition, "startedAt": started_at, "endedAt": ended_at,
            "startedNs": started, "endedNs": ended, "buildsCompletedNs": completed,
            "exitStatus": int(failure is not None), "peakDiskBytes": observed_disk,
            "gateActivityPath": "gate-activity.jsonl", "armPath": "arm/arm.json" if failure is None else None,
        }
        write_json(directory / "sample.json", sample)
        reference = {key: sample[key] for key in ("id", "arm", "cache", "repetition", "exitStatus")}
        reference["samplePath"] = str((directory / "sample.json").relative_to(self.directory))
        print(f"{identifier}: {('passed' if failure is None else failure)}; envelope {(ended-started)/1e9:.3f}s", flush=True)
        return reference, directory

    def qualification_controls(self, serial_arm):
        started_at, started = utc(), now()
        run_id = f"qualification-controls-{uuid.uuid4().hex[:10]}"
        control_directory = self.directory / run_id
        control_directory.mkdir()
        monitor = Monitor(control_directory / "gate-activity.jsonl", run_id, self.disk_mounts)
        def run_controls():
            with monitor:
                outcomes = self.arms.controls(control_directory, serial_arm, run_id)
            require(not monitor.invalid, "qualification controls overlapped unrelated host activity")
            return outcomes

        try:
            outcomes = bounded_attempt(run_controls, self.options.attempt_timeout_seconds,
                                       lambda: remove_attempt_containers(run_id))
        except (OSError, ValueError, RuntimeError, subprocess.SubprocessError) as error:
            with (control_directory / "failure.txt").open("x") as diagnostic:
                diagnostic.write(str(error) + "\n")
                diagnostic.flush()
                os.fsync(diagnostic.fileno())
            raise
        result = {
            "row": self.options.row, **self.identity, "startedNs": started, "endedNs": now(),
            "startedAt": started_at, "endedAt": utc(), "archiveIntegrity": "passed", "cacheIsolation": "passed",
            "controls": outcomes, "gateActivityPath": f"{run_id}/gate-activity.jsonl",
        }
        write_json(self.directory / "qualification-controls.json", result)

    def qualify(self):
        require(not (self.directory / "collection.json").exists(), "cannot replace a measured campaign's qualification")
        started_at, started = utc(), now()
        refs = []
        for arm in ARMS:
            reference, directory = self.attempt("qualification", arm, "clean", 1)
            refs.append(reference)
            require(reference["exitStatus"] == 0, "arm qualification failed")
            if arm == "kde-serial":
                self.qualification_controls(directory / "arm")
        ended = now()
        write_json(self.directory / "qualification.json", {
            "schema": "dispat-kde-qualification/v1", **self.identity, "row": self.options.row,
            "startedNs": started, "endedNs": ended, "startedAt": started_at, "endedAt": utc(),
            "archiveIntegrity": "passed", "cacheIsolation": "passed",
            "consumerWitnessControls": {phase: "rejected" for phase in CONTROLS},
            "controlsPath": "qualification-controls.json", "samples": [ref["samplePath"] for ref in refs],
        })
        print(f"Qualification took {(ended-started)/60e9:.3f} minutes", flush=True)

    def measure(self):
        qualification = read_json(self.directory / "qualification.json")
        require(all(qualification[key] == value for key, value in self.identity.items()), "qualification inputs changed")
        require(qualification["row"] == self.options.row and
                qualification["consumerWitnessControls"] == {phase: "rejected" for phase in CONTROLS},
                "incomplete row qualification")
        path = self.directory / "collection.json"
        fixed = {"schema": "dispat-kde-collection/v1", "row": self.options.row,
                 "campaign": self.options.campaign, **self.identity, "qualificationPath": "qualification.json"}
        collection = read_json(path) if path.exists() else {**fixed, "attempts": []}
        require(all(collection[key] == value for key, value in fixed.items()), "collection inputs changed")
        accepted = set()
        completed = []
        for attempt in collection["attempts"]:
            sample = read_json(evidence(self.directory, attempt["samplePath"]))
            require(all(sample[key] == attempt[key] for key in ("id", "arm", "cache", "repetition", "exitStatus"))
                    and all(sample[key] == val for key, val in self.identity.items()), "attempt index changed")
            if attempt["exitStatus"] == 0:
                key = (attempt["arm"], attempt["cache"], attempt["repetition"])
                require(key not in accepted, "duplicate accepted measurement")
                accepted.add(key)
                completed.append(attempt)
        # A restart can follow an indexed success whose cleanup was interrupted.
        for attempt in completed:
            prune_sample(self.directory, attempt, self.projects)
        for repetition in range(1, CLEAN_REPETITIONS + 1):
            start = (repetition - 1) % len(ARMS)
            for arm in ARMS[start:] + ARMS[:start]:
                self.collect(collection, path, accepted, arm, "clean", repetition)
        seed = self.directory / "warm-seed"
        if not seed.exists():
            reference, directory = self.attempt("primer", "kde-serial", "warm", 1, primer=True)
            require(reference["exitStatus"] == 0, "warm cache primer failed")
            temporary = seed.with_name(f".warm-seed-{uuid.uuid4().hex}")
            temporary.mkdir()
            for project in self.projects:
                shutil.copytree(directory / "arm" / "jobs" / project / "ccache", temporary / project)
            write_json(temporary / "primer.json", reference)
            temporary.rename(seed)
        for arm in ARMS:
            self.collect(collection, path, accepted, arm, "warm", 1, seed)

    def collect(self, collection, path, accepted, arm, cache, repetition, seed=None):
        if (arm, cache, repetition) in accepted:
            return
        reference, _ = self.attempt("sample", arm, cache, repetition, seed)
        collection["attempts"].append(reference)
        write_json(path, collection)
        require(reference["exitStatus"] == 0, "measurement refused; inspect the preserved attempt before retrying")
        prune_sample(self.directory, reference, self.projects)
        accepted.add((arm, cache, repetition))


def partial_disk_usage(path):
    if not path.is_file():
        return None
    samples = []
    with path.open() as stream:
        for line in stream:
            try:
                samples.append(json.loads(line)["filesystemAllocatedBytes"])
            except (json.JSONDecodeError, KeyError):
                # The deadline can interrupt the last gate-observation write.
                continue
    return max(samples) - samples[0] if samples else None


def positive_seconds(value):
    try:
        seconds = float(value)
    except ValueError as error:
        raise argparse.ArgumentTypeError("attempt timeout must be a positive finite number") from error
    if not math.isfinite(seconds) or seconds <= 0:
        raise argparse.ArgumentTypeError("attempt timeout must be a positive finite number")
    return seconds


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("phase", choices=("qualify", "measure"))
    parser.add_argument("--row", choices=ROWS, required=True)
    parser.add_argument("--campaign", required=True)
    for name in ("root", "checkout", "dispat", "public-inputs"):
        parser.add_argument(f"--{name}", type=lambda value: Path(value).resolve(), required=True)
    parser.add_argument("--image", required=True)
    parser.add_argument("--attempt-timeout-seconds", required=True, type=positive_seconds,
                        help="maximum wall seconds for one attempt, including setup and cleanup inside the arm")
    options = parser.parse_args()
    require(platform.system() == "Linux" and platform.machine() == "x86_64", "measure on the approved linux/amd64 host")
    require(ID_PATTERN.fullmatch(options.campaign), "invalid campaign identifier")
    root_stat = options.root.stat()
    require(root_stat.st_uid == os.getuid() and stat.S_IMODE(root_stat.st_mode) == 0o700,
            "the host operator must own the private 0700 campaign root")
    os.umask(0o077)
    # This lock coordinates K2 commands only. The lead owns the gate schedule.
    with (options.root / "measurement.lock").open("a") as lock:
        fcntl.flock(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
        campaign = Campaign(options)
        getattr(campaign, options.phase)()


def interrupted(*_):
    raise KeyboardInterrupt


if __name__ == "__main__":
    signal.signal(signal.SIGTERM, interrupted)
    try:
        main()
    except (OSError, ValueError, KeyError, RuntimeError, subprocess.SubprocessError) as error:
        raise SystemExit(str(error)) from error
