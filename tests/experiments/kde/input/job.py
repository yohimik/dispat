import json
import os
from pathlib import Path
import resource
import shutil
import subprocess
import sys
import tarfile
import time
import uuid
from xml.etree import ElementTree

from control import alter_archive, reference, reject, shadow_config
from mirror import start, PROJECT
from provider import MANIFEST, digest, entries, prepare, verify
from witness import CONFIG, observe

INPUTS = Path("/inputs")
JOB = Path("/job")
SCRIPTS = INPUTS / "ci-utilities"
PROVIDER_DIR = JOB / "provider"

def read(path):
    return json.loads(path.read_bytes())

def write(path, data):
    path.write_text(json.dumps(data, sort_keys=True, indent=2) + "\n")

def verify_archive(archive, expected, destination=JOB / "provider-proof"):
    with tarfile.open(archive) as tar:
        observed = set()
        for member in tar:
            if member.isdir():
                continue
            if member.name in observed or member.name not in expected:
                raise ValueError(f"unexpected provider archive entry: {member.name}")
            observed.add(member.name)
        if observed != set(expected):
            raise ValueError("provider archive is incomplete")
        tar.extractall(destination, filter="data")
    verify(destination, expected)

def validate_inputs(lock, spec, expected):
    for key in spec["archives"]:
        for leaf in ("archive.tar", "metadata.json"):
            file = INPUTS / "mirror" / key / leaf
            if digest(file) != lock["archives"][key][leaf]["sha256"]:
                raise ValueError(f"locked package differs: {key}/{leaf}")
        if expected:
            with tarfile.open(INPUTS / "mirror" / key / "archive.tar") as tar:
                for member in tar:
                    name = member.name.removeprefix("./")
                    if not member.isdir() and any(name == path or path.startswith(name + "/") for path in expected):
                        raise ValueError(f"archive shadows provider: {key}/{name}")

def counts(source, project):
    result = dict(passed=0, failed=0, skipped=0)
    junit = source / "JUnitTestResults.xml"
    if not junit.exists():
        discovery = subprocess.check_output(["ctest", "-N"], cwd=source / "_build", text=True)
        if "Total Tests: 0" not in discovery:
            raise ValueError("CTest discovery reports tests but JUnit results are missing")
        return result, "passed"
    for case in ElementTree.parse(junit).iter("testcase"):
        if case.find("failure") is not None or case.find("error") is not None:
            result["failed"] += 1
        elif case.find("skipped") is not None:
            result["skipped"] += 1
        else:
            result["passed"] += 1
    if result["failed"] and project != "kdevelop":
        raise ValueError("required CTest tests failed")
    return result, "allowed-failure" if result["failed"] else "passed"

def cache_stats(env):
    raw = subprocess.check_output(["ccache", "--print-stats"], env=env, text=True)
    values = {key: int(value) for key, value in (line.split() for line in raw.splitlines())}
    return values.get("direct_cache_hit", 0) + values.get("preprocessed_cache_hit", 0), values.get("cache_miss", 0)

def main(project, cache, control=None):
    small = project in ("libkdegames", "kmines", "kfourinline")
    lock = read(INPUTS / ("lock-small.json" if small else "lock-large.json"))
    spec = lock["jobs"][project]
    provider = spec["provider"]
    if cache not in {"clean", "warm"} or os.cpu_count() != 8:
        raise ValueError("K2 requires clean/warm and eight CPUs visible to Python")
    if control and (not provider or cache != "clean" or control not in {"missing", "tampered", "shadowed"}):
        raise ValueError("consumer controls require a clean provider-backed job")
    source = JOB / "src"
    shutil.copytree(INPUTS / "sources" / project, source, symlinks=True)
    out = source / "_install"
    home = JOB / "builder-home"
    home.mkdir()
    info, overlay = None, None
    manifest = PROVIDER_DIR / MANIFEST
    if provider:
        if not shutil.which("strace"):
            raise ValueError("strace unavailable in the pinned image")
        info = read(manifest)
        metadata = lock["jobs"][provider]["providerMetadata"]
        allowed = lock["sources"][provider]["revision"]
        if info["project"] != provider or info["revision"] != allowed:
            raise ValueError("provider identity differs")
        archive = PROVIDER_DIR / "archive.tar"
        if not archive.exists():
            prepare(PROVIDER_DIR, PROVIDER_DIR)
        verify_archive(archive, info["files"])
        if control:
            reference(JOB, manifest, project)
        if control == "missing":
            missing = JOB / "absent-provider" / archive.name
            try:
                verify_archive(missing, info["files"], JOB / "control-proof")
            except FileNotFoundError:
                reject(JOB, project, control, "missing-provider-archive")
            raise ValueError("missing provider control escaped")
        if control == "tampered":
            altered = alter_archive(archive)
            try:
                verify_archive(altered, info["files"], JOB / "control-proof")
            except ValueError as error:
                if str(error).startswith("wrong provider file:"):
                    reject(JOB, project, control, "provider-file-digest-mismatch")
                raise
            raise ValueError("tampered provider control escaped")
        overlay = metadata, archive
    validate_inputs(lock, spec, info["files"] if info else None)
    if digest(INPUTS / "mirror/project.json") != lock["project"]["sha256"]:
        raise ValueError("mirror project metadata hash differs")
    server, served = start(INPUTS, spec["archives"], overlay)
    pin = lock["sources"][project]
    env = dict(os.environ)
    for key in ("KDECI_GITLAB_TOKEN", "KDECI_SECURE_SERVICES_KEY", "CI_REPOSITORY_URL", "KDECI_CC_CACHE"):
        env.pop(key, None)
    env.update(HOME=str(home), KDECI_GITLAB_SERVER="http://127.0.0.1:8080", KDECI_PACKAGE_PROJECT=PROJECT,
               KDECI_CACHE_PATH=str(JOB / "package-cache"), CI_COMMIT_REF_PROTECTED="true",
               CI_PROJECT_NAMESPACE=pin["url"].split("/")[-2], CI_PROJECT_NAME=project,
               CI_JOB_ID="k2", CCACHE_DIR=str(JOB / "ccache"))
    args = [sys.executable, "-u", str(SCRIPTS / "run-ci-build.py"), "--project", project,
            "--branch", pin["branch"], "--platform", "Linux/Qt6/Shared", "--run-code-analysis",
            "--skip-publishing", "--extra-cmake-args=-DBUILD_WITH_QT6=ON", "--extra-cmake-args=-DQT_MAJOR_VERSION=6"]
    if control == "shadowed":
        config_name = CONFIG[provider]
        shadow = shadow_config(JOB, config_name)
        args.append(f"--extra-cmake-args=-D{config_name}_DIR={shadow}")
        env.update(K2_SHADOW_NAME=config_name, K2_SHADOW_PATH=str(shadow), K2_PROVIDER_PREFIX=str(out))
    hits_before, misses_before = 0, 0
    if cache == "warm":
        env.pop("CCACHE_DISABLE", None)
        if project == "kdevelop":
            env.update(KDECI_CC_CACHE=str(JOB / "ccache"))
            env["CCACHE_DIR"] += "/kdevelop"
        else:
            args.extend(["--extra-cmake-args=-DCMAKE_C_COMPILER_LAUNCHER=ccache",
                         "--extra-cmake-args=-DCMAKE_CXX_COMPILER_LAUNCHER=ccache"])
        hits_before, misses_before = cache_stats(env)
    else:
        env["CCACHE_DISABLE"] = "1"
    if provider:
        args = ["strace", "-ff", "-qq", "-s", "4096", "-e", "trace=execve,open,openat",
                "-o", str(JOB / "strace"), *args]
    real_cmake = shutil.which("cmake", path=env.get("PATH"))
    if not real_cmake:
        raise ValueError("cmake is absent from the pinned image")
    env["K2_REAL_CMAKE"] = real_cmake
    env["PATH"] = str(Path(__file__).parent / "bin") + os.pathsep + env["PATH"]
    before = time.monotonic_ns()
    try:
        with (JOB / "builder.log").open("w") as log:
            finished = subprocess.run(args, cwd=source, env=env, stdout=log, stderr=subprocess.STDOUT)
            if control == "shadowed":
                selection = JOB / "shadow-selection.json"
                if finished.returncode and selection.exists() and read(selection)["selected"] == str(shadow.resolve()):
                    reject(JOB, project, control, "configure-selected-shadow-provider")
                raise ValueError("CMake did not prove the shadow-selection rejection")
            finished.check_returncode()
        after = time.monotonic_ns()
    finally:
        server.shutdown()
    child = resource.getrusage(resource.RUSAGE_CHILDREN)
    if not any(' -j 8' in line for line in (JOB / "builder.log").read_text(errors="replace").splitlines()
               if "cmake --build " in line):
        raise ValueError("KDE builder did not report eight compiler slots")
    tests, status = counts(source, project)
    hits, misses = cache_stats(env) if cache == "warm" else (0, 0)
    result = dict(project=project, cache=cache, buildStartedNs=before, buildEndedNs=after,
                  peakRssBytes=child.ru_maxrss * 1024, cpuMs=int(1000 * (child.ru_utime + child.ru_stime)),
                  buildJobs=8, providerPayloadBytes=0, ccacheHits=hits-hits_before, ccacheMisses=misses-misses_before,
                  testCounts=tests, testStatus=status, witnessPassed=False, witnessPath=None)
    compile_span = read(JOB / "compile.json")
    if not before <= compile_span["compileStartedNs"] < compile_span["compileEndedNs"] <= after:
        raise ValueError("compile interval falls outside the KDE builder")
    result.update(compile_span)
    if provider:
        if not served:
            raise ValueError("mirror never served the run-local provider")
        sys.path.insert(0, str(SCRIPTS))
        from components import EnvironmentHandler
        test_env = EnvironmentHandler.generateFor(installPrefix=str(out), configuration=None)
        method = observe(provider, source, JOB, info["files"], test_env, cache)
        manifest_digest = digest(manifest)
        write(JOB / "witness.json", dict(consumer=project, providerManifestSha256=manifest_digest,
              servedArchiveSha256=digest(archive), installedManifestSha256=manifest_digest,
              configure="passed", compileHeader="passed", linkLibrary="passed",
              runtimeLibrary="passed", runtimeMethod=method))
        result.update(witnessPassed=True, witnessPath="witness.json")
    else:
        stage = source / "_staging" / str(out).lstrip("/")
        output = JOB / "kde-install"
        shutil.copytree(stage, output, symlinks=True)
        files = entries(output)
        write(JOB / MANIFEST, dict(project=project, revision=pin["revision"], run=str(uuid.uuid4()), files=files))
        result["providerPayloadBytes"] = sum(entry.get("bytes", 0) for entry in files.values())
    write(JOB / "result.json", result)

if __name__ == "__main__":
    main(*sys.argv[1:])
