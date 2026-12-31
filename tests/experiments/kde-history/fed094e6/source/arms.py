"""Launch isolated KDE baseline jobs and invoke the compilation fleet."""

import json
import os
import shutil
import subprocess
from concurrent.futures import ThreadPoolExecutor

from host import CPU_ROLES, JOB_CPUS, MEMORY_BYTES, TRANSFER_CHUNK
from host import command, cpu_string, digest, now, read_json, require, write_json

ARCHIVE_FILES = ("archive.tar", "kde-provider.json")
CONTROLS = ("missing", "tampered", "shadowed")
ENVELOPE_FIELDS = ("startedNs", "endedNs", "cpuNs", "peakMemoryBytes", "peakRssBytes", "cpus", "memoryBytes")
BUILD_FIELDS = ("buildJobs", "buildStartedNs", "buildEndedNs", "compileStartedNs", "compileEndedNs")


def span(category, operation, started, ended, **fields):
    return {"category": category, "operation": operation, "startedNs": started, "endedNs": ended, **fields}


def copy_payload(source, target):
    count = 0
    with source.open("rb") as reader, target.open("xb") as writer:
        for chunk in iter(lambda: reader.read(TRANSFER_CHUNK), b""):
            count += writer.write(chunk)
        writer.flush()
        os.fsync(writer.fileno())
    require(count == source.stat().st_size and count == target.stat().st_size, "incomplete archive copy")
    return count


class Arms:
    def __init__(self, options, slots, projects):
        self.options = options
        self.tools = options.checkout / "tests/experiments/kde"
        self.inputs = options.root / "inputs"
        self.slots = slots
        self.projects = projects

    def docker_job(self, job, slot, run_id, argv, local_provider=None):
        prefix = ["docker", "create", "--pull=never", "--init", "--network", "none",
                  "--user", f"{os.getuid()}:{os.getgid()}", "--label", f"kde.run={run_id}",
                  "--cpuset-cpus", cpu_string(slot), "--memory", str(MEMORY_BYTES),
                  "--memory-swap", str(MEMORY_BYTES), "-e", f"PYTHON_CPU_COUNT={JOB_CPUS}",
                  "-e", "HOME=/job/builder-home", "-v", f"{self.inputs}:/inputs:ro",
                  "-v", f"{self.tools / 'input'}:/kde-input:ro", "-v", f"{self.tools}:/kde-driver:ro",
                  "-v", f"{job}:/job:rw"]
        if local_provider is not None:
            (job / "provider").mkdir()
            prefix.extend(["-v", f"{local_provider}:/job/provider:ro"])
        started = now()
        container = command(*prefix, "--entrypoint", argv[0], self.options.image, *argv[1:])
        try:
            inspection = json.loads(command("docker", "inspect", container))[0]
            settings = inspection["HostConfig"]
            require(settings.get("Init") is True, "container has no PID 1 init to reap orphans")
            require(settings["NetworkMode"] == "none" and settings["Memory"] == MEMORY_BYTES
                    and settings["MemorySwap"] == MEMORY_BYTES and settings["CpusetCpus"] == cpu_string(slot)
                    and settings["PidMode"] in ("", "private"),
                    "container has mismatched isolation or resource settings")
            write_json(job / "container.json", {
                "id": container, "init": settings["Init"], "networkMode": settings["NetworkMode"], "memoryBytes": settings["Memory"],
                "memorySwapBytes": settings["MemorySwap"], "cpuset": settings["CpusetCpus"], "pidMode": settings["PidMode"],
            })
            with (job / "container.log").open("w") as log:
                subprocess.run(["docker", "start", "-a", container], stdout=log, stderr=subprocess.STDOUT, check=False)
            state = json.loads(command("docker", "inspect", "--format", "{{json .State}}", container))
            require(state["Status"] == "exited" and not state["OOMKilled"] and not state["Error"],
                    "container did not complete normally")
            return started, state["ExitCode"]
        finally:
            subprocess.run(["docker", "rm", "-f", container], stdout=subprocess.DEVNULL, check=True)

    def baseline_job(self, output, project, slot, cache, run_id, seed, provider=False, local_provider=None):
        job = output / "jobs" / project
        job.mkdir(parents=True, exist_ok=True)
        if seed is not None:
            shutil.copytree(seed / project, job / "ccache")
        extra = ["--prepare-provider"] if provider else []
        started, code = self.docker_job(job, slot, run_id,
            ["python3", "/kde-driver/job-envelope.py", project, cache, *extra], local_provider)
        require(code == 0, f"{project} failed in its baseline container (exit {code})")
        envelope = read_json(job / "envelope.json")
        result = read_json(job / "result.json")
        require(envelope["exitStatus"] == 0 and envelope["cpus"] == slot and envelope["memoryBytes"] == MEMORY_BYTES,
                f"{project} observed different container limits or failed to finish")
        base = job.relative_to(output)
        row = {
            **{key: envelope[key] for key in ENVELOPE_FIELDS},
            **{key: result[key] for key in BUILD_FIELDS},
            "role": "provider" if provider else "dependant", "nodeRole": "local", "requestedCpus": slot,
            "stockPeakRssBytes": result["peakRssBytes"], "resultPath": str(base / "result.json"),
            "egressDenied": True, "privateInputCopies": True,
        }
        if not provider:
            row.update(witnessPath=str(base / result["witnessPath"]), witnessPassed=result["witnessPassed"])
        phases = [span("coordination", "container-startup", started, envelope["startedNs"], project=project)]
        if provider:
            phases.append(span("archive", "prepare-provider-archive", envelope["buildJobEndedNs"],
                               envelope["endedNs"], project=project))
        return row, phases

    def baseline(self, output, run_id, arm, cache, seed):
        provider, *dependants = self.projects
        provider_job, phases = self.baseline_job(output, provider, self.slots[0], cache, run_id, seed, True)
        provider_root = output / "jobs" / provider
        supply = provider_root / "provider"
        started = now()
        hashes = {name: digest(supply / name) for name in ARCHIVE_FILES}
        phases.append(span("archive", "provider-archive-checksum", started, now(), project=provider))

        def run_dependant(index, project):
            target = supply
            job_phases = []
            started = now()
            copied = 0
            if arm == "kde-parallel":
                target = output / "jobs" / project / "provider"
                target.mkdir(parents=True)
                for name in ARCHIVE_FILES:
                    copied += copy_payload(supply / name, target / name)
            job_phases.append(span("transfer", "local-reuse" if target == supply else "archive-copy",
                                   started, now(), project=project, wireBytes=copied))
            started = now()
            require(all(digest(target / name) == hashes[name] for name in ARCHIVE_FILES),
                    f"{project} provider handoff verification failed")
            job_phases.append(span("verification", "archive-verification", started, now(), project=project))
            local_provider = supply if target == supply else None
            row, lifecycle = self.baseline_job(output, project, self.slots[index + 1], cache, run_id, seed,
                                               local_provider=local_provider)
            witness = read_json(output / row["witnessPath"])
            require(witness["servedArchiveSha256"] == hashes["archive.tar"],
                    f"{project} did not use the measured provider archive")
            return project, row, job_phases + lifecycle

        jobs = {provider: provider_job}
        if arm == "kde-parallel":
            with ThreadPoolExecutor(max_workers=len(dependants)) as workers:
                results = list(workers.map(lambda item: run_dependant(*item), enumerate(dependants)))
        else:
            results = [run_dependant(index, project) for index, project in enumerate(dependants)]
        for project, row, observations in results:
            jobs[project] = row
            phases.extend(observations)
        return {
            "id": run_id, "row": self.options.row, "arm": arm, "cache": cache,
            "providerPayloadBytes": read_json(provider_root / "result.json")["providerPayloadBytes"],
            "providerManifestSha256": hashes["kde-provider.json"], "jobs": jobs, "spans": phases,
            "egressDenied": True, "privateInputCopies": True,
        }

    def fleet(self, output, run_id, cache, seed):
        env = {**os.environ, **dict(zip(CPU_ROLES, map(cpu_string, self.slots))),
               "KDE_JOB_CPUS": str(JOB_CPUS), "KDE_JOB_MEMORY_BYTES": str(MEMORY_BYTES), "KDE_RUN_ID": run_id}
        env.pop("KDE_WARM_SEED", None)
        if seed is not None:
            env["KDE_WARM_SEED"] = str(seed)
        with (output.parent / "fleet.log").open("w") as log:
            subprocess.run(["python3", str(self.tools / "fleet" / "run.py"), "--row", self.options.row,
                            "--inputs", str(self.inputs), "--out", str(output), "--image", self.options.image,
                            "--dispat", str(self.options.dispat), "--tools", str(self.tools / "input"),
                            "--cache", cache, "--run-id", run_id], cwd=self.options.checkout, env=env,
                           stdout=log, stderr=subprocess.STDOUT, check=True)
        return read_json(output / "arm.json")

    def controls(self, directory, serial_arm, run_id):
        provider = serial_arm / "jobs" / self.projects[0] / "provider"
        controls = {}
        for phase in CONTROLS:
            controls[phase] = {}
            for index, project in enumerate(self.projects[1:]):
                job = directory / phase / project
                supply = job / "provider"
                supply.mkdir(parents=True)
                for name in ARCHIVE_FILES:
                    copy_payload(provider / name, supply / name)
                shutil.copyfile(serial_arm / "jobs" / project / "witness.json", job / "control-reference.json")
                _, code = self.docker_job(job, self.slots[index + 1], run_id,
                                          ["/kde-input/job.sh", project, "clean", phase])
                result = read_json(job / "control.json")
                require(code == 3 and result["consumer"] == project and result["control"] == phase
                        and result["rejected"] is True and result["reason"], f"unproved {project} {phase} control")
                controls[phase][project] = {"status": "rejected", "exitStatus": code, "diagnostic": result["reason"],
                                           "evidencePath": str((job / "control.json").relative_to(directory.parent))}
        return controls
