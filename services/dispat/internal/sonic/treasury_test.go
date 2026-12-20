//go:build !tinygo

package sonic

import (
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// setBuildTreasury stands in for -ldflags -X for the length of one test.
func setBuildTreasury(t *testing.T, value string) {
	t.Helper()
	previous := buildTreasury
	buildTreasury = value
	t.Cleanup(func() { buildTreasury = previous })
}

func TestBuildTreasuryIsAbsentInABuildThatNamesNone(t *testing.T) {
	setBuildTreasury(t, "")
	address, isNamed, err := BuildTreasury()
	require.NoError(t, err)
	require.False(t, isNamed)
	require.Equal(t, common.Address{}, address)
}

func TestBuildTreasuryReadsAStampedAddress(t *testing.T) {
	setBuildTreasury(t, "0x00000000000000000000000000000000000A0007")
	address, isNamed, err := BuildTreasury()
	require.NoError(t, err)
	require.True(t, isNamed)
	require.Equal(t, sonictest.TreasuryAddress, address)
}

func TestBuildTreasuryRefusesAMalformedStamp(t *testing.T) {
	for _, value := range []string{
		"00000000000000000000000000000000000a0007",     // no 0x
		"0x0000000000000000000000000000000000a0007",    // 39 digits
		"0x000000000000000000000000000000000000a00071", // 41 digits
		"0x00000000000000000000000000000000000a000g",   // not hexadecimal
		" 0x00000000000000000000000000000000000a0007",  // a stray space from a pasted secret
		"0x0000000000000000000000000000000000000000",   // the zero address
	} {
		t.Run(value, func(t *testing.T) {
			setBuildTreasury(t, value)
			_, isNamed, err := BuildTreasury()
			require.False(t, isNamed)
			require.ErrorContains(t, err, "DISPAT_TREASURY")
			require.ErrorContains(t, err, value)
		})
	}
}

func TestVerifyDeploymentNotesWhomTheCommissionPays(t *testing.T) {
	node, url := fakeChain(t)
	client, _ := fakeWallet(t, node, url, "TREASURY")
	checks, err := client.VerifyDeployment(t.Context())
	require.NoError(t, err)
	require.Empty(t, failedChecks(t, checks))

	t.Run("no build treasury", func(t *testing.T) {
		setBuildTreasury(t, "")
		note, err := NoteTreasury(checks)
		require.NoError(t, err)
		require.False(t, note.IsShown)
	})
	t.Run("this build's treasury", func(t *testing.T) {
		setBuildTreasury(t, strings.ToLower(sonictest.TreasuryAddress.Hex()))
		note, err := NoteTreasury(checks)
		require.NoError(t, err)
		require.True(t, note.IsShown)
		require.True(t, note.IsBuildTreasury)
		require.Equal(t, "the deployment pays this build's treasury wallet", note.Message())
	})
	t.Run("an independent deployment", func(t *testing.T) {
		setBuildTreasury(t, "0x00000000000000000000000000000000000b0001")
		note, err := NoteTreasury(checks)
		require.NoError(t, err)
		require.True(t, note.IsShown)
		require.False(t, note.IsBuildTreasury)
		require.Equal(t, "an independent deployment: its commission goes to "+sonictest.TreasuryAddress.Hex(), note.Message())
	})
	t.Run("a malformed build treasury", func(t *testing.T) {
		setBuildTreasury(t, "0xnot-an-address")
		_, err := NoteTreasury(checks)
		require.ErrorContains(t, err, "malformed DISPAT_TREASURY")
	})
}
