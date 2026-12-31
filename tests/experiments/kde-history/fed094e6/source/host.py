"""Placement and monitoring for the KDE comparison."""

import datetime as dt
import hashlib
import json
import os
import subprocess
import threading
import time
from pathlib import Path

JOB_CPUS = 8
MEMORY_BYTES = 16 * 1024 ** 3
POLL_SECONDS = 1
TRANSFER_CHUNK = 1024 * 1024
GATE_JOBS = Path("/srv/gates/sched/run")
CPU_ROLES = ("KDE_PROVIDER_CPUS", "KDE_CONSUMER_A_CPUS", "KDE_CONSUMER_B_CPUS", "KDE_COORDINATOR_CPUS")


def now():
    return time.monotonic_ns()


def utc():
    return dt.datetime.now(dt.timezone.utc).isoformat(timespec="milliseconds").replace("+00:00", "Z")


def command(*args):
    return subprocess.check_output(args, text=True).strip()


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def read_json(path):
    return json.loads(path.read_text())


def write_json(path, value):
    temporary = path.with_suffix(".tmp")
    temporary.write_text(json.dumps(value, sort_keys=True, indent=2) + "\n")
    temporary.replace(path)


def digest(path):
    checksum = hashlib.sha256()
    with path.open("rb") as source:
        for chunk in iter(lambda: source.read(TRANSFER_CHUNK), b""):
            checksum.update(chunk)
    return checksum.hexdigest()


def evidence(directory, relative):
    require(isinstance(relative, str), "missing evidence path")
    parts = Path(relative)
    require(not parts.is_absolute() and parts.parts and ".." not in parts.parts, "invalid evidence path")
    current = directory
    for part in parts.parts:
        current /= part
        require(not current.is_symlink(), "evidence path traverses a symlink")
    require(current.is_file(), f"missing evidence {relative}")
    return current


def placement(lscpu_output, available):
    cores = {}
    seen = set()
    for line in lscpu_output.splitlines():
        if line.startswith("#"):
            continue
        cpu_text, core, socket, online = line.split(",")
        if online.upper() != "Y":
            continue
        require(core.isdecimal() and socket.isdecimal(), "host does not expose socket and core identity")
        cpu = int(cpu_text)
        require(cpu not in seen, "duplicate CPU identity in host topology")
        seen.add(cpu)
        cores.setdefault(f"{socket}:{core}", []).append(cpu)
    groups = sorted((sorted(group) for group in cores.values() if set(group) <= available), key=min)
    slots = [[] for _ in CPU_ROLES]
    for group in groups:
        slot = next((slot for slot in slots if len(slot) + len(group) <= JOB_CPUS), None)
        if slot is not None:
            slot.extend(group)
    require(all(len(slot) == JOB_CPUS for slot in slots), "host lacks four sibling-disjoint eight-vCPU slots")
    topology = {str(cpu): core for core, group in cores.items() for cpu in group}
    require(len({len({topology[str(cpu)] for cpu in slot}) for slot in slots}) == 1,
            "host slots expose unequal physical core counts")
    return [sorted(slot) for slot in slots], topology


def cpu_string(slot):
    return ",".join(map(str, slot))


def gate_activity(run_id):
    gates = []
    for entry in GATE_JOBS.iterdir():
        try:
            pid = int(entry.read_text().split()[3])
            require(pid > 0, "invalid gate process ID")
            os.kill(pid, 0)
            gates.append(entry.name)
        except (FileNotFoundError, ProcessLookupError):
            pass
        except (PermissionError, ValueError, IndexError):
            gates.append(entry.name)
    units = command("systemctl", "list-units", "--no-legend", "--plain", "--state=active", "gates-j*", "gates-ops-*")
    gates.extend(line.split()[0] for line in units.splitlines())
    rows = command("docker", "ps", "--format", '{{.Names}} {{.Label "kde.run"}}').splitlines()
    unrelated = [line.split()[0] for line in rows if line.partition(" ")[2] != run_id]
    return {"atNs": now(), "gateJobs": sorted(gates), "unrelatedContainers": sorted(unrelated)}


def occupied_bytes(mounts):
    total = 0
    for mount in mounts:
        stats = os.statvfs(mount)
        total += (stats.f_blocks - stats.f_bfree) * stats.f_frsize
    return total


class Monitor:
    def __init__(self, path, run_id, mounts):
        self.path = path
        self.run_id = run_id
        self.mounts = mounts
        self.stop = threading.Event()
        self.invalid = []
        self.baseline = None
        self.peak = None

    def sample(self):
        try:
            activity = gate_activity(self.run_id)
            used = occupied_bytes(self.mounts)
            if self.baseline is None:
                self.baseline = used
                self.peak = used
            self.peak = max(self.peak, used)
            with self.path.open("a") as stream:
                stream.write(json.dumps({**activity, "filesystemAllocatedBytes": used}) + "\n")
            if activity["gateJobs"] or activity["unrelatedContainers"]:
                self.invalid.append("overlapping gate or unrelated Docker activity")
        except (OSError, RuntimeError, subprocess.SubprocessError) as error:
            self.invalid.append(f"independent activity check failed ({type(error).__name__})")

    def watch(self):
        while not self.stop.wait(POLL_SECONDS):
            self.sample()

    def __enter__(self):
        self.sample()
        if self.invalid:
            raise RuntimeError(self.invalid[0])
        self.worker = threading.Thread(target=self.watch)
        self.worker.start()
        return self

    def __exit__(self, *_):
        self.stop.set()
        self.worker.join()
        self.sample()
