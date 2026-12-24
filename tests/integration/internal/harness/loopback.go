package harness

// A loopback address a fixture names before the process that binds it starts.
//
// A first node is told its return endpoint on the command line and binds it
// seconds later, after the run is planned. Asking the kernel for a free port
// (`127.0.0.1:0`) and closing it does not keep the port: every listener, test
// server and connection the parallel shards open draws from the same
// ephemeral range, and one of them can take the port in between, which fails
// the release with EADDRINUSE before it offers anything. So the port comes
// from below every default ephemeral range, where the kernel never hands one
// out unasked, and a lock file per port keeps two test processes from
// choosing the same one.

import (
	"fmt"
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
)

const loopbackHost = "127.0.0.1"
const loopbackNetwork = "tcp"

// loopbackPortFloor keeps clear of the registered ports services commonly
// sit on.
const loopbackPortFloor = 20000

// loopbackPortCeiling is where the lowest default ephemeral range starts:
// Linux's 32768. macOS, the BSDs and Windows start at 49152.
const loopbackPortCeiling = 32768

const loopbackLockDirectoryFormat = "dispat-integration-loopback-ports-%d"
const loopbackLockFileFormat = "%d.lock"
const loopbackLockDirectoryMode = 0o700
const linuxOS = "linux"
const linuxEphemeralRangeFile = "/proc/sys/net/ipv4/ip_local_port_range"

// ReserveLoopbackAddress returns a 127.0.0.1 host:port that no other caller
// of it is given until t ends, on a port the kernel does not assign to
// sockets that ask for any port. The port is free when it is returned; the
// caller's process binds it.
func ReserveLoopbackAddress(t testing.TB) string {
	t.Helper()
	ceiling := loopbackReservableCeiling(t)
	directory := filepath.Join(os.TempDir(), fmt.Sprintf(loopbackLockDirectoryFormat, os.Getuid()))
	if err := os.MkdirAll(directory, loopbackLockDirectoryMode); err != nil {
		t.Fatalf("creating the loopback port lock folder: %v", err)
	}
	span := ceiling - loopbackPortFloor
	start := rand.IntN(span)
	for offset := range span {
		port := loopbackPortFloor + (start+offset)%span
		lock, isLocked := lockLoopbackPort(t, filepath.Join(directory, fmt.Sprintf(loopbackLockFileFormat, port)))
		if !isLocked {
			continue
		}
		address := net.JoinHostPort(loopbackHost, strconv.Itoa(port))
		if !isLoopbackAddressFree(address) {
			lock.release()
			continue
		}
		t.Cleanup(lock.release)
		return address
	}
	t.Fatalf("no loopback port between %d and %d is free", loopbackPortFloor, ceiling)
	return ""
}

// loopbackReservableCeiling lowers the ceiling to where this machine's
// ephemeral range starts when it was configured below the default.
func loopbackReservableCeiling(t testing.TB) int {
	t.Helper()
	ceiling := loopbackPortCeiling
	if low, isKnown := linuxEphemeralLow(); isKnown && low < ceiling {
		ceiling = low
	}
	if ceiling <= loopbackPortFloor {
		t.Fatalf("the ephemeral port range starts at %d, at or below the fixture's floor %d", ceiling, loopbackPortFloor)
	}
	return ceiling
}

// linuxEphemeralLow reads the first port Linux assigns to a socket that asks
// for any port.
func linuxEphemeralLow() (int, bool) {
	if runtime.GOOS != linuxOS {
		return 0, false
	}
	content, err := os.ReadFile(linuxEphemeralRangeFile)
	if err != nil {
		return 0, false
	}
	var low, high int
	if _, err := fmt.Sscan(string(content), &low, &high); err != nil {
		return 0, false
	}
	return low, true
}

// isLoopbackAddressFree tells whether something outside the reservations,
// a service or an earlier holder, already listens on address.
func isLoopbackAddressFree(address string) bool {
	listener, err := net.Listen(loopbackNetwork, address)
	if err != nil {
		return false
	}
	return listener.Close() == nil
}
