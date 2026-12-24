package harness

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

// The kernel hands a socket that asks for any port one from its ephemeral
// range, so an address reserved below that range cannot be taken by one
// between the reservation and the bind.
func TestReserveLoopbackAddressIsBelowTheEphemeralRange(t *testing.T) {
	address := ReserveLoopbackAddress(t)
	host, portText, err := net.SplitHostPort(address)
	require.NoError(t, err)
	require.Equal(t, loopbackHost, host)
	port, err := strconv.Atoi(portText)
	require.NoError(t, err)
	require.GreaterOrEqual(t, port, loopbackPortFloor)
	require.Less(t, port, loopbackPortCeiling, "below every default ephemeral range")
	if low, isKnown := linuxEphemeralLow(); isKnown {
		require.Less(t, port, low, "below this machine's ephemeral range")
	}
	listener, err := net.Listen(loopbackNetwork, address)
	require.NoError(t, err, "the caller can bind the reserved address")
	require.NoError(t, listener.Close())
}

// A second reservation, from this process or another, cannot be given a port
// another test still holds, and the port is free to reserve once that test
// ends.
func TestReserveLoopbackAddressHoldsThePortUntilTheTestEnds(t *testing.T) {
	var held string
	t.Run("holder", func(t *testing.T) {
		held = ReserveLoopbackAddress(t)
		lock, isLocked := lockLoopbackPort(t, loopbackLockPath(t, held))
		require.False(t, isLocked, "a held port is not locked a second time")
		require.Nil(t, lock)
	})
	lock, isLocked := lockLoopbackPort(t, loopbackLockPath(t, held))
	require.True(t, isLocked, "the port is released when the holding test ends")
	lock.release()
}

func loopbackLockPath(t *testing.T, address string) string {
	t.Helper()
	_, portText, err := net.SplitHostPort(address)
	require.NoError(t, err)
	port, err := strconv.Atoi(portText)
	require.NoError(t, err)
	return filepath.Join(os.TempDir(), fmt.Sprintf(loopbackLockDirectoryFormat, os.Getuid()),
		fmt.Sprintf(loopbackLockFileFormat, port))
}
