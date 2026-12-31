#!/usr/bin/env python3
"""Forward opaque loopback HTTPS between isolated Linux fleet containers."""

import asyncio
import errno
import json
import os
from pathlib import Path
import signal
import socket
import sys
import time

WORKERS = ("worker-a", "worker-b")


async def writable(sock):
    loop = asyncio.get_running_loop()
    ready = loop.create_future()

    def wake():
        if not ready.done():
            ready.set_result(None)

    loop.add_writer(sock.fileno(), wake)
    try:
        await ready
    finally:
        loop.remove_writer(sock.fileno())


async def pump(source, target, counters, direction):
    loop = asyncio.get_running_loop()
    transferred = 0
    while data := await loop.sock_recv(source, 65536):
        remaining = memoryview(data)
        while remaining:
            try:
                sent = target.send(remaining)
            except (BlockingIOError, InterruptedError):
                await writable(target)
                continue
            if not sent:
                raise ConnectionError("relay write returned zero")
            counters[direction] += sent
            transferred += sent
            remaining = remaining[sent:]
    # Propagate EOF without closing the other direction. Classify a disconnected
    # shutdown only after the bridge has also drained the reverse stream.
    try:
        target.shutdown(socket.SHUT_WR)
    except OSError as error:
        if error.errno != errno.ENOTCONN:
            raise
        return transferred, True
    return transferred, False


async def connect(family, address):
    loop = asyncio.get_running_loop()
    deadline = loop.time() + 5
    while True:
        sock = socket.socket(family, socket.SOCK_STREAM)
        sock.setblocking(False)
        try:
            await asyncio.wait_for(loop.sock_connect(sock, address), 1)
        except OSError as error:
            sock.close()
            if error.errno not in (errno.ENOENT, errno.ECONNREFUSED) or loop.time() >= deadline:
                raise
            await asyncio.sleep(0.05)
        except BaseException:
            sock.close()
            raise
        else:
            return sock


async def bridge(incoming, family, address, counters, outgoing_direction):
    counters["connections"] += 1
    if counters["startedNs"] is None:
        counters["startedNs"] = time.monotonic_ns()
    reverse_direction = (
        "toWorkerBytes" if outgoing_direction == "toOrchestratorBytes"
        else "toOrchestratorBytes"
    )
    peer = None
    tasks = []
    try:
        peer = await connect(family, address)
        tasks = [
            asyncio.create_task(pump(incoming, peer, counters, outgoing_direction)),
            asyncio.create_task(pump(peer, incoming, counters, reverse_direction)),
        ]
        directions = await asyncio.gather(*tasks)
        if not all(transferred for transferred, _ in directions):
            raise ConnectionError("relay reached EOF without transferring bytes in both directions")
        counters["orderlyEndErrors"] += sum(disconnected for _, disconnected in directions)
    except (OSError, TimeoutError) as error:
        counters["failures"] += 1
        print(f"fleet relay connection failed: {error}", file=sys.stderr)
    except asyncio.CancelledError:
        counters["interruptedConnections"] += 1
        raise
    finally:
        for task in tasks:
            task.cancel()
        await asyncio.gather(*tasks, return_exceptions=True)
        incoming.close()
        if peer is not None:
            peer.close()
        counters["endedNs"] = time.monotonic_ns()


async def accept(listener, target_family, target_address, counters, direction, active):
    loop = asyncio.get_running_loop()
    while True:
        incoming, _ = await loop.sock_accept(listener)
        incoming.setblocking(False)
        # Own the socket even if the new task is cancelled before it can start.
        task = asyncio.create_task(
            bridge(incoming, target_family, target_address, counters, direction)
        )
        active.add(task)

        def finished(done, sock=incoming):
            sock.close()
            active.discard(done)

        task.add_done_callback(finished)


def listener(family, address):
    sock = socket.socket(family, socket.SOCK_STREAM)
    bound = False
    try:
        if family == socket.AF_INET:
            sock.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1)
        sock.bind(address)
        bound = True
        sock.listen(128)
        sock.setblocking(False)
        return sock
    except BaseException:
        sock.close()
        if bound and family == socket.AF_UNIX:
            Path(address).unlink(missing_ok=True)
        raise


def kill_group(process, signum):
    try:
        os.killpg(process.pid, signum)
    except ProcessLookupError:
        pass


async def run(role, command, fleet=Path("/fleet"), job=Path("/job"), port=8443):
    workers = WORKERS if role == "orchestrator" else (role,)
    report = {
        "role": role,
        "startedNs": time.monotonic_ns(),
        "workers": {
            worker: {
                "startedNs": None, "endedNs": None,
                "toOrchestratorBytes": 0, "toWorkerBytes": 0,
                "connections": 0, "failures": 0, "interruptedConnections": 0,
                "orderlyEndErrors": 0,
            }
            for worker in workers
        },
    }
    loop = asyncio.get_running_loop()
    stops = loop.create_future()

    def stop(signum):
        if not stops.done():
            stops.set_result(signum)

    for signum in (signal.SIGTERM, signal.SIGINT):
        loop.add_signal_handler(signum, stop, signum)
    listeners = []
    accepting = []
    active = set()
    process = None
    waited = None
    exit_code = 1
    try:
        for worker in workers:
            unix_address = str(fleet / (worker + ".sock"))
            tcp_address = ("127.0.0.1", port)
            if role == "orchestrator":
                sock = listener(socket.AF_UNIX, unix_address)
                listeners.append((sock, unix_address))
                os.chmod(unix_address, 0o666)
                family, address, direction = socket.AF_INET, tcp_address, "toOrchestratorBytes"
            else:
                sock = listener(socket.AF_INET, tcp_address)
                listeners.append((sock, None))
                family, address, direction = socket.AF_UNIX, unix_address, "toOrchestratorBytes"
            accepting.append(asyncio.create_task(
                accept(sock, family, address, report["workers"][worker], direction, active)
            ))
        if stops.done():
            exit_code = 128 + stops.result()
        else:
            process = await asyncio.create_subprocess_exec(*command, start_new_session=True)
            waited = asyncio.create_task(process.wait())
            done, _ = await asyncio.wait([stops, waited, *accepting], return_when=asyncio.FIRST_COMPLETED)
            for task in accepting:
                if task in done:
                    task.result()
                    raise RuntimeError("relay listener stopped unexpectedly")
            if stops in done and not waited.done():
                kill_group(process, stops.result())
                try:
                    await asyncio.wait_for(asyncio.shield(waited), 3)
                except TimeoutError:
                    kill_group(process, signal.SIGKILL)
                    await waited
            status = waited.result()
            exit_code = status if status >= 0 else 128 - status
    except (OSError, RuntimeError) as error:
        report["error"] = str(error)
        print(f"fleet relay failed: {error}", file=sys.stderr)
    finally:
        for task in accepting:
            task.cancel()
        await asyncio.gather(*accepting, return_exceptions=True)
        for sock, path in listeners:
            sock.close()
            if path is not None:
                Path(path).unlink(missing_ok=True)
        if process is not None:
            # Also reap child-group members that outlived the wrapped command.
            kill_group(process, signal.SIGKILL)
            if waited is not None:
                await waited
        if active:
            _, pending = await asyncio.wait(tuple(active), timeout=1)
            for task in pending:
                task.cancel()
            await asyncio.gather(*pending, return_exceptions=True)
        report["endedNs"] = time.monotonic_ns()
        report["exitCode"] = exit_code
        temporary = job / f".relay.{os.getpid()}.json"
        temporary.write_text(json.dumps(report, indent=2) + "\n", encoding="utf-8")
        temporary.replace(job / "relay.json")
    return exit_code


def main(args):
    if len(args) < 3 or args[0] not in ("orchestrator", *WORKERS) or args[1] != "--":
        print("usage: relay.py orchestrator|worker-a|worker-b -- COMMAND [ARGS...]", file=sys.stderr)
        return 2
    return asyncio.run(run(args[0], args[2:]))


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
