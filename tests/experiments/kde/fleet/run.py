#!/usr/bin/env python3
"""Host entry point for one K2 dispat sample. Run only on the approved Linux host."""

import argparse
from dataclasses import dataclass
import hashlib
import json
import os
from pathlib import Path
import platform
import re
import signal
import subprocess
import sys
import time

from node import cpu_set

FLEET = Path(__file__).resolve().parent
FLEET_HOME = Path("/job/fleet-home")
MEMORY = 16 * 1024**3
CPU_VARS = ("KDE_PROVIDER_CPUS", "KDE_CONSUMER_A_CPUS", "KDE_CONSUMER_B_CPUS",
            "KDE_COORDINATOR_CPUS")
CPU_DEFAULTS = ("0-7", "8-15", "16-23", "24-31")
PLACEMENT = "one host, separate pinned cores per worker"
DOCKER = ["docker", "--host", "unix:///var/run/docker.sock"]
IMAGE = (
    "invent-registry.kde.org/sysadmin/ci-images/suse-qt612@sha256:"
    "f6e8d50bcebbf8bc0a60ad7e7518aa0010beb873213ef1bf5d4e0c88556ed336"
)
PROJECTS = {
    "small": ("libkdegames", "kmines", "kfourinline"),
    "large": ("ktexteditor", "kate", "kdevelop"),
}
DISPAT_SHA256 = "f0d208e1e42fbc4ee82afcc1c94f04aefb27f96cdfbf2ee03bbab7b1e6d556b6"
ORIGIN = "https://127.0.0.1:8443"


@dataclass(frozen=True)
class Node:
    name: str
    cpus: str
    work: Path

    @property
    def role(self):
        return "provider" if self.name == "provider" else "consumer"


def docker(*args, timeout=45):
    return subprocess.run(
        [*DOCKER, *args], check=True, text=True, stdout=subprocess.PIPE, timeout=timeout
    ).stdout.strip()


def require(condition, message):
    if not condition:
        raise RuntimeError(message)


def host_cpu_proof(allocations):
    require(platform.system() == "Linux" and platform.machine() == "x86_64",
            "K2 requires the approved Linux amd64 host")
    online = cpu_set(Path("/sys/devices/system/cpu/online").read_text().strip())
    require(set(range(32)) <= set(online), "CPUs 0–31 must be online")
    evidence = {}
    core_ids = {}
    assigned = [cpu for allocation in allocations for cpu in cpu_set(allocation)]
    require(len(assigned) == 32 and set(assigned) == set(range(32))
            and all(len(cpu_set(allocation)) == 8 for allocation in allocations),
            "K2 requires four disjoint allocations of eight CPUs covering IDs 0–31")
    for allocation in allocations:
        allocated = set(cpu_set(allocation))
        evidence[allocation] = {}
        for cpu in sorted(allocated):
            topology = Path(f"/sys/devices/system/cpu/cpu{cpu}/topology")
            siblings = cpu_set((topology / "thread_siblings_list").read_text().strip())
            require(cpu in siblings and set(siblings) <= allocated,
                    f"CPU {cpu} has a physical-core sibling across allocation boundaries")
            core_ids[str(cpu)] = ":".join(
                (topology / key).read_text().strip()
                for key in ("physical_package_id", "core_id")
            )
            evidence[allocation][str(cpu)] = siblings
    slot_cores = [{core_ids[str(cpu)] for cpu in cpu_set(allocation)}
                  for allocation in allocations]
    require(sum(map(len, slot_cores)) == len(set.union(*slot_cores)),
            "host core identities overlap allocations")
    return {"threadSiblings": evidence, "cpuTopology": core_ids}


def bind(source, destination, *, readonly):
    require(not any(char in str(source) for char in ",\r\n"),
            f"unsupported Docker mount source: {source}")
    return ("type=bind,source=" + str(source) + ",target=" + destination
            + (",readonly" if readonly else ""))


def limits(node):
    return [
        "--network", "none", "--ipc", "private", "--cgroupns", "private",
        "--cpuset-cpus", node.cpus, "--memory", str(MEMORY),
        "--memory-swap", str(MEMORY), "--security-opt", "no-new-privileges",
        "--env", "PYTHON_CPU_COUNT=8", "--env", "CMAKE_BUILD_PARALLEL_LEVEL=8",
        "--env", "KDE_EXPECT_CPUSET=" + node.cpus,
        "--env", "KDE_EXPECT_MEMORY=" + str(MEMORY),
        "--env", "KDE_EXPECT_TIME_NAMESPACE=" + os.readlink("/proc/self/ns/time"),
        "--env", "DISPAT_UPDATE_CHECK=false",
        *(arg for key in ("HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY",
                           "http_proxy", "https_proxy", "all_proxy", "no_proxy")
          for arg in ("--env", key + "=")),
    ]


def mounts_for(args, node, shared):
    mounts = {
        "/inputs": (args.inputs, True), "/kde-input": (args.tools, True),
        "/kde-driver": (args.tools.parent, True), "/kde-fleet": (FLEET, True),
        "/usr/local/bin/dispat": (args.dispat, True),
        "/fleet": (shared, False), "/job": (node.work, False),
    }
    if args.cache == "warm":
        mounts["/warm-seed"] = (args.seed, True)
    return mounts


def node_mounts(args, node, shared):
    return [arg for dest, (src, ro) in mounts_for(args, node, shared).items()
            for arg in ("--mount", bind(src, dest, readonly=ro))]


def verify_container(container, node, args, shared):
    info, = json.loads(docker("container", "inspect", container))
    setup = info["HostConfig"]
    require(setup["NetworkMode"] == "none" and not setup["PortBindings"]
            and not setup["Privileged"] and setup["PidMode"] == ""
            and setup["IpcMode"] == "private" and setup["CgroupnsMode"] == "private",
            f"{node.name} has unsafe Docker isolation")
    require(cpu_set(setup["CpusetCpus"]) == cpu_set(node.cpus)
            and setup["Memory"] == setup["MemorySwap"] == MEMORY,
            f"{node.name} Docker resource allocation differs from K2 approval")
    expected = {dest: (src, not ro) for dest, (src, ro) in mounts_for(args, node, shared).items()}
    require(info["Config"]["Labels"].get("kde.run") == args.run_id,
            f"{node.name}: Docker attempt label differs from the requested run")
    require(info["Config"]["User"] == f"{os.getuid()}:{os.getgid()}",
            f"{node.name}: Docker user differs from the host output owner")
    mounted = {mount["Destination"]: (Path(mount["Source"]), mount["RW"])
               for mount in info["Mounts"]}
    require(mounted == expected, f"{node.name} has unexpected Docker mounts")
    return {
        "id": info["Id"], "image": info["Image"], "user": info["Config"]["User"],
        "runLabel": info["Config"]["Labels"]["kde.run"],
        "networkMode": setup["NetworkMode"], "pidMode": setup["PidMode"],
        "ipcMode": setup["IpcMode"], "cgroupnsMode": setup["CgroupnsMode"],
        "requestedCpuset": setup["CpusetCpus"], "memoryBytes": setup["Memory"],
        "memoryAndSwapBytes": setup["MemorySwap"], "mounts": info["Mounts"],
    }


def verify_image():
    image, = json.loads(docker("image", "inspect", IMAGE))
    require(image["Os"] == "linux" and image["Architecture"] == "amd64"
            and IMAGE in image["RepoDigests"],
            "exact approved linux/amd64 image must already be loaded locally")


def state(container):
    return json.loads(docker("container", "inspect", "--format", "{{json .State}}", container))


def wait_until(predicate, deadline, message):
    while time.monotonic() < deadline:
        value = predicate()
        if value is not None:
            return value
        time.sleep(.2)
    raise TimeoutError(message)


def worker_invoked(container, directory):
    require(state(container)["Running"], f"worker {container} stopped during startup")
    return True if (directory / "worker-invoked").is_file() else None


def await_orchestrator(containers, deadline):
    observers = {}
    try:
        for node, identifier in containers.items():
            observers[node] = subprocess.Popen(
                [*DOCKER, "container", "wait", identifier], text=True, stdout=subprocess.PIPE,
            )

        def finished():
            provider = observers["provider"]
            if provider.poll() is not None:
                require(provider.returncode == 0, "orchestrator wait failed")
                return state(containers["provider"])
            for node in ("worker-a", "worker-b"):
                require(observers[node].poll() is None, f"{node} stopped during the run")
            return None

        return wait_until(finished, deadline, "dispat orchestration timed out")
    finally:
        for observer in observers.values():
            if observer.poll() is None:
                observer.kill()
            observer.communicate(timeout=5)


def lock_name(row):
    return f"lock-{row}.json"


def paths(args):
    require(all(path.is_absolute() for path in (args.inputs, args.tools, args.dispat, args.out)),
            "inputs, tools, dispat and out must be absolute")
    args.inputs = args.inputs.resolve(strict=True)
    args.tools = args.tools.resolve(strict=True)
    args.dispat = args.dispat.resolve(strict=True)
    args.out = args.out.resolve()
    evidence = args.out
    require(not evidence.exists() or (evidence.is_dir() and not any(evidence.iterdir())),
            "sample output must be new or empty")
    readonly_roots = [args.inputs, args.tools.parent, FLEET]
    if args.cache == "warm":
        seed = Path(os.environ.get("KDE_WARM_SEED", ""))
        require(seed.is_absolute(), "measured warm run requires absolute KDE_WARM_SEED")
        args.seed = seed.resolve(strict=True)
        for project in PROJECTS[args.row]:
            cache = args.seed / project
            require(cache.is_dir() and not cache.is_symlink() and any(cache.iterdir()),
                    f"missing primed cache for {project}")
        readonly_roots.append(args.seed)
    for readonly in readonly_roots:
        require(not evidence.is_relative_to(readonly) and not readonly.is_relative_to(evidence),
                "read-only inputs and mutable evidence paths must not overlap")
    require((args.inputs / lock_name(args.row)).is_file() and (args.tools / "job.sh").is_file(),
            "missing frozen input lock or stock job wrapper")
    require(os.environ.get("KDE_RUN_ID", args.run_id) == args.run_id,
            "outer run identity differs from --run-id")
    require(args.dispat.is_file() and os.access(args.dispat, os.X_OK),
            "dispat must be the pinned executable")
    digest = hashlib.sha256()
    with args.dispat.open("rb") as binary:
        for chunk in iter(lambda: binary.read(1024 * 1024), b""):
            digest.update(chunk)
    require(digest.hexdigest() == DISPAT_SHA256,
            "dispat executable SHA-256 does not match the approved rc.22 binary")
    require((args.tools.parent / "job-envelope.py").is_file(), "missing host job envelope")
    return evidence


def write_json(path, value):
    tmp = path.with_suffix(".tmp")
    with tmp.open("x") as output:
        json.dump(value, output, indent=2)
        output.write("\n")
    tmp.replace(path)


def cleanup(containers, nodes):
    errors = []
    for node in reversed(nodes):
        container = containers.get(node.name)
        if container is None:
            continue
        try:
            if state(container)["Running"]:
                docker("container", "stop", "--time", "8", container)
        except (OSError, subprocess.SubprocessError, ValueError) as error:
            errors.append(f"{node.name} stop: {error}")
        try:
            status = state(container)
            write_json(node.work / "container-exit.json", status)
            require(not status["OOMKilled"], f"{node.name} exceeded its memory limit")
            with (node.work / "container.log").open("xb") as log:
                subprocess.run([*DOCKER, "container", "logs", container], check=True,
                               stdout=log, stderr=subprocess.STDOUT, timeout=90)
        except (RuntimeError, OSError, subprocess.SubprocessError, ValueError) as error:
            errors.append(f"{node.name} evidence: {error}")
        try:
            docker("container", "rm", "--force", container)
        except (OSError, subprocess.SubprocessError) as error:
            errors.append(f"{node.name} removal: {error}")
    if errors:
        raise RuntimeError("cleanup or exit evidence failed: " + "; ".join(errors))


def read_json(path):
    require(path.is_file() and path.resolve() == path, f"missing or redirected evidence: {path}")
    return json.loads(path.read_text())


def integer(value, label, minimum=0):
    require(type(value) is int and value >= minimum, f"invalid {label}: {value!r}")
    return value


def interval(started, ended, label, lower, upper):
    started = integer(started, label + " start", lower)
    ended = integer(ended, label + " end", started + 1)
    require(ended <= upper, f"{label} falls outside its enclosing interval")
    return started, ended


def read_job(args, node, bounds):
    evidence = read_json(node.work / "fleet-job.json")
    result_path = node.work / "result.json"
    result = read_json(result_path)
    resources_path = node.work / "envelope.json"
    resources = read_json(resources_path)
    proof_path = node.work / "node-proof.json"
    proof = read_json(proof_path)
    require(evidence["node"] == node.name and evidence["role"] == node.role
            and evidence["project"] == result["project"] and evidence["exitCode"] == 0
            and result["cache"] == args.cache,
            f"{node.name}: placement or result does not match this successful run")
    require(proof["affinity"] == cpu_set(node.cpus) == cpu_set(proof["effectiveCpuset"])
            and proof["memoryBytes"] == MEMORY and proof["swapBytes"] == 0
            and proof["interfaces"] == ["lo"]
            and proof["timeNamespace"] == os.readlink("/proc/self/ns/time"),
            f"{node.name}: inconsistent runtime resource proof")
    task_start, task_end = interval(evidence["startedNs"], evidence["endedNs"],
                                    node.name + " fleet task", *bounds)
    started, ended = interval(resources["startedNs"], resources["endedNs"],
                              node.name + " job envelope", task_start, task_end)
    build_started, build_ended = interval(
        result["buildStartedNs"], result["buildEndedNs"], node.name + " build", started, ended
    )
    compile_started, compile_ended = interval(
        result["compileStartedNs"], result["compileEndedNs"], node.name + " CMake compile",
        build_started, build_ended,
    )
    require(result["buildJobs"] == 8 and proof["observedNs"] <= task_start
            and resources["project"] == result["project"] and resources["exitStatus"] == 0
            and resources["cpus"] == proof["affinity"] and resources["memoryBytes"] == MEMORY
            and build_ended <= resources["buildJobEndedNs"] <= ended,
            f"{node.name}: invalid stock envelope, build parallelism or timing proof")
    job = {
        "role": "provider" if node.role == "provider" else "dependant",
        "nodeRole": "first-node" if node.role == "provider" else node.name,
        "cpus": proof["affinity"],
        "requestedCpus": cpu_set(node.cpus),
        "memoryBytes": proof["memoryBytes"],
        "startedNs": started,
        "endedNs": ended,
        "buildStartedNs": build_started,
        "buildEndedNs": build_ended,
        "compileStartedNs": compile_started,
        "compileEndedNs": compile_ended,
        "cpuNs": integer(resources["cpuNs"], "job cgroup CPU time", 1),
        "peakMemoryBytes": integer(resources["peakMemoryBytes"], "job cgroup peak memory", 1),
        "peakRssBytes": integer(resources["peakRssBytes"], "job envelope process peak RSS", 1),
        "stockPeakRssBytes": integer(result["peakRssBytes"], "stock builder process peak RSS", 1),
        "buildJobs": 8,
        "resultPath": str(result_path.relative_to(args.out)),
        "resourceEvidencePath": str(resources_path.relative_to(args.out)),
        "placementProofPath": str(proof_path.relative_to(args.out)),
        "egressDenied": True,
        "privateInputCopies": True,
    }
    if node.role == "consumer":
        require(result["witnessPath"] == "witness.json" and result["witnessPassed"] is True,
                f"{node.name}: required consumer witness did not pass")
        witness_path = node.work / "witness.json"
        witness = read_json(witness_path)
        require(witness["consumer"] == result["project"]
                and witness["providerManifestSha256"] == evidence["providerManifestSha256"]
                and witness["installedManifestSha256"] == evidence["providerManifestSha256"]
                and re.fullmatch(r"[0-9a-f]{64}", witness["servedArchiveSha256"])
                and all(witness[key] == "passed" for key in
                        ("configure", "compileHeader", "linkLibrary", "runtimeLibrary"))
                and witness["runtimeMethod"] in ("test", "post-test-probe"),
                f"{node.name}: incomplete or mismatched consumed-library witness")
        job.update(witnessPath=str(witness_path.relative_to(args.out)), witnessPassed=True)
    return result["project"], job, evidence["providerManifestSha256"]


def log_event(path, message, package=None):
    require(path.is_file() and path.resolve() == path, f"missing or redirected event log: {path}")
    matches = []
    with path.open() as stream:
        for line in stream:
            record = json.loads(line)
            event = record["event"]
            if event.get("message") == message and (package is None or event.get("package") == package):
                matches.append(record["observedNs"])
    require(len(matches) == 1, f"{path.name}: expected exactly one {message!r} event")
    return matches[0]


def add_phase_evidence(nodes, jobs, spans, bounds, unavailable):
    provider = nodes[0]
    provider_project = next(project for project, job in jobs.items() if job["role"] == "provider")
    try:
        invocation = read_json(provider.work / "orchestrator-invocation.json")
        require(invocation["exitCode"] == 0, "orchestrator CLI reported failure")
        plan_ready = log_event(provider.work / "orchestrator-observations.jsonl", "release plan ready")
        plan_start, plan_end = interval(invocation["startedNs"], plan_ready, "release planning", *bounds)
        provider_task = read_json(provider.work / "fleet-job.json")
        coordination_start, coordination_end = interval(
            plan_end, provider_task["startedNs"], "pre-build orchestration", *bounds
        )
        interval(plan_end, invocation["endedNs"], "remaining CLI invocation", *bounds)
        spans.extend([
            {
                "category": "planning", "operation": "release-cli-to-plan-ready",
                "startedNs": plan_start, "endedNs": plan_end,
            }, {
                "category": "coordination", "operation": "plan-ready-to-provider-start",
                "startedNs": coordination_start, "endedNs": coordination_end,
            },
        ])
    except (RuntimeError, OSError, ValueError, KeyError, TypeError) as error:
        unavailable["planningAndCoordination"] = str(error)

    for node in nodes[1:]:
        project = next(project for project, job in jobs.items() if job["nodeRole"] == node.name)
        try:
            from packtrace import measure_transfer

            transfer = measure_transfer(node.work, provider.work / "kde-provider.json")
            receipt = log_event(node.work / "worker-observations.jsonl",
                                "inputs installed", provider_project)
            fetch_start, fetch_end = interval(
                transfer["startedNs"], transfer["endedNs"], project + " carrier transfer", *bounds
            )
            _, verified = interval(fetch_end, receipt, project + " input verification envelope",
                                   *bounds)
            require(verified <= jobs[project]["buildStartedNs"],
                    f"{project}: installed-input receipt was observed after the build started")
            spans.extend([
                {
                    "category": "transfer", "operation": "git-received-provider-carrier-pack",
                    "project": project, "startedNs": fetch_start, "endedNs": fetch_end,
                    "wireBytes": integer(transfer["wireBytes"], project + " carrier bytes", 1),
                }, {
                    "category": "verification", "operation": "carrier-end-to-native-input-install",
                    "project": project, "startedNs": fetch_end, "endedNs": verified,
                },
            ])
            write_json(node.work / "host-artifact-transfer.json", transfer)
        except (RuntimeError, OSError, ImportError, ValueError, KeyError, TypeError,
                subprocess.SubprocessError) as error:
            unavailable[f"{project}.transferAndVerification"] = str(error)


def require_compile_overlap(first, second):
    # Each compile interval is already validated inside its stock build interval.
    require(max(first["compileStartedNs"], second["compileStartedNs"])
            < min(first["compileEndedNs"], second["compileEndedNs"]),
            "the two dependant CMake compile intervals did not overlap")


def read_evidence(args, nodes, started, ended):
    jobs = {}
    spans = []
    manifest = None
    for node in nodes:
        project, job, digest = read_job(args, node, (started, ended))
        require(project not in jobs, f"duplicate fleet project: {project}")
        if node.role == "provider":
            manifest = digest
        require(isinstance(digest, str) and re.fullmatch(r"[0-9a-f]{64}", digest)
                and digest == manifest, f"{project}: provider manifest differs")
        jobs[project] = job
        log = node.work / "fleet-spans.jsonl"
        require(log.is_file() and log.resolve() == log, f"{node.name}: missing phase evidence")
        for line in log.read_text().splitlines():
            span = json.loads(line)
            require(span.get("project", project) == project,
                    f"{node.name}: span attributed to wrong project")
            interval(span["startedNs"], span["endedNs"], span["operation"], started, ended)
    provider, first, second = PROJECTS[args.row]
    require(set(jobs) == {provider, first, second} and jobs[provider]["role"] == "provider",
            "fleet did not build the expected provider and both expected dependants")
    require(all(jobs[provider]["endedNs"] <= jobs[project]["startedNs"] for project in (first, second)),
            "a dependant started before provider completion")
    require_compile_overlap(jobs[first], jobs[second])
    relay = read_json(nodes[0].work / "relay.json")
    require(relay["role"] == "orchestrator" and relay["exitCode"] == 0
            and set(relay["workers"]) == {"worker-a", "worker-b"},
            "orchestrator relay did not account for both workers")
    for node in nodes[1:]:
        worker = relay["workers"][node.name]
        exit_state = read_json(node.work / "container-exit.json")
        worker_relay = read_json(node.work / "relay.json")
        require(exit_state["ExitCode"] in (0, 143) and not exit_state["Error"]
                and worker_relay["role"] == node.name and "error" not in worker_relay
                and worker_relay["exitCode"] == exit_state["ExitCode"],
                f"{node.name}: worker did not stop cleanly")
        require(worker["connections"] > 0 and not worker["failures"]
                and worker["toWorkerBytes"] > 0 and worker["toOrchestratorBytes"] > 0,
                f"{node.name}: relay transport evidence is incomplete")
        interval(worker["startedNs"], worker["endedNs"], node.name + " control relay", started, ended)
    provider_result = read_json(nodes[0].work / "result.json")
    unavailable = {}
    add_phase_evidence(nodes, jobs, spans, (started, ended), unavailable)
    return {
        "id": args.run_id, "row": args.row, "arm": "dispat-fleet", "cache": args.cache,
        "placement": PLACEMENT, "egressDenied": True, "privateInputCopies": True,
        "startedNs": started, "endedNs": ended,
        "providerManifestSha256": manifest,
        "providerPayloadBytes": integer(provider_result["providerPayloadBytes"],
                                       "provider logical file bytes", 1),
        "topologyPath": "host-topology.json",
        "cpuTopology": read_json(args.out / "host-topology.json")["cpuTopology"],
        "orchestratorRelayPath": "provider/relay.json",
        "jobs": jobs, "spans": spans, "unavailable": unavailable,
    }


def setup_node_work(node):
    node.work.mkdir()
    (node.work / FLEET_HOME.name).mkdir()


def run(args):
    evidence = paths(args)
    allocations = tuple(os.environ.get(key, default) for key, default in zip(CPU_VARS, CPU_DEFAULTS))
    require(os.environ.get("KDE_JOB_CPUS", "8") == "8"
            and os.environ.get("KDE_JOB_MEMORY_BYTES", str(MEMORY)) == str(MEMORY),
            "outer driver job sizing differs from approved K2 limits")
    topology = host_cpu_proof(allocations)
    coordinator = cpu_set(allocations[-1])
    os.sched_setaffinity(0, coordinator)
    require(sorted(os.sched_getaffinity(0)) == coordinator,
            "host driver did not receive its entire coordinator CPU allocation")
    verify_image()
    started = time.monotonic_ns()
    deadline = time.monotonic() + args.timeout
    evidence.mkdir(parents=True, exist_ok=True)
    nodes = [
        Node(name, cpus, evidence / name)
        for name, cpus in zip(("provider", "worker-a", "worker-b"), allocations[:3], strict=True)
    ]
    shared = evidence / "fleet"
    subprocess.run(
        [sys.executable, FLEET / "fleet.py", "prepare", shared, args.row, args.cache,
         "--input-lock", args.inputs / lock_name(args.row)],
        check=True, timeout=120,
    )
    write_json(evidence / "host-topology.json", topology)
    containers = {}
    try:
        for node in nodes:
            setup_node_work(node)
            command = ["worker", node.name] if node.role == "consumer" else ["orchestrator", ORIGIN]
            container = docker(
                "container", "create", "--pull", "never", "--name", f"k2-{args.run_id}-{node.name}",
                "--hostname", node.name, "--user", f"{os.getuid()}:{os.getgid()}",
                "--label", "kde.run=" + args.run_id,
                "--env", f"HOME={FLEET_HOME}", "--env", "PYTHONDONTWRITEBYTECODE=1",
                "--env", "KDE_INPUT_LOCK=/inputs/" + lock_name(args.row),
                *limits(node), *node_mounts(args, node, shared),
                "--env", "KDE_DISPAT=/usr/local/bin/dispat",
                "--env", "KDE_RUN_ID=" + args.run_id,
                *(("--env", "KDE_WARM_SEED=/warm-seed") if args.cache == "warm" else ()),
                "--entrypoint", "/usr/bin/python3", IMAGE,
                "/kde-fleet/node.py", "python3", "/kde-fleet/relay.py",
                "orchestrator" if node.role == "provider" else node.name,
                "--", "python3", "/kde-fleet/fleet.py", *command,
            )
            containers[node.name] = container
            info = verify_container(container, node, args, shared)
            write_json(node.work / "container-inspect.json", info)
        for node in nodes[1:]:
            docker("container", "start", containers[node.name])
        for node in nodes[1:]:
            wait_until(lambda: worker_invoked(containers[node.name], node.work),
                       min(deadline, time.monotonic() + 60), f"{node.name} startup timed out")
        docker("container", "start", containers["provider"])
        result = await_orchestrator(containers, deadline)
        ended = time.monotonic_ns()
        require(result["ExitCode"] == 0 and not result["OOMKilled"] and not result["Error"],
                f"orchestrator failed: {result}")
    finally:
        cleanup(containers, nodes)
    sample = read_evidence(args, nodes, started, ended)
    write_json(args.out / "arm.json", sample)
    require(not sample["unavailable"], "required arm observations unavailable; see arm.json")


def cli():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--row", required=True, choices=PROJECTS)
    parser.add_argument("--inputs", required=True, type=Path)
    parser.add_argument("--out", required=True, type=Path)
    parser.add_argument("--image", required=True, choices=[IMAGE])
    parser.add_argument("--dispat", required=True, type=Path)
    parser.add_argument("--tools", required=True, type=Path)
    parser.add_argument("--cache", required=True, choices=["clean", "warm"])
    parser.add_argument("--run-id", required=True)
    parser.add_argument("--timeout", default=43200, type=int, help="wall timeout in seconds")
    args = parser.parse_args()
    if not re.fullmatch(r"[a-zA-Z0-9][a-zA-Z0-9_-]{0,62}", args.run_id) or args.timeout <= 0:
        parser.error("invalid run ID or timeout")
    signal.signal(signal.SIGTERM, lambda _sig, _frame: signal.raise_signal(signal.SIGINT))
    try:
        run(args)
    except (RuntimeError, OSError, subprocess.SubprocessError, ValueError, KeyError) as error:
        parser.exit(1, f"K2 dispat arm refused: {error}\n")


if __name__ == "__main__":
    cli()
