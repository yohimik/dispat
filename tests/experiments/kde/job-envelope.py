#!/usr/bin/env python3
"""Measure the job while its Linux container cgroup is still alive."""

import argparse
import json
import os
import resource
import subprocess
import time
from pathlib import Path


JOB = Path("/job")
TOOLS = Path("/kde-input")
CGROUP = Path("/sys/fs/cgroup")
KIB = 1024
NS_PER_MICROSECOND = 1000


def counter(filename, mounts):
    paths = {}
    for line in Path("/proc/self/cgroup").read_text().splitlines():
        _, controllers, path = line.split(":", 2)
        paths.update((controller, path.lstrip("/")) for controller in controllers.split(","))
    for controller, mount in mounts:
        if controller not in paths:
            continue
        root = CGROUP / mount
        for directory in (root / paths[controller], root):
            value = directory / filename
            if value.is_file():
                return value
    raise RuntimeError(f"missing cgroup counter {filename}")


def counters():
    if (CGROUP / "cgroup.controllers").exists():
        unified = [("", "")]
        cpu = counter("cpu.stat", unified)
        peak = counter("memory.peak", unified)
        limit = counter("memory.max", unified)

        def usage():
            fields = dict(line.split() for line in cpu.read_text().splitlines())
            return int(fields["usage_usec"]) * NS_PER_MICROSECOND
    else:
        cpu = counter("cpuacct.usage", [("cpuacct", name) for name in ("cpuacct", "cpu,cpuacct", "cpuacct,cpu")])
        peak = counter("memory.max_usage_in_bytes", [("memory", "memory")])
        limit = counter("memory.limit_in_bytes", [("memory", "memory")])

        def usage():
            return int(cpu.read_text())
    return usage, peak, int(limit.read_text())


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("project")
    parser.add_argument("cache", choices=("clean", "warm"))
    parser.add_argument("--prepare-provider", action="store_true")
    options = parser.parse_args()
    usage, peak, memory_bytes = counters()
    cpus = sorted(os.sched_getaffinity(0))
    cpu_before = usage()
    started = time.monotonic_ns()
    code = subprocess.call([str(TOOLS / "job.sh"), options.project, options.cache])
    build_job_ended = time.monotonic_ns()
    if code == 0 and options.prepare_provider:
        code = subprocess.call(["python3", str(TOOLS / "prepare-provider.py"), str(JOB), str(JOB / "provider")])
    ended = time.monotonic_ns()
    result = {
        "project": options.project, "startedNs": started, "buildJobEndedNs": build_job_ended,
        "endedNs": ended, "cpuNs": usage() - cpu_before, "peakMemoryBytes": int(peak.read_text()),
        "peakRssBytes": resource.getrusage(resource.RUSAGE_CHILDREN).ru_maxrss * KIB,
        "cpus": cpus, "memoryBytes": memory_bytes, "exitStatus": code,
    }
    (JOB / "envelope.json").write_text(json.dumps(result, sort_keys=True) + "\n")
    return code if code >= 0 else 128 - code


if __name__ == "__main__":
    raise SystemExit(main())
