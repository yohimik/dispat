#!/usr/bin/env python3
"""Project approved KDE host measurements into the release record and lock."""

import argparse
import datetime
import hashlib
import json
from pathlib import Path, PurePosixPath
import re
import tempfile

ROWS = {"small": ("libkdegames", "kmines", "kfourinline"),
        "large": ("ktexteditor", "kate", "kdevelop")}
ARMS = ("kde-serial", "kde-parallel", "dispat-fleet")
MEMORY = 16 * 1024**3
NS_PER_MS = 1_000_000

# Independently audited small campaign z0-20261230T190957Z.
PUBLISH_SMALL_PROJECTION = "65f4375ab163b4706a47eaea689b5dac8c5454123ff2bebce99c28e96b6e0b6a"
PUBLISH_SMALL_RECEIPT = "d98190971f4048d84818b4ad5eb70e0a78953e77c8a7b1f55433a0fbe2c7d7ce"
PUBLISH_SMALL_LOCK = "12e0fe6f0268299b415fbe266c1e3cae3c50470d25921cf8dba8be6e9db86210"
PUBLISH_SMALL_RESOLUTION = "cfb8cfa6e713d2aabc35339170a1a375ab0afb3544d433f04b5a58aa37e838ba"
PUBLISH_SMALL_HARNESS = "fed094e6e41186d99b73244daec2ac1a1633c9e7"
PUBLISH_SMALL_DISPAT = "72f5a05d5a4174d5e7635d4102552dceeba279aa"


def check(condition, message):
    if not condition:
        raise ValueError(message)


def evidence_path(root, relative):
    parts = PurePosixPath(relative).parts
    check(parts and not PurePosixPath(relative).is_absolute()
          and all(part not in (".", "..") for part in parts), "invalid evidence path")
    file = root
    for part in parts:
        file /= part
        check(not file.is_symlink(), "symbolic link in evidence path")
    check(file.is_file(), "missing evidence file")
    return file


def read_json(root, relative):
    return json.loads(evidence_path(root, relative).read_text(encoding="utf-8"), object_pairs_hook=unique_object)


def unique_object(items):
    result = dict(items)
    check(len(items) == len(result), "duplicate evidence field")
    return result


def canonical(value):
    return (json.dumps(value, ensure_ascii=False, separators=(",", ":"), allow_nan=False) + "\n").encode()


def integer(value):
    check(type(value) is int and 0 <= value <= (1 << 53) - 1, "invalid measurement integer")
    return value


def digest(value, length=64):
    check(isinstance(value, str) and re.fullmatch(f"[0-9a-f]{{{length}}}", value),
          "invalid evidence digest")
    return value


def utc(value):
    check(re.fullmatch(r"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d{3})?Z", value),
          "invalid evidence UTC timestamp")
    return datetime.datetime.fromisoformat(value.replace("Z", "+00:00"))


def interval(record, begin="startedNs", end="endedNs", bounds=None):
    pair = (integer(record[begin]), integer(record[end]))
    check(pair[0] <= pair[1], "reversed evidence interval")
    if bounds:
        check(bounds[0] <= pair[0] <= pair[1] <= bounds[1], "interval outside its parent")
    return pair


def overlaps(left, right):
    return max(left[0], right[0]) < min(left[1], right[1])


def union_ms(spans):
    written = 0
    limit = 0
    for start, end in sorted(spans):
        written += max(0, end - max(start, limit))
        limit = max(limit, end)
    return written // NS_PER_MS


def project_job(root, project, raw, role, node_role, cpus, bounds, cache):
    check(raw["role"] == role and raw["nodeRole"] == node_role, "wrong assigned job role")
    check(raw["requestedCpus"] == cpus and raw["cpus"] == cpus
          and integer(raw["memoryBytes"]) == MEMORY and integer(raw["buildJobs"]) == 8,
          "job does not match the approved CPU and memory allocation")
    check(raw["egressDenied"] is True and raw["privateInputCopies"] is True, "job lacks isolation evidence")
    wall = interval(raw, bounds=bounds)
    result = read_json(root, raw["resultPath"])
    build = interval(result, "buildStartedNs", "buildEndedNs", wall)
    compile_window = interval(result, "compileStartedNs", "compileEndedNs", build)
    check(result["cache"] == cache and integer(result["buildJobs"]) == 8, "job result resource or cache mismatch")
    if role == "dependant":
        check(result["witnessPassed"] is True and result["witnessPath"] == "witness.json",
              "job result lacks a positive witness")
    check(result["project"] == project and set(result["testCounts"]) == {"passed", "failed", "skipped"},
          "job result does not match its project and test counts")
    tests = {key: integer(value) for key, value in result["testCounts"].items()}
    status = result["testStatus"]
    check(status == "passed" and tests["failed"] == 0 or
          project == "kdevelop" and status == "allowed-failure" and tests["failed"] > 0,
          "unsupported test result")
    cache_hits = integer(result["ccacheHits"])
    check(cache_hits == 0 if cache == "clean" else cache_hits > 0,
          "compiler cache evidence disagrees with clean or warm mode")
    memory = integer(raw["peakMemoryBytes"])
    rss = integer(result["peakRssBytes"])
    check(integer(raw["peakRssBytes"]) > 0 and integer(raw["stockPeakRssBytes"]) == rss and interval(raw, "buildStartedNs", "buildEndedNs", wall) == build,
          "host summary has no RSS observation or a different build interval")
    check(0 < rss <= MEMORY and 0 < memory <= MEMORY, "invalid RSS or cgroup memory observation")
    relative = lambda value: (value - bounds[0]) // NS_PER_MS
    return {
        "project": project, "role": role, "nodeRole": node_role, "cores": cpus,
        "buildJobs": 8, "memoryLimitBytes": MEMORY,
        "startedMs": relative(wall[0]), "endedMs": relative(wall[1]),
        "buildStartedMs": relative(build[0]), "buildEndedMs": relative(build[1]),
        "compileStartedMs": relative(compile_window[0]), "compileEndedMs": relative(compile_window[1]),
        "cpuMs": integer(raw["cpuNs"]) // NS_PER_MS, "peakRssBytes": rss,
        "peakCgroupMemoryBytes": memory,
        "testCounts": tests, "testStatus": status, "cacheHits": cache_hits,
    }


def witness(root, consumer, job, manifest):
    result = read_json(root, job["witnessPath"])
    checks = ("configure", "compileHeader", "linkLibrary", "runtimeLibrary")
    check(job["witnessPassed"] is True and result["consumer"] == consumer
          and all(result[key] == "passed" for key in checks)
          and result["providerManifestSha256"] == result["installedManifestSha256"] == manifest
          and result["runtimeMethod"] in ("test", "post-test-probe"), "consumer witness failed")
    digest(result["servedArchiveSha256"])
    return {key: result[key] for key in ("consumer", "providerManifestSha256", "servedArchiveSha256",
                                        "installedManifestSha256", *checks, "runtimeMethod")}



def serial_comparison_wall_ms(wall_ms, first, second):
    first_end = integer(first["buildEndedMs"])
    second_start = integer(second["buildStartedMs"])
    check(first_end <= second_start <= wall_ms, "serial dependant builders are out of order or overlap")
    return wall_ms - (second_start - first_end)


def project_sample(root, attempt, allocation=None):
    check(attempt["exitStatus"] == 0, "failed attempt supplied as a measured sample")
    for key in ("id", "row", "arm", "cache", "repetition"):
        check(attempt[key] is not None, "incomplete attempt identity")
    check(re.fullmatch(r"[a-zA-Z0-9_-]+", attempt["id"]), "invalid attempt id")
    utc_start, utc_end = utc(attempt["startedAt"]), utc(attempt["endedAt"])
    check(utc_start <= utc_end, "reversed sample UTC timestamps")
    outer = interval(attempt)
    check(attempt["schema"] == "dispat-kde-sample/v1", "unknown sample schema")
    arm_file = evidence_path(root, attempt["armPath"])
    arm = read_json(root, attempt["armPath"])
    arm_root = arm_file.parent
    check(all(arm[key] == attempt[key] for key in ("id", "row", "arm", "cache")),
          "arm identity differs from attempt")
    check(arm["egressDenied"] is True and arm["privateInputCopies"] is True,
          "arm lacks isolation evidence")
    topology = arm["cpuTopology"]
    projects = ROWS[attempt["row"]]
    check(set(arm["jobs"]) == set(projects), "wrong arm project set")
    roles = ["local"] * 3
    allocations = list(range(3))
    if attempt["arm"] == "dispat-fleet":
        roles = [arm["jobs"][name]["nodeRole"] for name in projects]
        expected = ["first-node", "worker-a", "worker-b"]
        check(roles[0] == expected[0] and sorted(roles[1:]) == expected[1:],
              "dependants must use distinct fleet workers")
        allocations = [expected.index(role) for role in roles]
    jobs = []
    for index, (project, role, slot) in enumerate(zip(projects, roles, allocations)):
        cpus = arm["jobs"][project]["cpus"]
        check(isinstance(cpus, list) and len(cpus) == 8
              and [integer(cpu) for cpu in cpus] == sorted(set(cpus)), "invalid effective CPU set")
        if allocation is not None:
            if slot in allocation:
                check(allocation[slot] == cpus, "effective CPU sets differ across arms or rows")
            else:
                allocation[slot] = cpus
        jobs.append(project_job(arm_root, project, arm["jobs"][project],
                                "provider" if index == 0 else "dependant", role, cpus, outer, attempt["cache"]))
    check(all(isinstance(topology[str(cpu)], str) and topology[str(cpu)]
              for job in jobs for cpu in job["cores"]), "missing effective physical core topology")
    sets = [{topology[str(cpu)] for cpu in job["cores"]} for job in jobs]
    check(len({len(group) for group in sets}) == 1
          and len(set.union(*sets)) == sum(map(len, sets)), "jobs have unequal or shared physical cores")
    check(len(set(cpu for job in jobs for cpu in job["cores"])) == 24, "jobs share effective vCPUs")
    raw = [arm["jobs"][project] for project in projects]
    provider, left, right = (interval(job, bounds=outer) for job in raw)
    check(provider[1] <= min(job["buildStartedNs"] for job in raw[1:]),
          "dependant build starts before provider finishes")
    check(integer(attempt["buildsCompletedNs"]) == max(job["buildEndedNs"] for job in raw[1:]),
          "reported completion differs from the later dependant build end")
    left_build, right_build = (interval(read_json(arm_root, job["resultPath"]), "compileStartedNs", "compileEndedNs") for job in raw[1:])
    check(overlaps(left_build, right_build) == (attempt["arm"] != "kde-serial"),
          "actual build overlap disagrees with the arm")
    if attempt["arm"] == "kde-serial":
        check(left[1] <= right[0], "serial jobs overlap or are out of order")
    provider_result = read_json(arm_root, raw[0]["resultPath"])
    logical_bytes = integer(arm["providerPayloadBytes"])
    check(logical_bytes > 0 and integer(provider_result["providerPayloadBytes"]) == logical_bytes,
          "arm logical bytes differ from measured provider output")
    manifest = digest(arm["providerManifestSha256"])
    witnesses = [witness(arm_root, consumer, arm["jobs"][consumer], manifest) for consumer in projects[1:]]

    planning, transfer = [], []
    counters = {consumer: 0 for consumer in projects[1:]}
    observed, verified = set(), set()
    planning_categories = set()
    for span in arm["spans"]:
        category = span["category"]
        measured = interval(span, bounds=outer)
        if category in ("planning", "coordination"):
            planning.append(measured)
            planning_categories.add(category)
        elif category in ("archive", "verification") and span.get("project") == projects[0]:
            check(span["operation"] in ("prepare-provider-archive", "provider-archive-checksum")
                  and "wireBytes" not in span, "invalid provider archive evidence")
            transfer.append(measured)
        elif category in ("transfer", "verification"):
            consumer = span["project"]
            check(consumer in counters, "transfer is not for a dependant")
            if category == "transfer":
                observed.add(consumer)
                counters[consumer] += integer(span["wireBytes"])
            else:
                check("wireBytes" not in span, "verification must not claim transfer bytes")
                verified.add(consumer)
            transfer.append(measured)
        else:
            raise ValueError("unrecognized measured phase")
    check("coordination" in planning_categories
          and ("planning" in planning_categories or attempt["arm"] != "dispat-fleet")
          and observed == verified == set(projects[1:]),
          "required measured phases are missing")
    check(all(value == 0 for value in counters.values()) if attempt["arm"] == "kde-serial"
          else all(value > 0 for value in counters.values()), "wire count disagrees with the arm")
    sample = {
        "id": attempt["id"], "arm": attempt["arm"], "cache": attempt["cache"],
        "repetition": integer(attempt["repetition"]),
        "wallMs": max(job["buildEndedMs"] for job in jobs[1:]),
        "envelopeMs": (outer[1] - outer[0]) // NS_PER_MS,
        "planningAndCoordinationMs": union_ms(planning), "transferAndVerificationMs": union_ms(transfer),
        "logicalArtifactBytes": logical_bytes, "consumerTransferBytes": counters,
        "peakDiskBytes": integer(attempt["peakDiskBytes"]), "egressDenied": True, "privateInputCopies": True,
        "jobs": jobs, "providerManifestSha256": manifest, "witnesses": witnesses,
    }
    if attempt["arm"] == "kde-serial":
        sample["adjustedSerialWallMs"] = serial_comparison_wall_ms(sample["wallMs"], jobs[1], jobs[2])
    return sample


def validate_gate_activity(root, attempt, bounds):
    file = evidence_path(root, attempt["gateActivityPath"])
    previous = None
    allocations = []
    with file.open(encoding="utf-8") as stream:
        for line in stream:
            sample = json.loads(line, object_pairs_hook=unique_object)
            stamp = integer(sample["atNs"])
            check(bounds[0] <= stamp <= bounds[1] and (previous is None or previous < stamp),
                  "invalid gate monitoring timestamp")
            previous = stamp
            check(sample["gateJobs"] == [] and sample["unrelatedContainers"] == [],
                  "measurement shared the host with a gate or another container")
            allocations.append(integer(sample["filesystemAllocatedBytes"]))
    check(allocations and integer(attempt["peakDiskBytes"]) == max(allocations) - allocations[0],
          "missing gate monitoring or understated observed disk peak")


def qualify(root, row, path, input_digest):
    raw = read_json(root, path)
    check(raw["schema"] == "dispat-kde-qualification/v1" and raw["row"] == row
          and raw["inputsSha256"] == input_digest, "qualification input differs")
    check(utc(raw["startedAt"]) <= utc(raw["endedAt"]), "reversed qualification timestamps")
    evidence = read_json(root, raw["controlsPath"])
    control_root = evidence_path(root, raw["controlsPath"]).parent
    check(evidence["row"] == row and evidence["inputsSha256"] == input_digest
          and evidence["archiveIntegrity"] == evidence["cacheIsolation"] == "passed",
          "raw qualification controls disagree with the approved inputs")
    check(utc(evidence["startedAt"]) <= utc(raw["endedAt"]), "raw controls start after qualification")
    interval(evidence, bounds=interval(raw))
    check(set(evidence["controls"]) == set(raw["consumerWitnessControls"]), "wrong qualification control set")
    for control, outcomes in evidence["controls"].items():
        check(set(outcomes) == set(ROWS[row][1:]), "control missing a dependant")
        for consumer, outcome in outcomes.items():
            check(outcome["status"] == "rejected" and type(outcome["exitStatus"]) is int
                  and outcome["exitStatus"] == 3 and isinstance(outcome["diagnostic"], str)
                  and bool(outcome["diagnostic"].strip()),
                  "witness negative control lacks observed rejection")
            observed = read_json(control_root, outcome["evidencePath"])
            check(observed["consumer"] == consumer and observed["control"] == control
                  and observed["rejected"] is True and observed["reason"] == outcome["diagnostic"],
                  "raw witness control disagrees with its reported rejection")
    check(raw["samples"], "missing qualification samples")
    for sample in raw["samples"]:
        attempt = read_json(root, sample)
        check(attempt["schema"] == "dispat-kde-sample/v1" and attempt["row"] == row
              and attempt["inputsSha256"] == input_digest and attempt["exitStatus"] == 0,
              "qualification attempt does not match its row and inputs")
        interval(attempt, bounds=interval(raw))
    check(raw["archiveIntegrity"] == raw["cacheIsolation"] == "passed", "row qualification failed")
    controls = {"missing": "rejected", "tampered": "rejected", "shadowed": "rejected"}
    check(raw["consumerWitnessControls"] == controls, "witness negative controls incomplete")
    start, end = interval(raw)
    return {"archiveIntegrity": "passed", "cacheIsolation": "passed",
            "consumerWitnessControls": controls, "elapsedMs": (end - start) // NS_PER_MS}


def project_campaign(root, collection_paths, locks, small_only=False):
    canonical_lock = locks["small" if small_only else "large"]
    campaign_digest = hashlib.sha256(canonical_lock).hexdigest()
    selected = ("small",) if small_only else tuple(ROWS)
    check(len(collection_paths) == len(selected), "one collection is required per selected row")
    expected = {(arm, "clean", i) for arm in ARMS for i in range(1, 6)}
    expected.update((arm, "warm", 1) for arm in ARMS)
    seen_ids = set()
    windows, dates, rows = [], [], []
    identity = None
    allocation = {}
    for row, relative in zip(selected, collection_paths):
        input_digest = hashlib.sha256(locks[row]).hexdigest()
        archive_digest = digest(json.loads(locks[row])["archiveResolutionSha256"])
        collection = read_json(root, relative)
        collection_root = evidence_path(root, relative).parent
        check(collection["schema"] == "dispat-kde-collection/v1" and collection["row"] == row
              and collection["inputsSha256"] == input_digest, "collection identity or inputs differ")
        current = (digest(collection["harnessCommit"], 40), digest(collection["dispatCommit"], 40))
        identity = identity or current
        check(current == identity, "collections use different harness or dispat commits")
        samples = []
        for listed in collection["attempts"]:
            check(listed["id"] not in seen_ids, "duplicate attempt identity")
            seen_ids.add(listed["id"])
            if listed["exitStatus"] != 0:
                continue
            attempt = read_json(collection_root, listed["samplePath"])
            check(all(attempt[key] == listed[key] for key in ("id", "arm", "cache", "repetition", "exitStatus"))
                  and attempt["row"] == row and attempt["inputsSha256"] == input_digest
                  and (attempt["harnessCommit"], attempt["dispatCommit"]) == identity,
                  "collection and sample identities disagree")
            sample_root = evidence_path(collection_root, listed["samplePath"]).parent
            window = interval(attempt)
            validate_gate_activity(sample_root, attempt, window)
            check(all(not overlaps(window, other) for other in windows), "campaign attempts overlapped on the host")
            windows.append(window)
            dates.extend((attempt["startedAt"], attempt["endedAt"]))
            samples.append(project_sample(sample_root, attempt, allocation))
        actual = {(sample["arm"], sample["cache"], sample["repetition"]) for sample in samples}
        check(len(samples) == len(expected) and actual == expected, "measured sample grid is incomplete")
        projects = ROWS[row]
        rows.append({
            "id": row, "provider": projects[0], "dependants": list(projects[1:]),
            "inputsSha256": input_digest, "archiveResolutionSha256": archive_digest,
            "qualification": qualify(collection_root, row, collection["qualificationPath"], input_digest),
            "samples": samples,
        })
    return {
        "schema": "dispat-kde-experiment/v1", "campaign": "kde-stable-linux",
        "placement": "one host, separate pinned cores per worker",
        "startedAt": min(dates, key=utc), "endedAt": max(dates, key=utc),
        "harnessCommit": identity[0], "dispatCommit": identity[1],
        "inputsSha256": campaign_digest, "rows": rows,
    }


def read_lock(root, path):
    lock = read_json(root, path)
    check(lock["schema"] == "dispat-kde-input-lock/v1", "wrong public input lock schema")
    data = evidence_path(root, path).read_bytes()
    check(data == canonical(lock), "public input lock is not canonical")
    return lock, data


def validate_small_projection(small, small_bytes, combined):
    names = set(ROWS["small"])
    filtered = []
    for archive in combined["archives"]:
        projects = [name for name in archive["projects"] if name in names]
        if projects:
            filtered.append({**archive, "projects": projects})
    derived = {**combined, "archiveResolutionSha256": small["archiveResolutionSha256"], "archives": filtered}
    check(canonical(derived) == small_bytes, "combined input lock does not preserve the original small lock")


def promotion_input(root, relative):
    data = evidence_path(root, relative).read_bytes()
    value = json.loads(data, object_pairs_hook=unique_object)
    check(data == canonical(value), "promotion input is not canonical")
    return value, hashlib.sha256(data).hexdigest(), data


def promote_small(root, args):
    projection, projection_digest, _ = promotion_input(root, args.small)
    check(projection_digest == PUBLISH_SMALL_PROJECTION, "private projection is not the audited small result")
    lock, lock_digest, lock_bytes = promotion_input(root, args.small_inputs)
    check(lock_digest == PUBLISH_SMALL_LOCK, "small lock is not the audited input lock")
    receipt, _, _ = promotion_input(root, args.audit)
    receipt_digest = receipt.pop("receiptSha256", None)
    check(receipt_digest == hashlib.sha256(canonical(receipt)).hexdigest() == PUBLISH_SMALL_RECEIPT,
          "audit receipt digest does not match the reviewed receipt")
    check(receipt["schema"] == "dispat-kde-audit/v1" and receipt["mode"] == "private-small"
          and receipt["fixture"] is False and receipt["acceptedSamples"] == 18
          and receipt["failedAttempts"] == 0 and receipt["qualifiedControls"] == 6
          and receipt["projectionSha256"] == projection_digest and receipt["locks"] == {"small": lock_digest},
          "audit receipt does not attest to the accepted small projection and lock")
    record = projection["record"]
    check(projection["releaseReady"] is False and record["schema"] == "dispat-kde-experiment/v1"
          and record["campaign"] == "kde-stable-linux" and len(record["rows"]) == 1
          and record["rows"][0]["id"] == "small", "private projection is not a small-only record")
    row = record["rows"][0]
    check(record["harnessCommit"] == lock["harness"]["commit"] == PUBLISH_SMALL_HARNESS
          and record["dispatCommit"] == lock["harness"]["dispat"]["commit"] == PUBLISH_SMALL_DISPAT,
          "measurement identity differs from the accepted small run")
    check(lock["schema"] == "dispat-kde-input-lock/v1"
          and record["inputsSha256"] == row["inputsSha256"] == lock_digest
          and row["archiveResolutionSha256"] == lock["archiveResolutionSha256"] == PUBLISH_SMALL_RESOLUTION,
          "record and lock do not share the audited archive resolution and input identity")
    promoted = {"schema": "dispat-kde-experiment/v2", "largeRow": "not-measured"}
    promoted.update((key, value) for key, value in record.items() if key != "schema")
    return promoted, lock_bytes


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("host_evidence", type=Path)
    parser.add_argument("out", type=Path)
    parser.add_argument("--inputs", help="combined lock path (default: inputs/public-inputs.json)")
    parser.add_argument("--small-inputs", help="frozen small lock path (default: inputs/public-inputs-small.json outside promotion)")
    parser.add_argument("--small", required=True, help="small collection path or, with --publish-small, audited private projection path")
    parser.add_argument("--large", help="large collection path relative to host evidence")
    parser.add_argument("--small-only", action="store_true", help="private handoff, never creates release inputs")
    parser.add_argument("--publish-small", action="store_true", help="promote only the reviewed private small record")
    parser.add_argument("--audit", help="reviewed audit receipt path, required with --publish-small")
    args = parser.parse_args()
    if args.publish_small:
        if args.small_inputs is None or args.audit is None:
            parser.error("--publish-small requires explicit --small-inputs and --audit")
        if args.inputs is not None or args.large is not None or args.small_only:
            parser.error("--publish-small excludes --inputs, --large and --small-only")
    elif args.audit is not None:
        parser.error("--audit requires --publish-small")
    root = args.host_evidence.resolve(strict=True)
    if args.publish_small:
        record, lock_bytes = promote_small(root, args)
    else:
        small_path = args.small_inputs if args.small_inputs is not None else "inputs/public-inputs-small.json"
        small, small_bytes = read_lock(root, small_path)
        locks = {"small": small_bytes}
        if not args.small_only:
            combined_path = args.inputs if args.inputs is not None else "inputs/public-inputs.json"
            combined, locks["large"] = read_lock(root, combined_path)
            validate_small_projection(small, small_bytes, combined)
        check(args.small_only == (args.large is None), "use --large or --small-only")
        paths = [args.small] if args.small_only else [args.small, args.large]
        record = project_campaign(root, paths, locks, args.small_only)
        lock_bytes = locks["small" if args.small_only else "large"]
    check(not args.out.exists() and not args.out.is_symlink(), "output directory already exists")
    with tempfile.TemporaryDirectory(prefix=".kde-adapter-", dir=args.out.parent) as temp:
        staged = Path(temp) / "staged"
        staged.mkdir(mode=0o700)
        if args.small_only:
            (staged / "private-small.json").write_bytes(canonical({"releaseReady": False, "record": record}))
        else:
            record_bytes = canonical(record)
            (staged / "record.json").write_bytes(record_bytes)
            (staged / "inputs.json").write_bytes(lock_bytes)
            (staged / "SHA256SUMS").write_text(
                f"{hashlib.sha256(record_bytes).hexdigest()}  record.json\n"
                f"{record['inputsSha256']}  inputs.json\n", encoding="utf-8",
            )
        staged.rename(args.out)


if __name__ == "__main__":
    main()
