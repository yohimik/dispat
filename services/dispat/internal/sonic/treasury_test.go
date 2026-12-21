//go:build !tinygo

package sonic

import (
	"bytes"
	"math/big"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

// setBuildTreasury stands in for -ldflags -X for the length of one test.
func setBuildTreasury(t *testing.T, value string) {
	t.Helper()
	previous := buildTreasury
	buildTreasury = value
	processTreasuries = newTreasuryBook()
	t.Cleanup(func() { buildTreasury, processTreasuries = previous, newTreasuryBook() })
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

// treasuryClient connects to the fake chain with a logger the test reads.
func treasuryClient(t *testing.T, url string, log *bytes.Buffer) *Client {
	t.Helper()
	t.Setenv("FAKE_RPC", url)
	client, err := NewClient(t.Context(), Config{Marketplace: sonictest.MarketAddress.Hex(), ChainID: sonictest.ChainID, RPCEnv: "FAKE_RPC",
		SignerEnv: "FAKE_KEY_TREASURY", JournalDir: t.TempDir(), MaximumGasWei: sonictest.Wei(1), Log: zerolog.New(log).Level(zerolog.DebugLevel)})
	require.NoError(t, err)
	t.Cleanup(client.Close)
	return client
}

func lines(log *bytes.Buffer, level string) []string {
	var found []string
	for _, line := range strings.Split(log.String(), "\n") {
		if strings.Contains(line, `"level":"`+level+`"`) {
			found = append(found, line)
		}
	}
	return found
}

const otherTreasury = "0x00000000000000000000000000000000000b0001"

func TestAMarketplaceThatPaysAnotherTreasuryIsWarnedAboutOncePerProcess(t *testing.T) {
	setBuildTreasury(t, otherTreasury)
	node, url := fakeChain(t)
	var log bytes.Buffer
	first := treasuryClient(t, url, &log)
	second := treasuryClient(t, url, &log)
	checks, err := first.VerifyDeployment(t.Context())
	require.NoError(t, err)
	require.Empty(t, failedChecks(t, checks), "an independent deployment passes every check")
	_, err = second.VerifyDeployment(t.Context())
	require.NoError(t, err, "the command goes on")
	warnings := lines(&log, "warn")
	require.Len(t, warnings, 1, log.String())
	require.Contains(t, warnings[0], "this marketplace pays its commission to "+sonictest.TreasuryAddress.Hex()+
		", not to this build's treasury "+common.HexToAddress(otherTreasury).Hex()+": it is not the marketplace this build was released for")
	require.Contains(t, warnings[0], `"marketplace":"`+sonictest.MarketAddress.Hex()+`"`)
	require.Contains(t, warnings[0], `"chainId":"`)
	require.Equal(t, 2, node.Reads("escrow.treasury"), "one read per client: each deployment check reuses its client's")
	require.False(t, IsBuildTreasuryPaid(checks))
}

func TestAMarketplaceThatPaysThisBuildsTreasuryIsNotWarnedAbout(t *testing.T) {
	setBuildTreasury(t, strings.ToLower(sonictest.TreasuryAddress.Hex()))
	_, url := fakeChain(t)
	var log bytes.Buffer
	client := treasuryClient(t, url, &log)
	checks, err := client.VerifyDeployment(t.Context())
	require.NoError(t, err)
	require.Empty(t, lines(&log, "warn"), log.String())
	require.True(t, IsBuildTreasuryPaid(checks))
}

func TestABuildWithoutATreasuryReadsNoTreasuryAndWarnsNothing(t *testing.T) {
	setBuildTreasury(t, "")
	node, url := fakeChain(t)
	var log bytes.Buffer
	treasuryClient(t, url, &log)
	require.Zero(t, node.Reads("escrow.treasury"))
	require.Empty(t, lines(&log, "warn"))
	require.False(t, IsBuildTreasuryPaid([]DeploymentCheck{{Name: checkEscrowTreasury, Found: sonictest.TreasuryAddress.Hex(), IsPassed: true}}))
}

func TestAnUnreadableTreasuryIsLoggedAtDebugAndNotReadAgain(t *testing.T) {
	setBuildTreasury(t, otherTreasury)
	node, url := fakeChain(t)
	node.Answer(sonictest.EscrowAddress, "treasury") // no value: the read fails
	var log bytes.Buffer
	treasuryClient(t, url, &log)
	treasuryClient(t, url, &log)
	require.Equal(t, 1, node.Reads("escrow.treasury"), "one attempt per process, no retry")
	require.Empty(t, lines(&log, "warn"))
	require.Len(t, lines(&log, "debug"), 1+2, log.String()) // two "connected" lines and one unread line
	require.Contains(t, log.String(), "the marketplace's treasury could not be read")
}

func TestAMalformedBuildTreasuryIsAWarningAtConnectAndNothingMoreAtVerify(t *testing.T) {
	setBuildTreasury(t, "0xnot-an-address")
	node, url := fakeChain(t)
	var log bytes.Buffer
	client := treasuryClient(t, url, &log)
	require.Zero(t, node.Reads("escrow.treasury"))
	warnings := lines(&log, "warn")
	require.Len(t, warnings, 1)
	require.Contains(t, warnings[0], "malformed DISPAT_TREASURY")
	checks, err := client.VerifyDeployment(t.Context())
	require.NoError(t, err)
	require.False(t, IsBuildTreasuryPaid(checks))
	require.Len(t, lines(&log, "warn"), 1, "the verification adds no warning")
}

// Two marketplaces on one chain are two deployments: each that pays another treasury is warned about once.
func TestEachMarketplaceOnAChainIsWarnedAboutOnce(t *testing.T) {
	setBuildTreasury(t, otherTreasury)
	var log bytes.Buffer
	second := common.HexToAddress("0x00000000000000000000000000000000000a0099")
	for _, marketplace := range []common.Address{sonictest.MarketAddress, second} {
		for range 2 {
			client := &Client{cfg: Config{Log: zerolog.New(&log)}, chainID: big.NewInt(sonictest.ChainID), market: marketplace}
			client.compareTreasury(common.HexToAddress(otherTreasury), sonictest.TreasuryAddress)
		}
	}
	warnings := lines(&log, "warn")
	require.Len(t, warnings, 2, log.String())
	require.Contains(t, warnings[1], `"marketplace":"`+second.Hex()+`"`)
}

// A treasury the connection could not read is read and compared again by verify-deployment.
func TestVerifyDeploymentComparesATreasuryTheConnectionCouldNotRead(t *testing.T) {
	setBuildTreasury(t, otherTreasury)
	node, url := fakeChain(t)
	node.Answer(sonictest.EscrowAddress, "treasury") // no value: the read fails
	var log bytes.Buffer
	client := treasuryClient(t, url, &log)
	require.Empty(t, lines(&log, "warn"))
	node.Answer(sonictest.EscrowAddress, "treasury", sonictest.TreasuryAddress)
	_, err := client.VerifyDeployment(t.Context())
	require.NoError(t, err)
	warnings := lines(&log, "warn")
	require.Len(t, warnings, 1, log.String())
	require.Contains(t, warnings[0], "this marketplace pays its commission to "+sonictest.TreasuryAddress.Hex())
}
