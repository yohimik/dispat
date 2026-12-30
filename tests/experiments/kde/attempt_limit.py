"""Optional process-group deadline for one attempt and its own containers."""
import json
import multiprocessing
import os
import signal
import subprocess
import tempfile
import time

CLEANUP_SECONDS = 10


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
    names = subprocess.check_output(
        ["docker", "container", "ls", "--all", "--quiet", "--filter", f"label=kde.run={run_id}"],
        text=True, timeout=CLEANUP_SECONDS).splitlines()
    if names:
        subprocess.run(["docker", "container", "rm", "--force", *names],
                       stdout=subprocess.DEVNULL, check=True, timeout=CLEANUP_SECONDS)


def bounded_attempt(action, limit, cleanup):
    if limit is None:
        return action()
    end = time.monotonic() + limit
    context = multiprocessing.get_context("fork")
    with tempfile.TemporaryFile() as result_file:
        process = context.Process(target=worker, args=(action, result_file))
        process.start()
        try:
            try:
                process.join(max(0, end - time.monotonic()))
            except BaseException:
                stop_group(process)
                cleanup()
                raise
            if not process.is_alive() and time.monotonic() <= end:
                result_file.seek(0)
                output = result_file.read()
                if output:
                    result = json.loads(output)
                    if "failure" in result:
                        raise RuntimeError(result["failure"])
                    return result["value"]
                failure = "attempt process ended without returning its evidence"
            else:
                failure = f"whole-attempt deadline exceeded ({limit:g} seconds)"
            stop_group(process)
            try:
                cleanup()
            except (OSError, subprocess.SubprocessError) as error:
                failure += f"; attempt container cleanup failed: {error}"
            raise RuntimeError(failure)
        finally:
            if not process.is_alive():
                process.close()
