"""Offline namespaces substitute separate loopback ports in this fixture."""

from concurrent.futures import ThreadPoolExecutor
import json
from pathlib import Path
import socket
import subprocess
import sys
import tempfile
import time
import unittest

HERE = Path(__file__).resolve().parent


def receive_all(connection):
    parts = []
    while part := connection.recv(65536):
        parts.append(part)
    return b"".join(parts)


def free_loopback_port():
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        return sock.getsockname()[1]


def connect_when_ready(port):
    deadline = time.monotonic() + 5
    while True:
        try:
            return socket.create_connection(("127.0.0.1", port), timeout=5)
        except ConnectionRefusedError:
            if time.monotonic() >= deadline:
                raise
            time.sleep(0.02)


class RelayTest(unittest.TestCase):
    def start(self, root, role, port, child):
        job = root / role
        job.mkdir()
        program = (
            "import asyncio, pathlib, relay, sys; "
            "sys.exit(asyncio.run(relay.run(sys.argv[1], sys.argv[5:], "
            "pathlib.Path(sys.argv[2]), pathlib.Path(sys.argv[3]), int(sys.argv[4]))))"
        )
        process = subprocess.Popen(
            [sys.executable, "-c", program, role, str(root), str(job), str(port), *child],
            cwd=HERE,
        )
        self.addCleanup(self.stop, process)
        return process, job / "relay.json"

    @staticmethod
    def stop(process):
        if process.poll() is None:
            process.terminate()
            try:
                process.wait(timeout=6)
            except subprocess.TimeoutExpired:
                process.kill()
                process.wait(timeout=3)

    def test_two_workers_transparently_forward_and_count_half_closed_streams(self):
        sleeper = [sys.executable, "-c", "import time; time.sleep(60)"]
        requests = {
            "worker-a": bytes(range(256)) * 290,
            "worker-b": bytes(reversed(range(256))) * 257,
        }
        # Unix socket paths have a short platform limit.
        with tempfile.TemporaryDirectory(prefix="relay-", dir="/tmp") as directory:
            root = Path(directory)
            with socket.socket() as endpoint, ThreadPoolExecutor() as pool:
                endpoint.bind(("127.0.0.1", 0))
                endpoint.listen(2)
                endpoint.settimeout(5)
                orchestrator, orch_report = self.start(
                    root, "orchestrator", endpoint.getsockname()[1], sleeper
                )

                def respond():
                    for _ in requests:
                        connection, _ = endpoint.accept()
                        with connection:
                            connection.settimeout(5)
                            request = receive_all(connection)
                            connection.sendall(b"response\x00" + request)
                            connection.shutdown(socket.SHUT_WR)

                replies = pool.submit(respond)
                worker_reports = {}
                try:
                    for role, request in requests.items():
                        port = free_loopback_port()
                        worker, worker_report = self.start(root, role, port, sleeper)
                        with connect_when_ready(port) as connection:
                            connection.sendall(request)
                            connection.shutdown(socket.SHUT_WR)
                            self.assertEqual(receive_all(connection), b"response\x00" + request)
                        self.stop(worker)
                        self.assertEqual(worker.returncode, 143)
                        worker_reports[role] = json.loads(worker_report.read_text())
                    replies.result(timeout=6)
                finally:
                    self.stop(orchestrator)
                self.assertEqual(orchestrator.returncode, 143)

            orchestrator_data = json.loads(orch_report.read_text())
            for role, request in requests.items():
                self.assertFalse((root / (role + ".sock")).exists())
                for report in (orchestrator_data, worker_reports[role]):
                    counts = report["workers"][role]
                    self.assertEqual(counts["toOrchestratorBytes"], len(request))
                    self.assertEqual(counts["toWorkerBytes"], len(b"response\x00") + len(request))
                    self.assertEqual(counts["connections"], 1)
                    self.assertEqual(counts["failures"], 0)
                    self.assertEqual(counts["interruptedConnections"], 0)
                    self.assertLessEqual(report["startedNs"], counts["startedNs"])
                    self.assertLessEqual(counts["startedNs"], counts["endedNs"])
                    self.assertLessEqual(counts["endedNs"], report["endedNs"])

    def test_refused_relay_peer_is_reported_without_inventing_bytes(self):
        sleeper = [sys.executable, "-c", "import time; time.sleep(60)"]
        with tempfile.TemporaryDirectory(prefix="relay-", dir="/tmp") as directory:
            root = Path(directory)
            port = free_loopback_port()
            worker, report_path = self.start(root, "worker-a", port, sleeper)
            with connect_when_ready(port) as connection:
                connection.settimeout(7)
                connection.shutdown(socket.SHUT_WR)
                self.assertEqual(receive_all(connection), b"")
            self.stop(worker)
            counts = json.loads(report_path.read_text())["workers"]["worker-a"]
            self.assertEqual(counts["connections"], 1)
            self.assertEqual(counts["failures"], 1)
            self.assertEqual(counts["toOrchestratorBytes"], 0)
            self.assertEqual(counts["toWorkerBytes"], 0)
            self.assertLess(counts["startedNs"], counts["endedNs"])

    def test_nonzero_child_status_and_no_connection_report(self):
        with tempfile.TemporaryDirectory(prefix="relay-", dir="/tmp") as directory:
            process, report_path = self.start(
                Path(directory), "worker-a", free_loopback_port(),
                [sys.executable, "-c", "raise SystemExit(7)"],
            )
            self.assertEqual(process.wait(timeout=6), 7)
            report = json.loads(report_path.read_text())
            self.assertEqual(report["exitCode"], 7)
            self.assertEqual(report["workers"]["worker-a"]["connections"], 0)
            self.assertIsNone(report["workers"]["worker-a"]["startedNs"])
            self.assertIsNone(report["workers"]["worker-a"]["endedNs"])


if __name__ == "__main__":
    unittest.main()
