"""Exercise relay completion with real local streams and controlled errno sites."""

import asyncio
import contextlib
import errno
import io
import socket
import struct
import sys
import tempfile
import unittest
from unittest.mock import patch

import relay


OUT = "toOrchestratorBytes"
BACK = "toWorkerBytes"


def receipt():
    return dict(startedNs=None, endedNs=None, connections=0, failures=0,
                interruptedConnections=0, orderlyEndErrors=0, **{OUT: 0, BACK: 0})


class SocketFault(socket.socket):
    def __init__(self, sock, operation, number, seen):
        super().__init__(fileno=sock.detach())
        self.setblocking(False)
        self.operation = operation
        self.number = number
        self.seen = seen

    def fault(self, operation):
        if self.operation == operation:
            self.seen.set()
            raise OSError(self.number, operation)

    def recv(self, *args):
        self.fault("recv")
        return super().recv(*args)

    def send(self, *args):
        self.fault("send")
        return super().send(*args)

    def shutdown(self, how):
        super().shutdown(how)
        if how == socket.SHUT_WR:
            self.fault("shutdown")


class RelayEndTest(unittest.IsolatedAsyncioTestCase):
    def socket_pair(self):
        return self.own_sockets(*socket.socketpair())

    def tcp_pair(self):
        with socket.socket(socket.AF_INET, socket.SOCK_STREAM) as listener:
            listener.bind(("127.0.0.1", 0))
            listener.listen()
            client = socket.create_connection(listener.getsockname(), timeout=3)
            server, _ = listener.accept()
        return self.own_sockets(client, server)

    def own_sockets(self, *sockets):
        for sock in sockets:
            self.addCleanup(sock.close)
            sock.setblocking(False)
        return sockets

    def fault(self, sock, operation, number=errno.ENOTCONN):
        seen = asyncio.Event()
        return self.own_sockets(SocketFault(sock, operation, number, seen))[0], seen

    async def start(self, incoming, peer, counters):
        connected = asyncio.Event()

        async def use_peer(family, address):
            connected.set()
            return peer

        with patch.object(relay, "connect", use_peer):
            task = asyncio.create_task(relay.bridge(incoming, peer.family, None, counters, OUT))
            self.addAsyncCleanup(self.stop, task)
            await asyncio.wait_for(connected.wait(), 3)
        return task

    @staticmethod
    async def stop(task):
        task.cancel()
        await asyncio.gather(task, return_exceptions=True)

    async def read(self, sock, size):
        return await asyncio.wait_for(asyncio.get_running_loop().sock_recv(sock, size), 3)

    async def send(self, sock, data):
        await asyncio.wait_for(asyncio.get_running_loop().sock_sendall(sock, data), 3)

    async def write_and_verify(self, source, destination, data):
        sending = asyncio.create_task(self.send(source, data))
        received = bytearray()
        try:
            while len(received) < len(data):
                chunk = await self.read(destination, len(data) - len(received))
                self.assertTrue(chunk, "relay closed before all expected bytes arrived")
                received.extend(chunk)
            await sending
        finally:
            await self.stop(sending)
        self.assertEqual(received, data)

    def assert_counts(self, counts, out, back, failures, orderly, interrupted=0, connections=1):
        self.assertEqual(
            (counts[OUT], counts[BACK], counts["failures"], counts["orderlyEndErrors"],
             counts["interruptedConnections"], counts["connections"]),
            (out, back, failures, orderly, interrupted, connections),
        )
        self.assertLessEqual(counts["startedNs"], counts["endedNs"])

    async def test_shutdown_enotconn_waits_for_late_reverse_bytes(self):
        client, incoming = self.socket_pair()
        peer, server = self.tcp_pair()
        peer, saw_shutdown = self.fault(peer, "shutdown")
        incoming, saw_reverse_shutdown = self.fault(incoming, "shutdown")
        counts = receipt()
        task = await self.start(incoming, peer, counts)
        await self.write_and_verify(client, server, b"request")
        client.shutdown(socket.SHUT_WR)
        await asyncio.wait_for(saw_shutdown.wait(), 3)
        self.assertEqual(await self.read(server, 1), b"")
        self.assertFalse(task.done())
        self.assertEqual(counts["orderlyEndErrors"], 0)
        self.assertIsNone(counts["endedNs"])

        response = b"response after request EOF\0" * 8192
        await self.write_and_verify(server, client, response)
        server.shutdown(socket.SHUT_WR)
        self.assertEqual(await self.read(client, 1), b"")
        await asyncio.wait_for(task, 3)
        self.assertTrue(saw_reverse_shutdown.is_set())
        self.assert_counts(counts, 7, len(response), failures=0, orderly=2)

    @unittest.skipUnless(sys.platform == "linux", "Linux TCP state and shutdown errno")
    async def test_linux_closed_tcp_shutdown_is_orderly_after_two_stream_eofs(self):
        client, incoming = self.socket_pair()
        peer, server = self.tcp_pair()
        counts = receipt()
        task = await self.start(incoming, peer, counts)
        await self.write_and_verify(client, server, b"request")
        await self.write_and_verify(server, client, b"response")

        # The server half-closes first. Let the TCP endpoints complete their
        # FIN exchange before the Unix side delivers the relay's last EOF.
        server.shutdown(socket.SHUT_WR)
        peer.shutdown(socket.SHUT_WR)
        self.assertEqual(await self.read(server, 1), b"")
        self.assertEqual(await self.read(client, 1), b"")
        loop = asyncio.get_running_loop()
        deadline = loop.time() + 3
        while peer.getsockopt(socket.IPPROTO_TCP, socket.TCP_INFO, 1)[0] != 7:  # TCP_CLOSE
            self.assertLess(loop.time(), deadline, "TCP close did not complete")
            await asyncio.sleep(0)
        client.shutdown(socket.SHUT_WR)

        await asyncio.wait_for(task, 3)
        self.assert_counts(counts, 7, 8, failures=0, orderly=1)

    async def test_a_one_way_connection_cannot_borrow_other_connection_bytes(self):
        counts = receipt()
        with contextlib.redirect_stderr(io.StringIO()) as stderr:
            client, incoming = self.socket_pair()
            peer, server = self.socket_pair()
            peer, saw_shutdown = self.fault(peer, "shutdown")
            task = await self.start(incoming, peer, counts)
            await self.write_and_verify(client, server, b"one-way")
            client.shutdown(socket.SHUT_WR)
            server.shutdown(socket.SHUT_WR)
            await asyncio.wait_for(task, 3)

            client, incoming = self.socket_pair()
            peer, server = self.socket_pair()
            task = await self.start(incoming, peer, counts)
            await self.write_and_verify(server, client, b"one-way")
            client.shutdown(socket.SHUT_WR)
            server.shutdown(socket.SHUT_WR)
            await asyncio.wait_for(task, 3)
        self.assertTrue(saw_shutdown.is_set())
        self.assertEqual(stderr.getvalue().count("without transferring bytes in both directions"), 2)
        self.assert_counts(counts, 7, 7, failures=2, orderly=0, connections=2)

    async def test_reset_after_bytes_is_a_failure(self):
        client, incoming = self.socket_pair()
        peer, server = self.tcp_pair()
        counts = receipt()
        task = await self.start(incoming, peer, counts)
        await self.write_and_verify(client, server, b"request")
        await self.write_and_verify(server, client, b"response")
        with contextlib.redirect_stderr(io.StringIO()) as stderr:
            server.setsockopt(socket.SOL_SOCKET, socket.SO_LINGER, struct.pack("ii", 1, 0))
            server.close()
            await asyncio.wait_for(task, 3)
        self.assertIn("Connection reset by peer", stderr.getvalue())
        self.assert_counts(counts, 7, 8, failures=1, orderly=0)

    async def test_only_shutdown_enotconn_is_eligible(self):
        for operation, number in (("recv", errno.ENOTCONN), ("send", errno.ENOTCONN),
                                  ("shutdown", errno.EPIPE)):
            with self.subTest(operation=operation):
                client, incoming = self.socket_pair()
                peer, server = self.socket_pair()
                if operation == "recv":
                    incoming, seen = self.fault(incoming, operation, number)
                else:
                    peer, seen = self.fault(peer, operation, number)
                counts = receipt()
                expected = (0, 0)
                with contextlib.redirect_stderr(io.StringIO()) as stderr:
                    task = await self.start(incoming, peer, counts)
                    if operation == "send":
                        await self.send(client, b"unsent")
                    if operation == "shutdown":
                        await self.write_and_verify(client, server, b"request")
                        await self.write_and_verify(server, client, b"response")
                        client.shutdown(socket.SHUT_WR)
                        server.shutdown(socket.SHUT_WR)
                        expected = (7, 8)
                    await asyncio.wait_for(task, 3)
                self.assertTrue(seen.is_set())
                self.assertIn(operation, stderr.getvalue())
                self.assert_counts(counts, *expected, failures=1, orderly=0)

    async def test_real_connection_refused_is_a_failure(self):
        client, incoming = self.socket_pair()
        counts = receipt()
        with tempfile.TemporaryDirectory(prefix="relay-refuse-", dir="/tmp") as directory:
            address = directory + "/inactive.sock"
            with socket.socket(socket.AF_UNIX, socket.SOCK_STREAM) as endpoint:
                endpoint.bind(address)  # The endpoint exists without accepting connections.
                with contextlib.redirect_stderr(io.StringIO()) as stderr:
                    await asyncio.wait_for(
                        relay.bridge(incoming, socket.AF_UNIX, address, counts, OUT), 7)
        self.assertIn("Connection refused", stderr.getvalue())
        self.assertEqual(await self.read(client, 1), b"")
        self.assert_counts(counts, 0, 0, failures=1, orderly=0)

    async def test_cancellation_with_only_one_completed_pump_is_interrupted(self):
        client, incoming = self.socket_pair()
        peer, server = self.socket_pair()
        peer, saw_shutdown = self.fault(peer, "shutdown")
        counts = receipt()
        task = await self.start(incoming, peer, counts)
        await self.write_and_verify(client, server, b"request")
        client.shutdown(socket.SHUT_WR)
        await asyncio.wait_for(saw_shutdown.wait(), 3)
        task.cancel()
        with self.assertRaises(asyncio.CancelledError):
            await asyncio.wait_for(task, 3)
        self.assert_counts(counts, 7, 0, failures=0, orderly=0, interrupted=1)
