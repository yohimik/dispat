"""Optional process-group deadline for one attempt and its own containers."""
import json
import multiprocessing
import os
import signal
import subprocess
import tempfile
import time

CLEANUP_SECONDS = 10
VERIFY_INTERVAL_SECONDS = 0.2


def worker(action, result_file):
    os.setsid()
    try:
        try:
            result = {"value": action()}
        except (OSError, ValueError, TypeError, KeyError, RuntimeError, subprocess.SubprocessError) as error:
            result = {"failure": str(error)}
        result_file.write(json.dumps(result).encode())
        result_file.flush()
    finally:
        # Do not run inherited parent cleanup or flush its output twice after fork.
        os._exit(0)


def stop_group(process):
    try:
        os.killpg(process.pid, signal.SIGKILL)
    except ProcessLookupError:
        # The child may have expired before creating its own process group.
        if process.is_alive():
            process.kill()
    process.join(CLEANUP_SECONDS)
    if process.is_alive():
        raise RuntimeError("attempt process group could not be stopped")


def remove_attempt_containers(run_id):
    end = time.monotonic() + CLEANUP_SECONDS
    listing = ["docker", "container", "ls", "--all", "--quiet", "--filter", f"label=kde.run={run_id}"]
    empty = 0
    while empty < 2:
        remaining = end - time.monotonic()
        if remaining <= 0:
            raise RuntimeError("could not verify absence of attempt containers")
        names = subprocess.check_output(listing, text=True, timeout=remaining).splitlines()
        if names:
            empty = 0
            remaining = end - time.monotonic()
            if remaining <= 0:
                raise RuntimeError("attempt containers remain after cleanup deadline")
            subprocess.run(["docker", "container", "rm", "--force", *names],
                           stdout=subprocess.DEVNULL, check=True, timeout=remaining)
        else:
            empty += 1
            if empty == 1:
                time.sleep(min(VERIFY_INTERVAL_SECONDS, max(0, end - time.monotonic())))


def abort_attempt(process, cleanup):
    problems = []
    try:
        stop_group(process)
    except (OSError, RuntimeError) as error:
        problems.append(f"attempt process group cleanup failed: {error}")
    try:
        cleanup()
    except (OSError, RuntimeError, subprocess.SubprocessError) as error:
        problems.append(f"attempt container cleanup failed: {error}")
    return problems


def bounded_attempt(action, limit, cleanup):
    end = time.monotonic() + limit
    context = multiprocessing.get_context("fork")
    with tempfile.TemporaryFile() as result_file:
        process = context.Process(target=worker, args=(action, result_file))
        process.start()
        try:
            try:
                process.join(max(0, end - time.monotonic()))
            except BaseException as error:
                for problem in abort_attempt(process, cleanup):
                    error.add_note(problem)
                raise
            if not process.is_alive() and time.monotonic() <= end:
                result_file.seek(0)
                output = result_file.read()
                if output:
                    result = json.loads(output)
                    if "failure" in result:
                        raise RuntimeError("; ".join([result["failure"], *abort_attempt(process, cleanup)]))
                    return result["value"]
                failure = "attempt process ended without returning its evidence"
            else:
                failure = f"whole-attempt deadline exceeded ({limit:g} seconds)"
            raise RuntimeError("; ".join([failure, *abort_attempt(process, cleanup)]))
        finally:
            if not process.is_alive():
                process.close()
