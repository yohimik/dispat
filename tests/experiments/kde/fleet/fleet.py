#!/usr/bin/env python3
"""Prepare and execute a disposable compilation-mode KDE fleet."""
import argparse
import hashlib
import json
import os
from pathlib import Path
import secrets
import shlex
import shutil
import signal
import stat
import subprocess
import time

ROWS = {
    "small": ("libkdegames", "kmines", "kfourinline"),
    "large": ("ktexteditor", "kate", "kdevelop"),
}
NODES = ("worker-a", "worker-b")
BRANCH = "experiment"
HANDOFF = "kde-supply"


def setting(key, value):
    path = Path(os.environ.get(key, value))
    if not path.is_absolute():
        raise ValueError(f"{key} must be absolute")
    return path


FLEET = setting("KDE_FLEET_ROOT", "/fleet")
JOB = setting("KDE_JOB_ROOT", "/job")
SCRIPT = setting("KDE_FLEET_SCRIPT", "/kde-fleet/fleet.py")
STOCK = setting("KDE_STOCK_JOB", "/kde-driver/job-envelope.py")
DISPAT = setting("KDE_DISPAT", "/opt/kde-experiment/dispat")
INPUTS = Path("/inputs")


def read_json(path):
    return json.loads(path.read_text(encoding="utf-8"))


def write_json(path, value):
    with path.open("x", encoding="utf-8") as stream:
        stream.write(json.dumps(value, sort_keys=True) + "\n")


def git(cwd, *args, capture=False, env=None):
    env = {**(os.environ if env is None else env), "GIT_CONFIG_NOSYSTEM": "1",
           "GIT_CONFIG_GLOBAL": os.devnull, "GIT_ALLOW_PROTOCOL": "file",
           "GIT_TERMINAL_PROMPT": "0"}
    return subprocess.run(
        ["git", "-c", "protocol.file.allow=always", "-C", cwd, *args],
        env=env, check=True, text=True, stdout=subprocess.PIPE if capture else None,
    ).stdout


def repo_url(root, project):
    return (root / "repos" / f"{project}.git").as_uri()


def config(project, projects, container_root):
    provider = projects[0]
    local = project == provider
    pkg = {
        "path": ".", "flow": {"build": ["build"]},
        "scripts": {"build": [f"python3 {shlex.quote(str(SCRIPT))} task {project}"]},
        "runOnly": "orchestrator" if local else ["choreographer", "orchestrator"],
    }
    root = {
        "repository": project,
        "repositories": [
            {"name": other, "url": repo_url(container_root, other), "branch": BRANCH}
            for other in projects if other != project
        ],
        "updateCheck": False,
        "logFormat": "json",
        "logLevel": "debug",
        "github": {"enabled": False},
        "commit": {"enabled": True, "branch": BRANCH},
        "changelog": {"enabled": True},
        "concurrency": [2, 1],
        "packages": {project: pkg},
    }
    if local:
        pkg["buildOutputs"] = [HANDOFF]
        root["execution"] = {
            "endpoint": repo_url(container_root, provider),
            "secretEnv": "KDE_FLEET_SECRET", "concurrency": 1,
            "choreographers": [{"name": node} for node in NODES],
            "timeouts": {"preflight": "120s", "task": "12h", "cancel": "60s"},
        }
    else:
        root["dependencies"] = {project: [provider]}
    return root


def add_link(sources, root, container_root, origin, target):
    checkout = sources / origin
    link = f".links/{target}"
    git(checkout, "submodule", "add", "--name", target, "-b", BRANCH, "--", repo_url(root, target), link)
    git(checkout, "config", "-f", ".gitmodules", f"submodule.{target}.url", repo_url(container_root, target))
    git(checkout, "add", "--", ".gitmodules", link)
    git(checkout, "commit", "-m", f"chore: link {target}")
    git(checkout, "push", "origin", BRANCH)


def prepare(root, row, mode, container_root, input_lock):
    lock_digest = hashlib.sha256(input_lock.read_bytes()).hexdigest() if input_lock else None
    projects = ROWS[row]
    provider = projects[0]
    root = root.absolute()
    root.mkdir(mode=0o700)
    sources = root / "setup"
    repos = root / "repos"
    sources.mkdir()
    repos.mkdir()
    for project in projects:
        git(repos, "init", "--bare", "--initial-branch", BRANCH, str(repos / f"{project}.git"))
        checkout = sources / project
        git(sources, "init", "--initial-branch", BRANCH, str(checkout))
        git(checkout, "config", "user.name", "KDE experiment")
        git(checkout, "config", "user.email", "kde-experiment@localhost.invalid")
        git(checkout, "remote", "add", "origin", repo_url(root, project))
        write_json(checkout / "dispat.json", config(project, projects, container_root))
        write_json(checkout / "experiment-source.json", {
            "schema": 1, "row": row, "project": project, "inputLockSha256": lock_digest,
        })
        git(checkout, "add", "--", "dispat.json", "experiment-source.json")
        git(checkout, "commit", "-m", f"feat: add experiment wrapper for {project}")
        git(checkout, "push", "origin", BRANCH)

    # The peer's reciprocal pin predates the later update of the entry
    # repository, as with an ordinary cyclic fleet.
    for consumer in projects[1:]:
        add_link(sources, root, container_root, provider, consumer)
        add_link(sources, root, container_root, consumer, provider)
        consumer_tip = git(sources / consumer, "rev-parse", "HEAD", capture=True).strip()
        checkout = sources / provider
        git(checkout / ".links" / consumer, "fetch", "--no-recurse-submodules", "origin", BRANCH)
        git(checkout / ".links" / consumer, "checkout", "--detach", consumer_tip)
        git(checkout, "add", "--", f".links/{consumer}")
        git(checkout, "commit", "-m", f"chore: pin reciprocal link to {consumer}")
        git(checkout, "push", "origin", BRANCH)

    tips = {project: git(sources / project, "rev-parse", "HEAD", capture=True).strip()
            for project in projects}
    write_json(root / "sample.json", {
        "schema": 1, "row": row, "mode": mode, "projects": projects, "tips": tips,
    })
    for node in NODES:
        write_json(root / f"{node}.json", {
            "logFormat": "json", "logLevel": "debug",
            "execution": {
                "name": node, "endpoint": repo_url(container_root, provider),
                "secretEnv": "KDE_FLEET_SECRET", "concurrency": 1,
            },
        })
    with os.fdopen(os.open(root / "secret", os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600), "w") as stream:
        stream.write(secrets.token_hex(32))
    shutil.rmtree(sources)


def sample_data():
    return read_json(FLEET / "sample.json")


def dispat_env(node):
    return {
        **os.environ,
        "KDE_FLEET_NODE": node,
        "KDE_FLEET_SECRET": (FLEET / "secret").read_text(encoding="utf-8"),
        "DISPAT_UPDATE_CHECK": "false",
        "GIT_CONFIG_NOSYSTEM": "1", "GIT_CONFIG_GLOBAL": os.devnull,
        "GIT_TERMINAL_PROMPT": "0", "GIT_ALLOW_PROTOCOL": "file",
        "GIT_TRACE2_EVENT": str(JOB / "git-trace2.jsonl"),
        "GIT_AUTHOR_NAME": "KDE experiment", "GIT_COMMITTER_NAME": "KDE experiment",
        "GIT_AUTHOR_EMAIL": "kde-experiment@localhost.invalid",
        "GIT_COMMITTER_EMAIL": "kde-experiment@localhost.invalid",
    }


def run_cli(name, args, cwd, env):
    command = [str(DISPAT), *args]
    with (JOB / f"{name}.jsonl").open("xb", buffering=0) as logfile:
        with (JOB / f"{name}-observations.jsonl").open("x", encoding="utf-8", buffering=1) as observations:
            started = time.monotonic_ns()
            process = subprocess.Popen(command, cwd=cwd, env=env, stdin=subprocess.DEVNULL,
                                       stdout=subprocess.PIPE, stderr=subprocess.STDOUT)

            def stop(signum, _frame):
                if process.poll() is None:
                    process.send_signal(signum)

            previous = signal.signal(signal.SIGTERM, stop)
            try:
                code = collect_observations(process, logfile, observations)
            finally:
                signal.signal(signal.SIGTERM, previous)
            write_json(JOB / f"{name}-invocation.json", {
                "startedNs": started, "endedNs": time.monotonic_ns(), "exitCode": code,
            })
    return code


def collect_observations(process, logfile, observations):
    with process.stdout:
        for line in process.stdout:
            observed = time.monotonic_ns()
            logfile.write(line)
            try:
                event = json.loads(line)
            except (ValueError, UnicodeError):
                continue
            if isinstance(event, dict):
                observations.write(json.dumps({"observedNs": observed, "event": event}) + "\n")
    return process.wait()


def worker(node):
    from packtrace import measurement_environment
    env = measurement_environment(JOB, repo_url(FLEET, sample_data()["projects"][0]), dispat_env(node))
    (JOB / "worker-invoked").touch(exist_ok=False)
    return run_cli("worker", [
        "choreographer", "--config", str(FLEET / f"{node}.json"),
        "--state-dir", str(JOB / "worker-state"),
    ], JOB, env)


def orchestrator(endpoint):
    checkout = JOB / "fleet-checkout"
    data = sample_data()
    provider = data["projects"][0]
    env = dispat_env("provider")
    subprocess.run(["git", "clone", "--branch", BRANCH, repo_url(FLEET, provider), str(checkout)],
                   env=env, check=True)
    git(checkout, "submodule", "update", "--init", env=env)
    for name, directory in [(provider, checkout), *[
        (name, checkout / ".links" / name) for name in data["projects"][1:]
    ]]:
        if git(directory, "rev-parse", "HEAD", capture=True).strip() != data["tips"][name]:
            raise RuntimeError(f"{name} checkout does not match the sample pin")
    return run_cli("orchestrator", [
        "release", "--package", "*", "--require-release", "--distribution-mode=compilation",
        "--return-endpoint", endpoint, "--return-listen", "127.0.0.1:8443",
    ], checkout, env)


def payload_size(root):
    if root.is_symlink() or not root.is_dir():
        raise ValueError(f"artifact root must be a real directory: {root}")
    total = files = 0
    paths = set()
    for current, dirs, names in os.walk(root, followlinks=False):
        for name in sorted(dirs + names):
            entry = Path(current) / name
            rel = entry.relative_to(root)
            folded = str(rel).casefold()
            if folded in paths or name.casefold() == ".git" or any(c in name for c in "\\:"):
                raise ValueError(f"inadmissible artifact path {rel}")
            paths.add(folded)
            status = entry.lstat()
            if stat.S_ISLNK(status.st_mode):
                target = os.readlink(entry)
                if os.path.isabs(target) or not (entry.parent / target).resolve(strict=True).is_relative_to(root.resolve()):
                    raise ValueError(f"artifact link leaves its root: {rel}")
                total += len(os.fsencode(target))
            elif stat.S_ISREG(status.st_mode):
                if stat.S_IMODE(status.st_mode) not in (0o644, 0o755):
                    raise ValueError(f"inadmissible artifact mode: {rel}")
                total += status.st_size
            elif stat.S_ISDIR(status.st_mode):
                continue
            else:
                raise ValueError(f"inadmissible artifact type: {rel}")
            files += 1
    if not files:
        raise ValueError("the provider install tree is empty")
    return files, total


def stage_outputs(source, destination):
    started = time.monotonic_ns()
    tree = source / "kde-install"
    manifest = source / "kde-provider.json"
    files, size = payload_size(tree)
    manifest_stat = manifest.lstat()
    if not stat.S_ISREG(manifest_stat.st_mode) or stat.S_IMODE(manifest_stat.st_mode) != 0o644:
        raise ValueError("the provider manifest must be a regular 0644 file")
    raw = manifest.read_bytes()
    if not isinstance(json.loads(raw), dict):
        raise ValueError("provider manifest is not an object")
    if files + 1 > 20_000 or size + len(raw) > 2 * 1024**3:
        raise ValueError("the complete provider output exceeds dispat's declared file or byte limits")
    destination.mkdir()
    shutil.copytree(tree, destination / tree.name, symlinks=True)
    shutil.copy2(manifest, destination / manifest.name)
    if (destination / manifest.name).read_bytes() != raw:
        raise RuntimeError("provider manifest changed during staging")
    return {"startedNs": started, "endedNs": time.monotonic_ns(),
            "payloadBytes": size + len(raw), "files": files + 1,
            "providerManifestSha256": hashlib.sha256(raw).hexdigest()}


def prepare_warm(project):
    cache = setting("KDE_WARM_SEED", "/warm-seed") / project
    if cache.is_symlink() or not cache.is_dir() or not any(cache.iterdir()):
        raise ValueError(f"missing or empty warm cache: {cache}")
    for current, dirs, names in os.walk(cache, followlinks=False):
        for name in dirs + names:
            mode = (Path(current) / name).lstat().st_mode
            if not (stat.S_ISDIR(mode) or stat.S_ISREG(mode)):
                raise ValueError("warm cache contains a link or special file")
    shutil.copytree(cache, JOB / "ccache")


def stock_environment():
    env = {key: value for key, value in os.environ.items()
           if not key.startswith(("GIT_TRACE", "KDE_TRACE_")) and key != "KDE_FLEET_SECRET"}
    if "KDE_TRACE_DIR" in os.environ:
        shim = str(Path(os.environ["KDE_TRACE_DIR"]) / "bin")
        env["PATH"] = os.pathsep.join(part for part in env["PATH"].split(os.pathsep) if part != shim)
    return env


def verify_input_lock(row, expected_digest):
    if expected_digest is None:
        return
    stock_lock = INPUTS / f"lock-{row}.json"
    mounted_lock = setting("KDE_INPUT_LOCK", stock_lock)
    if mounted_lock != stock_lock:
        raise RuntimeError("the fleet input-lock path differs from the stock job's row lock")
    if hashlib.sha256(mounted_lock.read_bytes()).hexdigest() != expected_digest:
        raise RuntimeError("the mounted input lock differs from the task source descriptor")


def task(project):
    data = sample_data()
    provider, *consumers = data["projects"]
    node = os.environ["KDE_FLEET_NODE"]
    local = project == provider
    if (local and node != "provider") or (not local and (project not in consumers or node not in NODES)):
        raise RuntimeError(f"invalid placement of {project} on {node}")
    cwd = Path.cwd()
    source = read_json(cwd / "experiment-source.json")
    if source["project"] != project or source["row"] != data["row"]:
        raise RuntimeError("task source descriptor differs from the prepared fleet")
    verify_input_lock(data["row"], source["inputLockSha256"])
    with (JOB / "fleet-task-invoked").open("x", encoding="utf-8") as marker:
        marker.write(project + "\n")
    record = {"schema": 1, "project": project, "node": node,
              "role": "provider" if local else "consumer",
              "startedNs": time.monotonic_ns(), "exitCode": 1}
    spans = []
    try:
        if not local:
            if cwd.name != project or cwd.parent.name != ".links":
                raise RuntimeError(f"{project} is not at its linked package path")
            provider_root = cwd.parent.parent
            if read_json(provider_root / "dispat.json")["repository"] != provider:
                raise RuntimeError("composed checkout does not have the provider at its root")
            proof = stage_outputs(provider_root / HANDOFF, JOB / "provider")
            spans.append({"operation": "fleet-consumer-local-staging", "project": project, **proof})
        if data["mode"] == "warm":
            prepare_warm(project)
        started = time.monotonic_ns()
        code = subprocess.run(
            ["python3", str(STOCK), project, data["mode"]], cwd=JOB, env=stock_environment(),
        ).returncode
        spans.append({"operation": "stock-job", "project": project,
                      "startedNs": started, "endedNs": time.monotonic_ns(), "exitCode": code})
        if code:
            record["exitCode"] = code
            return code
        if local:
            proof = stage_outputs(JOB, cwd / HANDOFF)
            spans.append({"operation": "fleet-provider-local-staging", "project": project, **proof})
        record["providerManifestSha256"] = proof["providerManifestSha256"]
        record["exitCode"] = 0
        return 0
    finally:
        record["endedNs"] = time.monotonic_ns()
        write_json(JOB / "fleet-job.json", record)
        with (JOB / "fleet-spans.jsonl").open("x", encoding="utf-8") as stream:
            for span in spans:
                stream.write(json.dumps(span, sort_keys=True) + "\n")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="command", required=True)
    prep = sub.add_parser("prepare")
    prep.add_argument("root", type=Path)
    prep.add_argument("row", choices=ROWS)
    prep.add_argument("mode", choices=("clean", "warm"))
    prep.add_argument("--container-root", type=Path, default=FLEET)
    prep.add_argument("--input-lock", type=Path, help="bind the exact runtime lock to every wrapper")
    serve = sub.add_parser("worker")
    serve.add_argument("node", choices=NODES)
    start = sub.add_parser("orchestrator")
    start.add_argument("endpoint")
    run = sub.add_parser("task")
    run.add_argument("project", choices=tuple(project for row in ROWS.values() for project in row))
    args = parser.parse_args()
    if args.command == "prepare":
        prepare(args.root, args.row, args.mode, args.container_root, args.input_lock)
        return 0
    if args.command == "worker":
        return worker(args.node)
    if args.command == "orchestrator":
        if args.endpoint != "https://127.0.0.1:8443":
            parser.error("the fleet return endpoint must be the private loopback relay")
        return orchestrator(args.endpoint)
    return task(args.project)


if __name__ == "__main__":
    raise SystemExit(main())
