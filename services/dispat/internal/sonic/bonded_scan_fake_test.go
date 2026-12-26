//go:build !tinygo

package sonic

import (
	"context"
	"math/bits"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const (
	// scanHighHeadBlocks puts the fake chain's head where a page per 256 blocks from block 0 costs hundreds of
	// requests.
	scanHighHeadBlocks = 200_000
	// scanInterruptedPages is how many pages an interrupted scan reads before its endpoint drops a request.
	scanInterruptedPages = 100
	ethGetCode           = "eth_getCode"
)

// journaledScan is a journaled event scan of the client under test.
type journaledScan struct {
	name string
	read func(ctx context.Context, c *Client) error
}

var journaledScans = []journaledScan{
	{"juror pool", func(ctx context.Context, c *Client) error { _, err := c.JurorPool(ctx); return err }},
	{"turnout", func(ctx context.Context, c *Client) error { _, err := c.Turnout(ctx); return err }},
}

// scanChain is a fake chain whose head is high, behind an endpoint that counts and drops requests.
func scanChain(t *testing.T, created uint64) (*sonictest.Node, *sonictest.Faults, string) {
	t.Helper()
	node := sonictest.New()
	node.Mine(scanHighHeadBlocks)
	node.SetDeployedAt(created)
	server, faults, err := node.ServeFaults()
	require.NoError(t, err)
	t.Cleanup(server.Close)
	return node, faults, server.URL
}

// pagesBetween is how many eth_getLogs pages a scan of blocks from..to reads.
func pagesBetween(from, to uint64) int { return int((to - from + logPageBlocks) / logPageBlocks) }

// TestTheFirstScansStartAtTheMarketplacesCreationBlock is review C-F1: on a chain whose head is far from block 0,
// the first juror pool and turnout scans read from the marketplace's creation block, found by a bisection of its
// code, instead of a page per 256 blocks from block 0.
func TestTheFirstScansStartAtTheMarketplacesCreationBlock(t *testing.T) {
	for _, scan := range journaledScans {
		t.Run(scan.name, func(t *testing.T) {
			const created = scanHighHeadBlocks - 1000
			node, faults, url := scanChain(t, created)
			observer, _ := fakeWallet(t, node, url, "OBSERVER")
			_, juror := fakeWallet(t, node, url, "JUROR")
			node.Bond(juror, sonictest.Wei(4))
			head := node.Head()
			require.NoError(t, scan.read(t.Context(), observer))
			require.Equal(t, pagesBetween(created, head), faults.Calls(ethGetLogs), "pages from the creation block, not from block 0")
			require.LessOrEqual(t, faults.Calls(ethGetCode), bits.Len64(head), "a bisection of the marketplace's code")
			if scan.name == "juror pool" {
				pool, err := observer.JurorPool(t.Context())
				require.NoError(t, err)
				require.Equal(t, sonictest.Wei(4).String(), pool[juror.Hex()].String())
			}
		})
	}
}

// TestAnInterruptedScanResumesAfterTheLastPageItRead is review C-F1: a scan cut off by the endpoint keeps the
// pages it finished, so the next one reads only the rest.
func TestAnInterruptedScanResumesAfterTheLastPageItRead(t *testing.T) {
	for _, scan := range journaledScans {
		t.Run(scan.name, func(t *testing.T) {
			const created = scanHighHeadBlocks / 2
			node, faults, url := scanChain(t, created)
			observer, _ := fakeWallet(t, node, url, "OBSERVER")
			head := node.Head()
			faults.Fail(ethGetLogs, scanInterruptedPages)
			require.Error(t, scan.read(t.Context(), observer))
			require.True(t, faults.IsFired())
			interrupted := faults.Calls(ethGetLogs)
			require.NoError(t, scan.read(t.Context(), observer))
			require.Equal(t, pagesBetween(created, head)-scanInterruptedPages, faults.Calls(ethGetLogs)-interrupted, "the second scan resumed after the 100 pages the first one read")
		})
	}
}

// TestAnEndpointWithoutPastStateScansFromBlockZeroUntilTheCreationBlockIsKnown is review C-F1: an endpoint that
// refuses the marketplace's code at past blocks leaves the creation block unknown, so the scan reads from block 0
// and keeps its pages; once an endpoint answers, the next scan moves up to the creation block.
func TestAnEndpointWithoutPastStateScansFromBlockZeroUntilTheCreationBlockIsKnown(t *testing.T) {
	for _, scan := range journaledScans {
		t.Run(scan.name, func(t *testing.T) {
			const created = scanHighHeadBlocks - 5000
			node, faults, url := scanChain(t, created)
			observer, _ := fakeWallet(t, node, url, "OBSERVER")
			node.PrunePastState(true)
			faults.Fail(ethGetLogs, scanInterruptedPages)
			require.Error(t, scan.read(t.Context(), observer))
			require.Equal(t, scanInterruptedPages+1, faults.Calls(ethGetLogs), "the scan read from block 0")
			node.PrunePastState(false)
			head := node.Head()
			before := faults.Calls(ethGetLogs)
			require.NoError(t, scan.read(t.Context(), observer))
			require.Equal(t, pagesBetween(created, head), faults.Calls(ethGetLogs)-before, "the next scan moved up to the creation block")
		})
	}
}
