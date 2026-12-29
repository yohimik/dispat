"""Refuse ambiguous or incomplete raw measurement evidence."""

import re

from host import JOB_CPUS, MEMORY_BYTES, evidence, read_json, require

SHA256 = re.compile(r"^[0-9a-f]{64}$")


def natural(number, minimum=0):
    return type(number) is int and number >= minimum


def interval(record, started, ended, first="startedNs", last="endedNs"):
    left, right = record[first], record[last]
    require(natural(left) and natural(right) and started <= left <= right <= ended,
            f"missing or out-of-bounds {first}/{last}")
    return left, right


def observed_slot(job, arm, project_index, slots):
    if arm == "dispat-fleet":
        roles = ("first-node", "worker-a", "worker-b")
        node = job["nodeRole"]
        require(node in (roles[1:] if project_index else roles[:1]), "incorrect fleet node role")
        return slots[roles.index(node)]
    require(job["nodeRole"] == "local", "incorrect baseline node role")
    return slots[project_index]


def check_result(result, project, cache, primer):
    require(result["project"] == project and result["cache"] == cache and result["buildJobs"] == JOB_CPUS,
            f"wrong job result for {project}")
    test_counts = result["testCounts"]
    require(set(test_counts) == {"passed", "failed", "skipped"} and all(map(natural, test_counts.values())),
            f"missing test counts for {project}")
    require((result["testStatus"] == "passed" and test_counts["failed"] == 0) or
            (project == "kdevelop" and result["testStatus"] == "allowed-failure" and test_counts["failed"] > 0),
            f"unaccepted test outcome for {project}")
    hits = result["ccacheHits"]
    require(natural(hits) and (hits == 0 if cache == "clean" else hits >= int(not primer)),
            f"cache evidence invalid for {project}")


def check_witness(witness, result, job, project, manifest):
    require(job["witnessPassed"] is True and result["witnessPassed"] is True and witness["consumer"] == project
            and witness["providerManifestSha256"] == manifest and witness["installedManifestSha256"] == manifest
            and SHA256.fullmatch(witness["servedArchiveSha256"])
            and all(witness[key] == "passed" for key in ("configure", "compileHeader", "linkLibrary", "runtimeLibrary"))
            and witness["runtimeMethod"] in ("test", "post-test-probe"), f"provider witness did not pass for {project}")


def check_phases(phases, consumers, arm, started, ended):
    categories = set()
    transfers = {project: [] for project in consumers}
    verified = set()
    for phase in phases:
        interval(phase, started, ended)
        category = phase["category"]
        require(category in ("planning", "coordination", "transfer", "verification", "archive"), "unknown phase category")
        categories.add(category)
        if category == "transfer":
            count = phase["wireBytes"]
            require(natural(count), "transfer bytes unmeasured")
            transfers[phase["project"]].append(count)
        if category == "verification":
            verified.add(phase["project"])
    require({"coordination", "transfer", "verification"} <= categories, "missing measured phase evidence")
    require(arm != "dispat-fleet" or "planning" in categories, "fleet planning evidence missing")
    require(set(consumers) == verified, "missing consumer verification interval")
    require(all(amounts and (sum(amounts) == 0 if arm == "kde-serial" else sum(amounts) > 0)
                for amounts in transfers.values()), "per-dependant transferred bytes do not match the arm")


def validate_arm(record, directory, projects, slots, identity, started, ended, primer):
    identifier, row, arm, cache = identity
    require((record["id"], record["row"], record["arm"], record["cache"]) == identity,
            f"arm evidence does not match the {identifier} attempt")
    require(record["egressDenied"] is True and record["privateInputCopies"] is True,
            "arm lacks egress or private copies evidence")
    manifest = record["providerManifestSha256"]
    require(natural(record["providerPayloadBytes"], 1) and SHA256.fullmatch(manifest),
            "provider payload and manifest were not verified")
    require(set(record["jobs"]) == set(projects), "arm did not run all three projects")
    jobs = record["jobs"]
    compiles = {}
    build_ends = []
    for index, project in enumerate(projects):
        job = jobs[project]
        slot = observed_slot(job, arm, index, slots)
        require(job["role"] == ("provider" if index == 0 else "dependant") and job["cpus"] == slot
                and job["requestedCpus"] == slot and job["memoryBytes"] == MEMORY_BYTES and job["buildJobs"] == JOB_CPUS,
                f"incorrect observed job resources for {project}")
        require(all(natural(job[key], 1) for key in ("cpuNs", "peakMemoryBytes", "peakRssBytes", "stockPeakRssBytes")),
                f"missing actual CPU, RSS or cgroup peak for {project}")
        require(job["egressDenied"] is True and job["privateInputCopies"] is True, f"missing isolation for {project}")
        job_start, job_end = interval(job, started, ended)
        result = read_json(evidence(directory, job["resultPath"]))
        check_result(result, project, cache, primer)
        build_start, build_end = interval(result, job_start, job_end, "buildStartedNs", "buildEndedNs")
        compiles[project] = interval(result, build_start, build_end, "compileStartedNs", "compileEndedNs")
        if index:
            require(jobs[projects[0]]["endedNs"] <= build_start, f"{project} started before provider finished")
            witness = read_json(evidence(directory, job["witnessPath"]))
            check_witness(witness, result, job, project, manifest)
            build_ends.append(build_end)
    first, second = (compiles[project] for project in projects[1:])
    overlap = min(first[1], second[1]) - max(first[0], second[0])
    require(overlap <= 0 if arm == "kde-serial" else overlap > 0, "actual compiler overlap disagrees with the arm")
    require(not (set(jobs[projects[1]]["cpus"]) & set(jobs[projects[2]]["cpus"])), "dependants shared CPUs")
    check_phases(record["spans"], projects[1:], arm, started, ended)
    return max(build_ends)
