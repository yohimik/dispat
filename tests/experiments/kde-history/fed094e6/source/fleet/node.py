"""Record effective container limits before giving control to the fleet entrypoint."""

import json
import os
from pathlib import Path
import socket
import sys
import time


def effective_limits():
    cgroup = Path("/sys/fs/cgroup")
    return {
        "affinity": sorted(os.sched_getaffinity(0)),
        "effectiveCpuset": (cgroup / "cpuset.cpus.effective").read_text().strip(),
        "memoryBytes": int((cgroup / "memory.max").read_text()),
        "swapBytes": int((cgroup / "memory.swap.max").read_text()),
        "interfaces": sorted(name for _, name in socket.if_nameindex()),
        "timeNamespace": Path("/proc/self/ns/time").readlink().as_posix(),
        "observedNs": time.monotonic_ns(),
    }


def cpu_set(value):
    cpus = set()
    for item in value.split(","):
        first, *end = item.split("-")
        cpus.update(range(int(first), int(end[0] if end else first) + 1))
    return sorted(cpus)


def main():
    limits = effective_limits()
    if (limits["affinity"] != cpu_set(os.environ["KDE_EXPECT_CPUSET"])
            or cpu_set(limits["effectiveCpuset"]) != limits["affinity"]
            or limits["memoryBytes"] != int(os.environ["KDE_EXPECT_MEMORY"])
            or limits["swapBytes"] != 0 or limits["interfaces"] != ["lo"]
            or limits["timeNamespace"] != os.environ["KDE_EXPECT_TIME_NAMESPACE"]):
        raise RuntimeError(f"unexpected effective node isolation: {limits}")
    pending = Path("/job/.node-proof.json.tmp")
    pending.write_text(json.dumps(limits, indent=2) + "\n")
    pending.replace("/job/node-proof.json")
    os.execvp(sys.argv[1], sys.argv[1:])


if __name__ == "__main__":
    main()
