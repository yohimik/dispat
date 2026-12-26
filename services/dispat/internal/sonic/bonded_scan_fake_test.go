//go:build !tinygo

package sonic

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"math/big"
	"math/bits"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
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

// providerEndpoint stands in front of the fake node as a provider does: its eth_getLogs backend can run blocks
// behind the one that answers eth_blockNumber, and it can serve a log of a block a reorganisation later replaced.
type providerEndpoint struct {
	node *sonictest.Node
	next http.Handler
	mu   sync.Mutex
	// lagBlocks hides the logs of the latest blocks, as a backend that has not imported them yet.
	lagBlocks uint64
	// orphan is served with the logs of its block until cleared.
	orphan *types.Log
	// bodies are the requests received, lower-cased.
	bodies []string
}

type providerRequest struct {
	Method string            `json:"method"`
	Params []json.RawMessage `json:"params"`
}

type providerLogs struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  []types.Log     `json:"result"`
}

func serveProvider(t *testing.T, node *sonictest.Node) (*providerEndpoint, string) {
	t.Helper()
	handler, err := node.Handler()
	require.NoError(t, err)
	provider := &providerEndpoint{node: node, next: handler}
	server := httptest.NewServer(provider)
	t.Cleanup(server.Close)
	return provider, server.URL
}

func (p *providerEndpoint) set(lagBlocks uint64, orphan *types.Log) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.lagBlocks, p.orphan = lagBlocks, orphan
}

func (p *providerEndpoint) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	body, err := io.ReadAll(request.Body)
	if err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	request.Body = io.NopCloser(bytes.NewReader(body))
	p.mu.Lock()
	p.bodies = append(p.bodies, strings.ToLower(string(body)))
	p.mu.Unlock()
	var call providerRequest
	if json.Unmarshal(body, &call) != nil || call.Method != ethGetLogs {
		p.next.ServeHTTP(writer, request)
		return
	}
	recorder := httptest.NewRecorder()
	p.next.ServeHTTP(recorder, request)
	var answer providerLogs
	if err := json.Unmarshal(recorder.Body.Bytes(), &answer); err != nil {
		http.Error(writer, err.Error(), http.StatusBadGateway)
		return
	}
	var filter struct{ FromBlock, ToBlock string }
	if err := json.Unmarshal(call.Params[0], &filter); err != nil {
		http.Error(writer, err.Error(), http.StatusBadRequest)
		return
	}
	p.mu.Lock()
	lag, orphan := p.lagBlocks, p.orphan
	p.mu.Unlock()
	served := p.node.Head() - lag
	logs := []types.Log{}
	for _, log := range answer.Result {
		if log.BlockNumber <= served {
			logs = append(logs, log)
		}
	}
	from, _ := strconv.ParseUint(strings.TrimPrefix(filter.FromBlock, "0x"), 16, 64)
	to, _ := strconv.ParseUint(strings.TrimPrefix(filter.ToBlock, "0x"), 16, 64)
	if orphan != nil && orphan.BlockNumber >= from && orphan.BlockNumber <= to {
		logs = append(logs, *orphan)
	}
	answer.Result = logs
	writer.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(writer).Encode(answer)
}

// isSent reports whether a request carried the hexadecimal text.
func (p *providerEndpoint) isSent(text string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, body := range p.bodies {
		if strings.Contains(body, strings.ToLower(text)) {
			return true
		}
	}
	return false
}

// orphanBond is a JurorBonded log of a block that a reorganisation replaces.
func orphanBond(t *testing.T, account common.Address, bond *big.Int, block uint64) *types.Log {
	t.Helper()
	metadata, err := bindings.StakeMetaData.ParseABI()
	require.NoError(t, err)
	return &types.Log{Address: sonictest.StakeAddress, Topics: []common.Hash{metadata.Events[bindings.StakeJurorBondedEventName].ID, common.BytesToHash(account.Bytes())},
		Data: common.BigToHash(bond).Bytes(), BlockNumber: block, TxHash: common.HexToHash("0x0dd"), BlockHash: common.HexToHash("0x0bb")}
}

// TestABondTheEndpointServedLateIsStillCounted is review C-F5: a provider whose log backend lags its head answers
// an empty page for the latest blocks; the pool reads them again on the next scan instead of moving past them.
func TestABondTheEndpointServedLateIsStillCounted(t *testing.T) {
	node := sonictest.New()
	provider, url := serveProvider(t, node)
	observer, _ := fakeWallet(t, node, url, "OBSERVER")
	_, juror := fakeWallet(t, node, url, "JUROR")
	node.Bond(juror, sonictest.Wei(4))
	provider.set(3, nil)
	pool, err := observer.JurorPool(t.Context())
	require.NoError(t, err)
	require.NotContains(t, pool, juror.Hex(), "the lagging backend has not served the bond yet")
	provider.set(0, nil)
	pool, err = observer.JurorPool(t.Context())
	require.NoError(t, err)
	require.Equal(t, sonictest.Wei(4).String(), pool[juror.Hex()].String(), "the bond is read once the backend serves it")
}

// TestASeatedJuryTheEndpointServedLateIsStillCounted is review C-F5 for the turnout: a jury seated in blocks the
// lagging backend had not served counts once it does.
func TestASeatedJuryTheEndpointServedLateIsStillCounted(t *testing.T) {
	node := sonictest.New()
	provider, url := serveProvider(t, node)
	juror := seatedJuror(t, node, url, common.HexToHash("0x5ca1"))
	ctx := t.Context()
	provider.set(1, nil)
	turnout, err := juror.Turnout(ctx)
	require.NoError(t, err)
	require.Empty(t, turnout, "the lagging backend has not served the seating yet")
	provider.set(0, nil)
	turnout, err = juror.Turnout(ctx)
	require.NoError(t, err)
	require.Len(t, turnout, 1, "the seating is read once the backend serves it")
	require.Equal(t, 5, turnout[0].Seats)
}

// TestABondOfAReplacedBlockIsForgotten is review C-F5 under a reorganisation: a bond served from a block the chain
// later replaced counts only while that block is served, and never reaches the journal.
func TestABondOfAReplacedBlockIsForgotten(t *testing.T) {
	node := sonictest.New()
	provider, url := serveProvider(t, node)
	observer, _ := fakeWallet(t, node, url, "OBSERVER")
	orphaned := common.HexToAddress("0x0bad")
	node.Mine(1)
	provider.set(0, orphanBond(t, orphaned, sonictest.Wei(9), node.Head()))
	pool, err := observer.JurorPool(t.Context())
	require.NoError(t, err)
	require.Equal(t, sonictest.Wei(9).String(), pool[orphaned.Hex()].String(), "the block is still served")
	provider.set(0, nil)
	node.Mine(scanConfirmationBlocks + 1)
	pool, err = observer.JurorPool(t.Context())
	require.NoError(t, err)
	require.NotContains(t, pool, orphaned.Hex(), "the replaced block's bond was never journaled")
}

// seatedJuror seats a five-seat jury of one juror on a challenged job and returns that juror's client.
func seatedJuror(t *testing.T, node *sonictest.Node, url string, id common.Hash) *Client {
	t.Helper()
	challenger, _ := fakeWallet(t, node, url, "CHALLENGER")
	juror, jurorAddress := fakeWallet(t, node, url, "JUROR")
	node.Bond(jurorAddress, sonictest.Wei(6))
	ctx := t.Context()
	miners := []common.Address{common.HexToAddress("0x01"), common.HexToAddress("0x02")}
	node.Deposit(miners[0], sonictest.Wei(1000))
	node.Deposit(miners[1], sonictest.Wei(1000))
	node.AddJob(sonictest.JobOptions{ID: id, Client: common.HexToAddress("0xc1"), Miners: miners, Reward: (*hexutil.Big)(sonictest.Wei(2)), Status: sonictest.StatusChallengeable, Result: common.HexToHash("0xbad"), DisclosedAgo: 60})
	_, err := challenger.Challenge(ctx, id)
	require.NoError(t, err)
	node.Mine(6)
	_, err = juror.Draw(ctx, id)
	require.NoError(t, err)
	current, err := juror.Case(ctx, id)
	require.NoError(t, err)
	tickets, err := juror.BestTickets(ctx, id, 0, new(big.Int).Mul(current.Fee, big.NewInt(11)), 5)
	require.NoError(t, err)
	for _, ticket := range tickets {
		_, err = juror.ClaimSeat(ctx, id, ticket)
		require.NoError(t, err)
	}
	node.Rewind(3601)
	_, err = juror.SeatJury(ctx, id)
	require.NoError(t, err)
	return juror
}

// TestTheVoteCommitmentIsTheJurysOwn is review C-F3: the commitment computed in the client equals the one the
// jury computes, for a table of rounds, jurors, digests and salts.
func TestTheVoteCommitmentIsTheJurysOwn(t *testing.T) {
	node, url := fakeChain(t)
	c, _ := fakeWallet(t, node, url, "JUROR")
	require.NoError(t, c.bonded(t.Context()))
	ones := common.HexToHash("0x" + strings.Repeat("ff", common.HashLength))
	for _, vote := range []struct {
		id, digest, salt common.Hash
		round            uint8
		juror            common.Address
	}{
		{common.HexToHash("0x01"), common.HexToHash("0x900d"), common.HexToHash("0x5a17"), 0, common.HexToAddress("0x0a")},
		{common.HexToHash("0x0b0e"), NoInputs, common.HexToHash("0x01"), 1, common.HexToAddress("0xffffffffffffffffffffffffffffffffffffffff")},
		{ones, ones, ones, 255, common.HexToAddress("0x8000000000000000000000000000000000000001")},
	} {
		want, err := readContract(t.Context(), c, c.jury, c.court.PackVoteCommitment(vote.id, vote.round, vote.juror, vote.digest, vote.salt), c.court.UnpackVoteCommitment)
		require.NoError(t, err)
		require.Equal(t, want, c.voteCommitment(vote.id, vote.round, vote.juror, vote.digest, vote.salt), "round %d juror %s", vote.round, vote.juror)
	}
}

// TestTheEndpointNeverSeesTheVoteSaltBeforeTheReveal is review C-F3: committing a vote sends the endpoint nothing
// that carries the journaled salt; only the reveal does.
func TestTheEndpointNeverSeesTheVoteSaltBeforeTheReveal(t *testing.T) {
	node := sonictest.New()
	provider, url := serveProvider(t, node)
	id := common.HexToHash("0x5a17")
	juror := seatedJuror(t, node, url, id)
	ctx := t.Context()
	_, err := juror.CommitVote(ctx, id, 0, common.HexToHash("0x900d"))
	require.NoError(t, err)
	votes, err := juror.PendingVotes(ctx)
	require.NoError(t, err)
	require.Len(t, votes, 1)
	var record voteRecord
	require.NoError(t, juror.readSignerJournal(ctx, func(journal signerJournal) error {
		record, err = readVote(journal.recordPath(id, voteRecordSuffix))
		return err
	}))
	salt := hex.EncodeToString(record.Salt[:])
	require.False(t, provider.isSent(salt), "no request before the reveal carried the salt")
	node.Rewind(3661)
	_, err = juror.RevealVote(ctx, id)
	require.NoError(t, err, "the jury accepts the reveal of the locally computed commitment")
	require.True(t, provider.isSent(salt), "the reveal carries it")
}
