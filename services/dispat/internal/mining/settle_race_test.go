//go:build !tinygo && !windows

package mining

import (
	"bytes"
	"encoding/json"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

const (
	sendRawTransactionMethod = "eth_sendRawTransaction"
	estimateGasMethod        = "eth_estimateGas"
	getLogsMethod            = "eth_getLogs"
	raceRunID                = "0x7e"
	raceLifetime             = time.Hour
	raceTimeoutSeconds       = 60
	raceSalt                 = "0x5a"
	raceDigest               = "0xd1"
	raceOtherDigest          = "0xd2"
)

// raceEndpoint fronts the fake chain. It counts the JSON-RPC calls by method and the transactions each wallet
// sends, reverted ones included, and, once armed, lands another party's transaction just before the next accept
// call of a method (an estimate or a send) from one wallet: on a send that makes two accepts in one block, the
// second of which reverts; on an estimate the second is refused before it is signed.
type raceEndpoint struct {
	next     http.Handler
	selector []byte
	mu       sync.Mutex
	sent     map[common.Address]int
	calls    map[string]int
	method   string
	from     common.Address
	land     func()
}

func newRaceEndpoint(t *testing.T, node *sonictest.Node) *raceEndpoint {
	t.Helper()
	handler, err := node.Handler()
	require.NoError(t, err)
	metadata, err := bindings.MarketplaceMetaData.ParseABI()
	require.NoError(t, err)
	race := &raceEndpoint{next: handler, selector: metadata.Methods["accept"].ID, sent: map[common.Address]int{}, calls: map[string]int{}}
	server := httptest.NewServer(race)
	t.Cleanup(server.Close)
	t.Setenv("FAKE_SONIC_RPC", server.URL)
	return race
}

// arm lands land just before the next accept transaction from wallet reaches the chain.
func (r *raceEndpoint) arm(wallet common.Address, land func()) {
	r.armOn(sendRawTransactionMethod, wallet, land)
}

// armOn lands land just before the next accept call of method from wallet.
func (r *raceEndpoint) armOn(method string, wallet common.Address, land func()) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.method, r.from, r.land = method, wallet, land
}

// sentBy counts the transactions wallet sent, mined or reverted.
func (r *raceEndpoint) sentBy(wallet common.Address) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.sent[wallet]
}

// callsOf counts the JSON-RPC calls of method, such as eth_getLogs.
func (r *raceEndpoint) callsOf(method string) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls[method]
}

func (r *raceEndpoint) ServeHTTP(writer http.ResponseWriter, request *http.Request) {
	body, err := io.ReadAll(request.Body)
	if err == nil {
		r.observe(body)
	}
	request.Body = io.NopCloser(bytes.NewReader(body))
	r.next.ServeHTTP(writer, request)
}

func (r *raceEndpoint) observe(body []byte) {
	var call struct {
		Method string            `json:"method"`
		Params []json.RawMessage `json:"params"`
	}
	if json.Unmarshal(body, &call) != nil {
		return
	}
	from, data, isTransaction := decodeTransactionCall(call.Method, call.Params)
	r.mu.Lock()
	r.calls[call.Method]++
	if call.Method == sendRawTransactionMethod && isTransaction {
		r.sent[from]++
	}
	land := r.land
	isRaced := land != nil && isTransaction && call.Method == r.method && from == r.from && bytes.HasPrefix(data, r.selector)
	if isRaced {
		r.land = nil
	}
	r.mu.Unlock()
	if isRaced {
		land()
	}
}

// decodeTransactionCall reads the sender and calldata of a raw transaction or of an estimate.
func decodeTransactionCall(method string, params []json.RawMessage) (common.Address, []byte, bool) {
	if len(params) == 0 {
		return common.Address{}, nil, false
	}
	switch method {
	case sendRawTransactionMethod:
		var raw hexutil.Bytes
		tx := new(types.Transaction)
		if json.Unmarshal(params[0], &raw) != nil || tx.UnmarshalBinary(raw) != nil {
			return common.Address{}, nil, false
		}
		from, err := types.Sender(types.LatestSignerForChainID(new(big.Int).SetUint64(sonictest.ChainID)), tx)
		return from, tx.Data(), err == nil
	case estimateGasMethod:
		var args struct {
			From  common.Address `json:"from"`
			Input hexutil.Bytes  `json:"input"`
			Data  hexutil.Bytes  `json:"data"`
		}
		if json.Unmarshal(params[0], &args) != nil {
			return common.Address{}, nil, false
		}
		if len(args.Input) == 0 {
			args.Input = args.Data
		}
		return args.From, args.Input, true
	}
	return common.Address{}, nil, false
}

// raceJob is a pinned 10 S job of one or more miners on the fake chain, with the client's and each miner's
// marketplace.
type raceJob struct {
	f       *bondedFake
	race    *raceEndpoint
	client  *marketplace
	wallet  common.Address
	miners  []*marketplace
	wallets []common.Address
	id      common.Hash
	logs    *bytes.Buffer
}

func newRaceJob(t *testing.T, miners int) *raceJob {
	t.Helper()
	return newQuorumJob(t, miners, miners)
}

// newQuorumJob is a pinned job that pays matches of miners wallets, as many as it may admit.
func newQuorumJob(t *testing.T, matches, miners int) *raceJob {
	t.Helper()
	f := newBondedFake(t)
	j := &raceJob{f: f, race: newRaceEndpoint(t, f.node), logs: &bytes.Buffer{}}
	log := zerolog.New(j.logs).Level(zerolog.DebugLevel)
	env, wallet := f.key("CLIENT")
	network := f.sonicConfig()
	network.SignerEnv = env
	chain, err := OpenChain(t.Context(), &models.MarketplaceConfig{Sonic: network, Rewards: &models.RewardConfig{MaximumPerRun: "50 S", MaximumGasPerRun: "1 S"}}, log, sonic.MarketplaceFactory{})
	require.NoError(t, err)
	t.Cleanup(chain.Close)
	j.client, j.wallet = chain.(*marketplace), wallet
	for i := range miners {
		cfg, address := f.minerConfig("MINER" + string(rune('A'+i)))
		chain, err := MinerChain(t.Context(), cfg, log, sonic.MarketplaceFactory{})
		require.NoError(t, err)
		t.Cleanup(chain.Close)
		j.miners, j.wallets = append(j.miners, chain.(*marketplace)), append(j.wallets, address)
	}
	spec := marketapi.JobCommitment{Reward: sonictest.Wei(10), Matches: uint8(matches), MaximumMiners: uint8(miners), Timeout: raceTimeoutSeconds, Attempt: 1,
		ExpiresAt: uint64(time.Now().Add(raceLifetime).Unix()), Run: common.HexToHash(raceRunID), Task: common.HexToHash("0x7a"),
		Recipe: common.HexToHash("0x7f"), Policy: common.HexToHash("0x70")}
	id, _, err := j.client.client.OpenJob(sonic.WithBudget(t.Context(), raceRunID, j.client.rewardBudget), spec)
	require.NoError(t, err)
	j.id = common.HexToHash(id)
	return j
}

// reveal has every miner claim, be confirmed, commit and reveal digest.
func (j *raceJob) reveal(t *testing.T, digest common.Hash) {
	t.Helper()
	for i, miner := range j.miners {
		require.NoError(t, miner.Claim(t.Context(), j.id.Hex()))
		require.NoError(t, j.client.Confirm(t.Context(), j.id.Hex(), j.wallets[i].Hex()))
	}
	for _, miner := range j.miners {
		require.NoError(t, miner.Commit(t.Context(), j.id.Hex(), digest, common.HexToHash(raceSalt)))
	}
	for _, miner := range j.miners {
		require.NoError(t, miner.Reveal(t.Context(), j.id.Hex(), digest, common.HexToHash(raceSalt)))
	}
}

// accepts counts the accept transactions the chain mined.
func (j *raceJob) accepts() int {
	count := 0
	for _, method := range j.f.node.Methods() {
		if method == "market.accept" {
			count++
		}
	}
	return count
}

func (j *raceJob) settlement(t *testing.T) (string, [32]byte) {
	t.Helper()
	status, paid, err := j.client.Settlement(t.Context(), j.id.Hex())
	require.NoError(t, err)
	return status, paid
}

func (j *raceJob) opened(t *testing.T) [][32]byte {
	t.Helper()
	ids, err := j.client.client.OpenedJobs(t.Context())
	require.NoError(t, err)
	if ids == nil {
		return nil
	}
	hashes := make([][32]byte, len(ids))
	for i, id := range ids {
		hashes[i] = common.HexToHash(id)
	}
	return hashes
}

func TestAnAcceptanceTheOtherPartyAlreadyMadeSendsNothingAndIsSuccess(t *testing.T) {
	for _, first := range []string{"client", "miner"} {
		t.Run(first+" first", func(t *testing.T) {
			j := newRaceJob(t, 1)
			digest := common.HexToHash(raceDigest)
			j.reveal(t, digest)
			require.Len(t, j.opened(t), 1)
			winner, loser := j.client, j.miners[0]
			loserWallet := j.wallets[0]
			if first == "miner" {
				winner, loser, loserWallet = j.miners[0], j.client, j.wallet
			}
			require.NoError(t, winner.Accept(t.Context(), j.id.Hex(), digest))
			before := j.race.sentBy(loserWallet)
			require.NoError(t, loser.Accept(t.Context(), j.id.Hex(), digest), "the job is paid with this digest")
			require.Equal(t, before, j.race.sentBy(loserWallet), "the read before sending finds the job settled: no transaction, no gas charged")
			require.Equal(t, 1, j.accepts())
			status, paid := j.settlement(t)
			require.Equal(t, jobStatusAccepted, status)
			require.Equal(t, [32]byte(digest), paid)
			require.Empty(t, j.opened(t), "the client's opened record is gone whoever settled")
			require.Contains(t, j.logs.String(), `"sent":false`)
			require.Contains(t, j.logs.String(), settledByOtherPartyMessage)
		})
	}
}

func TestAnAcceptanceThatLosesTheRaceToTheOtherPartyIsSuccess(t *testing.T) {
	for _, loser := range []string{"client", "miner"} {
		t.Run(loser+" loses", func(t *testing.T) {
			j := newRaceJob(t, 1)
			digest := common.HexToHash(raceDigest)
			j.reveal(t, digest)
			slow, fast, slowWallet := j.client, j.miners[0], j.wallet
			if loser == "miner" {
				slow, fast, slowWallet = j.miners[0], j.client, j.wallets[0]
			}
			landed := make(chan error, 1)
			j.race.arm(slowWallet, func() { landed <- fast.Accept(t.Context(), j.id.Hex(), digest) })
			before := j.race.sentBy(slowWallet)
			require.NoError(t, slow.Accept(t.Context(), j.id.Hex(), digest), "the reverted acceptance finds the job paid with its digest")
			require.NoError(t, <-landed)
			require.Equal(t, before+1, j.race.sentBy(slowWallet), "the losing transaction was sent and reverted")
			require.Equal(t, 1, j.accepts(), "exactly one payout")
			require.Empty(t, j.opened(t))
			require.Contains(t, j.logs.String(), `"sent":true`)
			require.Contains(t, j.logs.String(), settledByOtherPartyMessage)
			require.NotContains(t, j.logs.String(), `"level":"warn"`)
			require.NotContains(t, j.logs.String(), `"level":"error"`)
		})
	}
}

func TestAnAcceptanceThatLosesToAnotherDigestStaysAFailure(t *testing.T) {
	j := newRaceJob(t, 1)
	digest := common.HexToHash(raceDigest)
	j.reveal(t, digest)
	// The miner revealed digest; the client asks for another that the chain never pays.
	err := j.client.Accept(t.Context(), j.id.Hex(), common.HexToHash(raceOtherDigest))
	require.ErrorIs(t, err, sonic.ErrRejectedEstimate)
	require.NoError(t, j.miners[0].Accept(t.Context(), j.id.Hex(), digest))
	err = j.client.Accept(t.Context(), j.id.Hex(), common.HexToHash(raceOtherDigest))
	require.ErrorContains(t, err, "is accepted, not open", "a job paid with another digest is no success")
	require.NotContains(t, j.logs.String(), settledByOtherPartyMessage)
}

func TestAGenuineAcceptanceFailureOnAnOpenJobIsReported(t *testing.T) {
	j := newRaceJob(t, 1)
	digest := common.HexToHash(raceDigest)
	j.reveal(t, digest)
	j.f.node.Fail("market.accept")
	before := j.race.sentBy(j.wallets[0])
	err := j.miners[0].Accept(t.Context(), j.id.Hex(), digest)
	require.ErrorIs(t, err, sonic.ErrRejectedEstimate, "the refusal is returned as it was")
	require.Equal(t, before, j.race.sentBy(j.wallets[0]))
	require.Len(t, j.opened(t), 1, "an open job keeps its record")
	require.NotContains(t, j.logs.String(), settledByOtherPartyMessage)
	j.f.node.Fail("")
	status, _ := j.settlement(t)
	require.Equal(t, jobStatusOpen, status)
}

func TestTheClientDropsTheOpenedRecordOfAJobItsMinerSettled(t *testing.T) {
	j := newRaceJob(t, 1)
	digest := common.HexToHash(raceDigest)
	j.reveal(t, digest)
	require.NoError(t, j.miners[0].Accept(t.Context(), j.id.Hex(), digest))
	before := j.race.sentBy(j.wallet)
	r := &round{chain: j.client, job: Work{JobID: j.id.Hex()}, log: zerolog.Nop()}
	require.NoError(t, r.awaitPayment(t.Context(), digest))
	require.Equal(t, before, j.race.sentBy(j.wallet), "the client sends nothing for a job its miner settled")
	require.Empty(t, j.opened(t), "nothing stays journaled as opened until the next run")
	require.Equal(t, 1, j.accepts())
}

// On a real chain the other party's acceptance usually lands before the loser's estimate, which refuses it: nothing
// is signed, and the log must not say that a transaction was sent.
func TestAnAcceptanceRefusedAtItsEstimateIsLoggedAsNotSent(t *testing.T) {
	j := newRaceJob(t, 1)
	digest := common.HexToHash(raceDigest)
	j.reveal(t, digest)
	landed := make(chan error, 1)
	j.race.armOn(estimateGasMethod, j.wallets[0], func() { landed <- j.client.Accept(t.Context(), j.id.Hex(), digest) })
	before := j.race.sentBy(j.wallets[0])
	require.NoError(t, j.miners[0].Accept(t.Context(), j.id.Hex(), digest))
	require.NoError(t, <-landed)
	require.Equal(t, before, j.race.sentBy(j.wallets[0]), "the refused estimate signed nothing")
	require.Equal(t, 1, j.accepts())
	require.Contains(t, j.logs.String(), settledByOtherPartyMessage)
	require.Contains(t, j.logs.String(), `"sent":false`)
	require.NotContains(t, j.logs.String(), `"sent":true`)
}

// A bonded job is settled once it is challengeable with the digest, and its client keeps the job's opened record:
// the client's duty finds its bonded jobs through it, to finalize, refund or appeal them.
func TestAChallengeableBondedJobIsSettledAndKeepsItsOpenedRecord(t *testing.T) {
	j := newRaceJob(t, 1)
	digest := common.HexToHash(raceDigest)
	j.f.node.Deposit(j.wallets[0], sonictest.Wei(100))
	j.f.node.AddJob(sonictest.JobOptions{ID: j.id, Client: j.wallet, Miners: []common.Address{j.wallets[0]}, Reward: (*hexutil.Big)(sonictest.Wei(10)),
		Status: sonictest.StatusChallengeable, Result: digest, DisclosedAgo: 60})
	require.Len(t, j.opened(t), 1)
	before := j.race.sentBy(j.wallet)
	require.NoError(t, j.client.Accept(t.Context(), j.id.Hex(), digest), "challengeable with this digest is settled")
	require.NoError(t, j.miners[0].Accept(t.Context(), j.id.Hex(), digest))
	require.ErrorContains(t, j.client.Accept(t.Context(), j.id.Hex(), common.HexToHash(raceOtherDigest)), "is challengeable, not open")
	r := &round{chain: j.client, job: Work{JobID: j.id.Hex(), Terms: Offer{IsBonded: true}}, log: zerolog.Nop()}
	require.NoError(t, r.awaitPayment(t.Context(), digest))
	require.Equal(t, before, j.race.sentBy(j.wallet), "nothing is sent for a settled job")
	require.Len(t, j.opened(t), 1, "a bonded job stays journaled until it is final")
}
