//go:build !tinygo && !windows

package sonic

import (
	"context"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

var (
	marketAddress     = common.HexToAddress("0x0123")
	escrowAddress     = common.HexToAddress("0x0456")
	reputationAddress = common.HexToAddress("0x0789")
	stakeAddress      = common.HexToAddress("0x0a11")
	juryAddress       = common.HexToAddress("0x0b22")
	jobHash           = common.HexToHash("0xbeef")
)

type sonicNode struct {
	t                                                 *testing.T
	submissions, pages                                atomic.Int32
	ambiguous, failed                                 atomic.Bool
	reject                                            atomic.Value
	lastTx                                            atomic.Pointer[types.Transaction]
	missingReceipt, dropped, removedEvent, unknownJob atomic.Bool
}

func (n *sonicNode) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Method string
		ID     int
		Params []json.RawMessage
	}
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		n.t.Error(err)
		return
	}
	if n.reject.Load() == request.Method {
		http.Error(w, "RPC secret", http.StatusBadGateway)
		return
	}
	var result any
	header := &types.Header{Number: big.NewInt(512), Difficulty: big.NewInt(1)}
	switch request.Method {
	case "eth_chainId":
		result = "0x92"
	case "eth_call":
		var msg struct{ Input string }
		if err := json.Unmarshal(request.Params[0], &msg); err != nil {
			n.t.Error(err)
			return
		}
		result = n.call(msg.Input)
	case "eth_getBlockByNumber":
		result = header
	case "eth_getLogs":
		page := n.pages.Add(1)
		events := []types.Log{}
		if page == 1 {
			abi, err := bindings.MarketplaceMetaData.ParseABI()
			if err != nil {
				n.t.Error(err)
				return
			}
			topic := abi.Events[bindings.MarketplaceJobOpenedEventName].ID
			events = append(events, types.Log{Address: marketAddress, Topics: []common.Hash{topic, jobHash, {}, {}}, BlockNumber: 1, Data: []byte{}, Removed: n.removedEvent.Load()})
		}
		result = events
	case "eth_gasPrice":
		result = "0xa"
	case "eth_getCode":
		result = "0x1234"
	case "eth_estimateGas":
		result = "0xc350"
	case "eth_getTransactionCount":
		// The pending count holds every submission; a dropped one never used its nonce on chain.
		count := uint64(n.submissions.Load())
		if string(request.Params[1]) != `"pending"` && n.dropped.Load() && count > 0 {
			count--
		}
		result = hexutil.EncodeUint64(count)
	case "eth_sendRawTransaction":
		var wire hexutil.Bytes
		if err := json.Unmarshal(request.Params[0], &wire); err != nil {
			n.t.Error(err)
			return
		}
		var tx types.Transaction
		if err := tx.UnmarshalBinary(wire); err != nil {
			n.t.Error(err)
			return
		}
		n.lastTx.Store(&tx)
		n.submissions.Add(1)
		if n.ambiguous.Swap(false) {
			http.Error(w, "private credential in RPC response", http.StatusBadGateway)
			return
		}
		result = tx.Hash()
	case "eth_getTransactionByHash":
		if !n.dropped.Load() {
			result = n.lastTx.Load()
		}
	case "eth_getTransactionReceipt":
		if n.missingReceipt.Swap(false) {
			break
		}
		var hash common.Hash
		if err := json.Unmarshal(request.Params[0], &hash); err != nil {
			n.t.Error(err)
			return
		}
		status := uint64(types.ReceiptStatusSuccessful)
		if n.failed.Load() {
			status = types.ReceiptStatusFailed
		}
		result = &types.Receipt{TxHash: hash, BlockHash: header.Hash(), BlockNumber: header.Number, Status: status, Logs: []*types.Log{}}
	default:
		n.t.Errorf("unexpected RPC %s", request.Method)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": request.ID, "result": result}); err != nil {
		n.t.Error(err)
	}
}

func (n *sonicNode) call(input string) string {
	abi, _ := bindings.MarketplaceMetaData.ParseABI()
	rewards, _ := bindings.EscrowMetaData.ParseABI()
	history, _ := bindings.ReputationMetaData.ParseABI()
	data := common.FromHex(input)
	method, err := abi.MethodById(data)
	if err != nil {
		method, err = rewards.MethodById(data)
	}
	if err != nil {
		method, err = history.MethodById(data)
	}
	if err != nil {
		vault, _ := bindings.StakeMetaData.ParseABI()
		method, err = vault.MethodById(data)
	}
	if err != nil {
		court, _ := bindings.JuryMetaData.ParseABI()
		method, err = court.MethodById(data)
	}
	if err != nil {
		n.t.Error(err)
		return ""
	}
	if n.reject.Load() == method.Name {
		return "0x"
	}
	var value any
	switch method.Name {
	case "escrow":
		value = escrowAddress
	case "reputation":
		value = reputationAddress
	case "minerHistory":
		value = bindings.ReputationHistoryStats{CompletedTasks: 95, Score: 12}
	case "clientHistory":
		value = bindings.ReputationHistoryStats{CompletedTasks: 40, Score: 34}
	case "clientActivity":
		output, err := method.Outputs.Pack(uint64(3), uint64(1), uint64(2))
		require.NoError(n.t, err)
		return hexutil.Encode(output)
	case "credits":
		value = big.NewInt(19)
	case "isFunded":
		value = true
	case "getJob":
		status := uint8(1)
		if n.unknownJob.Load() {
			status = 0
		}
		value = bindings.DispatMarketplaceJob{Spec: JobSpec{Matches: 2, Reward: big.NewInt(21)}, Status: status}
	case "getAssignment":
		value = Assignment{Phase: 2, Deadline: 500}
	case "isDisclosable", "isAcceptable":
		value = true
	case "getRound":
		if len(method.Inputs) == 2 {
			value = JuryRound{Seed: [32]byte{7}}
			break
		}
		output, err := method.Outputs.Pack([]common.Address{marketAddress}, []common.Address{}, true)
		require.NoError(n.t, err)
		return hexutil.Encode(output)
	case "contributions":
		value = big.NewInt(7)
	case "COMMISSION_BPS":
		value = big.NewInt(3500)
	case "stake":
		value = stakeAddress
	case "jury":
		value = juryAddress
	case "free", "locked", "unbonding", "jurorBond", "seatLocked", "MINIMUM_JUROR_BOND", "stakeFor", "releasingBond":
		value = big.NewInt(int64(len(method.Name)))
	case "jurorFee":
		value = big.NewInt(100)
	case "unbondingAt", "UNBONDING_SECONDS", "disclosedAt", "releaseAt", "JUROR_RELEASE_SECONDS":
		value = uint64(len(method.Name))
	case "JURY_SIZE":
		value = uint8(5)
	case "APPEAL_SIZE":
		value = uint8(11)
	case "voteCommitment":
		value = common.HexToHash("0xc0")
	case "getCase":
		value = Case{Phase: uint8(CaseVoting), Fee: big.NewInt(100), CreatedBlock: 9}
	case "bondBefore":
		value = big.NewInt(3000)
	case "getSeats":
		value = []bindings.DispatJurySeat{{Juror: marketAddress, Locked: big.NewInt(1100)}, {Juror: marketAddress, Locked: big.NewInt(1100)}}
	default:
		n.t.Errorf("unexpected contract method %s", method.Name)
		return ""
	}
	output, err := method.Outputs.Pack(value)
	if err != nil {
		n.t.Error(err)
		return ""
	}
	return hexutil.Encode(output)
}

func setupClient(t *testing.T) (*Client, *sonicNode) {
	t.Helper()
	node := &sonicNode{t: t}
	server := httptest.NewServer(node)
	t.Cleanup(server.Close)
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	t.Setenv("SONIC_TEST_RPC", server.URL)
	t.Setenv("SONIC_TEST_KEY", hexutil.Encode(crypto.FromECDSA(key)))
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0700))
	c, err := NewClient(t.Context(), Config{Marketplace: marketAddress.Hex(), ChainID: 146, RPCEnv: "SONIC_TEST_RPC", SignerEnv: "SONIC_TEST_KEY", JournalDir: dir, MaximumGasWei: big.NewInt(1000000)})
	require.NoError(t, err)
	t.Cleanup(c.Close)
	return c, node
}

func TestRecentJobsResumeAndAccount(t *testing.T) {
	c, node := setupClient(t)
	ctx := t.Context()
	jobs, err := c.Jobs(ctx)
	require.NoError(t, err)
	require.Len(t, jobs, 1)
	require.Equal(t, jobHash.Hex(), jobs[0].ID)
	require.Equal(t, "open", jobs[0].Status)
	require.Equal(t, big.NewInt(21), jobs[0].RewardWei)
	require.Equal(t, int32(3), node.pages.Load())
	again, err := c.Jobs(ctx)
	require.NoError(t, err)
	require.Equal(t, jobs, again)
	require.Equal(t, int32(3), node.pages.Load())
	account, err := c.Account(ctx, "")
	require.NoError(t, err)
	require.Equal(t, uint8(12), account.MinerScore)
	require.Equal(t, uint64(95), account.CompletedTasks)
	require.Equal(t, uint8(34), account.ClientScore)
	require.Equal(t, big.NewInt(19), account.CreditWei)
	ok, err := c.IsFunded(ctx, jobHash)
	require.NoError(t, err)
	require.True(t, ok)
	assignment, err := c.Assignment(ctx, jobHash, account.Address)
	require.NoError(t, err)
	require.Equal(t, uint64(500), assignment.Deadline)
}

func TestAmbiguousFundingReconcilesOriginalHash(t *testing.T) {
	c, node := setupClient(t)
	ctx := t.Context()
	node.ambiguous.Store(true)
	hash, err := c.Fund(ctx, jobHash.Hex(), big.NewInt(1))
	require.ErrorContains(t, err, "unresolved")
	require.NotContains(t, err.Error(), "private credential")
	// Unmined as far as the node says, the funding may still land: nothing else is sent meanwhile.
	node.missingReceipt.Store(true)
	_, err = c.Withdraw(ctx, "")
	require.ErrorContains(t, err, "different pending")
	previous, err := c.Fund(ctx, jobHash.Hex(), big.NewInt(1))
	require.NoError(t, err)
	require.Equal(t, hash, previous)
	require.Equal(t, int32(1), node.submissions.Load())
	node.failed.Store(true)
	_, err = c.Refund(ctx, jobHash.Hex())
	require.ErrorContains(t, err, "reverted")
	node.failed.Store(false)
	_, err = c.Withdraw(ctx, "")
	require.NoError(t, err)
	require.Equal(t, int32(3), node.submissions.Load())
}

func TestSignedLifecycle(t *testing.T) {
	c, node := setupClient(t)
	ctx := t.Context()
	id, hash, err := c.OpenJob(ctx, JobSpec{Reward: big.NewInt(0)})
	require.NoError(t, err)
	require.NotEmpty(t, id)
	require.NotEmpty(t, hash)
	result := Result{JobID: jobHash, Digest: common.HexToHash("0xaa"), Salt: common.HexToHash("0xbb")}
	check := func(_ string, err error) { t.Helper(); require.NoError(t, err) }
	check(c.Claim(ctx, jobHash))
	check(c.Confirm(ctx, jobHash, marketAddress.Hex()))
	check(c.CommitResult(ctx, result))
	check(c.Seal(ctx, jobHash))
	check(c.Reveal(ctx, result))
	check(c.Accept(ctx, jobHash, result.Digest))
	check(c.ReleaseClaim(ctx, jobHash))
	check(c.TimeoutAssignment(ctx, jobHash, marketAddress.Hex()))
	check(c.Cancel(ctx, jobHash))
	check(c.Expire(ctx, jobHash))
	require.Equal(t, int32(11), node.submissions.Load())
}

func TestClientRefusesUnsafeConfiguration(t *testing.T) {
	c, node := setupClient(t)
	ctx := t.Context()
	cfg := c.cfg
	cfg.ChainID++
	_, err := NewClient(ctx, cfg)
	require.ErrorContains(t, err, "chain ID")
	t.Setenv(cfg.RPCEnv, "http://example.org/token")
	_, err = NewClient(ctx, cfg)
	require.ErrorContains(t, err, "HTTPS")
	_, err = c.Withdraw(ctx, "0x1")
	require.Error(t, err)
	_, err = c.Fund(ctx, "not a hash", nil)
	require.Error(t, err)
	_, err = c.Fund(ctx, jobHash.Hex(), nil)
	require.Error(t, err)
	_, err = c.CommitResult(ctx, Result{})
	require.Error(t, err)
	c.cfg.MaximumGasWei = big.NewInt(1)
	_, err = c.Withdraw(ctx, "")
	require.ErrorContains(t, err, "gas spending limit")
	t.Setenv(cfg.SignerEnv, "bad-key")
	_, err = c.Withdraw(ctx, "")
	require.Error(t, err)
	require.Zero(t, node.submissions.Load())
}

func TestRankedQuotes(t *testing.T) {
	gross := big.NewInt(10000)
	for i, want := range [][]int64{{6500}, {3575, 2925}, {2600, 2275, 1625}} {
		quote, err := Estimate(gross, i+1)
		require.NoError(t, err)
		require.Equal(t, int64(3500), quote.CommissionWei.Int64())
		for rank, expected := range want {
			require.Equal(t, expected, quote.RankedWei[rank].Int64())
		}
	}
	require.Equal(t, "0.00000000000001 S", FormatAmount(gross))
	require.Equal(t, "1 S", FormatAmount(big.NewInt(1e18)))
	_, err := Estimate(gross, 4)
	require.Error(t, err)
	_, err = Estimate(big.NewInt(31), 1)
	require.Error(t, err)
}

func TestSendingBudgetPersistsAcrossClients(t *testing.T) {
	c, node := setupClient(t)
	ctx := WithBudget(t.Context(), "run", big.NewInt(3))
	_, err := c.Fund(ctx, jobHash.Hex(), big.NewInt(4))
	require.ErrorContains(t, err, "run budget")
	_, err = c.Fund(ctx, jobHash.Hex(), big.NewInt(3))
	require.NoError(t, err)
	other, err := NewClient(ctx, c.cfg)
	require.NoError(t, err)
	defer other.Close()
	_, err = other.Fund(ctx, jobHash.Hex(), big.NewInt(1))
	require.ErrorContains(t, err, "run budget")
	_, err = other.ReportFailure(ctx, jobHash, jobHash)
	require.NoError(t, err)
	_, err = other.Cancel(ctx, jobHash)
	require.ErrorContains(t, err, "gas spending limit")
	require.Equal(t, int32(2), node.submissions.Load())
	_, err = other.Cancel(WithBudget(t.Context(), "", nil), jobHash)
	require.ErrorContains(t, err, "fixed run")
}

func TestJournalRefusesStaleOrUnsafeState(t *testing.T) {
	c, node := setupClient(t)
	ctx := t.Context()
	path, err := c.journalPath(c.market.Hex() + ".events")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte("malformed"), 0600))
	_, err = c.Jobs(ctx)
	require.ErrorContains(t, err, "reconciled")
	require.NoError(t, os.WriteFile(path, []byte(`{"Height":1000}`), 0600))
	_, err = c.Jobs(ctx)
	require.NoError(t, err)
	require.Equal(t, int32(3), node.pages.Load())
	owner, err := c.wallet("")
	require.NoError(t, err)
	path, err = c.journalPath(owner.Hex() + ".pending")
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte("malformed"), 0600))
	_, err = c.Cancel(ctx, jobHash)
	require.ErrorContains(t, err, "invalid signed transaction")
	require.NoError(t, os.Chmod(c.cfg.JournalDir, 0755))
	_, err = c.Fund(ctx, jobHash.Hex(), big.NewInt(1))
	require.ErrorContains(t, err, "private owner-only")
	require.Zero(t, node.submissions.Load())
}

func TestUnsafeRequestsNeverSign(t *testing.T) {
	c, node := setupClient(t)
	ctx := t.Context()
	_, err := c.Account(ctx, "0x1")
	require.Error(t, err)
	_, err = c.Job(ctx, common.Hash{}.Hex())
	require.Error(t, err)
	_, err = c.Refund(ctx, "not a hash")
	require.Error(t, err)
	_, _, err = c.OpenJob(ctx, JobSpec{})
	require.Error(t, err)
	_, err = c.Confirm(ctx, jobHash, "0x1")
	require.Error(t, err)
	_, err = c.Assignment(ctx, jobHash, "0x1")
	require.Error(t, err)
	_, err = c.TimeoutAssignment(ctx, jobHash, "0x1")
	require.Error(t, err)
	c.cfg.MaximumGasWei = nil
	_, err = c.Cancel(ctx, jobHash)
	require.Error(t, err)
	t.Setenv(c.cfg.SignerEnv, "bad-key")
	_, _, err = c.OpenJob(ctx, JobSpec{})
	require.Error(t, err)
	_, err = c.CommitResult(ctx, Result{Salt: jobHash, Digest: jobHash})
	require.Error(t, err)
	require.Zero(t, node.submissions.Load())
}

func TestConservativeMinerPricing(t *testing.T) {
	for i, want := range []int64{64, 28, 16} {
		amount, err := MinimumShare(big.NewInt(99), i+1)
		require.NoError(t, err)
		require.Equal(t, want, amount.Int64())
	}
	_, err := MinimumShare(big.NewInt(1), 3)
	require.Error(t, err)
}

func TestProposalProofBindsGitIdentityAndOfferToClaimant(t *testing.T) {
	client, _ := setupClient(t)
	address, err := client.wallet("")
	require.NoError(t, err)
	signature, err := client.SignProposal("offer", "alice", "key")
	require.NoError(t, err)
	require.True(t, IsValidProposal("offer", "alice", "key", address.Hex(), signature))
	require.False(t, IsValidProposal("forged", "alice", "key", address.Hex(), signature))
	require.False(t, IsValidProposal("offer", "bob", "key", address.Hex(), signature))
	require.False(t, IsValidProposal("offer", "alice", "stolen", address.Hex(), signature))
	require.False(t, IsValidProposal("offer", "alice", "key", marketAddress.Hex(), signature))
	require.False(t, IsValidProposal("offer", "alice", "key", address.Hex(), signature[1:]))
	require.False(t, IsValidProposal("offer", "alice", "key", address.Hex(), signature[:128]+"ff"))
	require.False(t, IsValidProposal("offer", "alice", "key", address.Hex(), signature[:128]+"!!"))
	t.Setenv("SONIC_TEST_KEY", "")
	_, err = client.SignProposal("offer", "alice", "key")
	require.Error(t, err)
}

func TestConcurrentShardsQueueForOneSigner(t *testing.T) {
	c, node := setupClient(t)
	const count = 8
	clients := []*Client{c}
	for i := 1; i < count; i++ {
		worker, err := NewClient(t.Context(), c.cfg)
		require.NoError(t, err)
		t.Cleanup(worker.Close)
		clients = append(clients, worker)
	}
	ready := make(chan struct{})
	done := make(chan error, count)
	for i, worker := range clients {
		go func() {
			<-ready
			_, err := worker.Fund(t.Context(), common.BytesToHash([]byte{byte(i + 1)}).Hex(), big.NewInt(32))
			done <- err
		}()
	}
	close(ready)
	for range count {
		require.NoError(t, <-done)
	}
	require.Equal(t, int32(count), node.submissions.Load())
}

func TestGasOnlyRefundAfterPaidFunding(t *testing.T) {
	c, _ := setupClient(t)
	_, err := c.Fund(WithBudget(t.Context(), "run", big.NewInt(32)), jobHash.Hex(), big.NewInt(32))
	require.NoError(t, err)
	_, err = c.Refund(WithBudget(t.Context(), "run", nil), jobHash.Hex())
	require.NoError(t, err)
}

func TestRefundReconcilesUncertainExpiryOnlyForSameJob(t *testing.T) {
	c, node := setupClient(t)
	node.ambiguous.Store(true)
	_, err := c.Expire(t.Context(), jobHash)
	require.ErrorContains(t, err, "unresolved")
	node.missingReceipt.Store(true)
	_, err = c.Refund(t.Context(), common.HexToHash("0x9876").Hex())
	require.ErrorContains(t, err, "different pending")
	_, err = c.Refund(t.Context(), jobHash.Hex())
	require.NoError(t, err)
	require.Equal(t, int32(2), node.submissions.Load())
}

func TestRPCFailuresLeaveAuthorizationAndCursorIntact(t *testing.T) {
	c, node := setupClient(t)
	ctx := t.Context()
	for _, method := range []string{"escrow", "reputation"} {
		node.reject.Store(method)
		_, err := NewClient(ctx, c.cfg)
		require.ErrorContains(t, err, "escrow and reputation")
	}
	for _, method := range []string{"minerHistory", "clientHistory", "clientActivity", "credits"} {
		node.reject.Store(method)
		_, err := c.Account(ctx, "")
		require.ErrorContains(t, err, "contract read failed")
	}
	for _, method := range []string{"eth_getBlockByNumber", "eth_getLogs", "getJob"} {
		node.reject.Store(method)
		_, err := c.Jobs(ctx)
		require.Error(t, err)
		require.NotContains(t, err.Error(), "RPC secret")
	}
	node.reject.Store("eth_estimateGas")
	_, err := c.Cancel(ctx, jobHash)
	require.ErrorIs(t, err, ErrEndpointUnavailable, "a gateway failure is no refusal by the contract")
	require.NotErrorIs(t, err, ErrRejectedEstimate)
	require.NotContains(t, err.Error(), "RPC secret")
	require.Zero(t, node.submissions.Load())
	node.reject.Store("eth_getTransactionReceipt")
	node.ambiguous.Store(true)
	_, err = c.Cancel(ctx, jobHash)
	require.ErrorContains(t, err, "unresolved")
	_, err = c.Cancel(ctx, jobHash)
	require.ErrorContains(t, err, "unresolved")
	node.reject.Store("")
	_, err = c.Cancel(ctx, jobHash)
	require.NoError(t, err)
	require.Equal(t, int32(1), node.submissions.Load())
}

func TestJournalCancellationMalformedReceiptsAndPaths(t *testing.T) {
	c, _ := setupClient(t)
	ctx := t.Context()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("XDG_CONFIG_HOME", tmp)
	c.cfg.JournalDir = ""
	path, err := c.journalPath("local")
	require.NoError(t, err)
	require.True(t, filepath.IsAbs(path))
	require.False(t, isMinedReceipt(jobHash, nil))
	require.False(t, isMinedReceipt(jobHash, &types.Receipt{TxHash: jobHash, BlockNumber: big.NewInt(1)}), "a receipt without its block")
	require.True(t, isMinedReceipt(jobHash, &types.Receipt{TxHash: jobHash, BlockHash: jobHash, BlockNumber: big.NewInt(1)}))
	require.Error(t, syncJournal(filepath.Join(path, "missing", "test")))
	file, err := os.Create(path)
	require.NoError(t, err)
	defer file.Close()
	require.NoError(t, lockJournal(ctx, file))
	other, err := os.Open(path)
	require.NoError(t, err)
	defer other.Close()
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, lockJournal(cancelled, other), context.Canceled)
	timeout, stop := context.WithTimeout(ctx, 10*time.Millisecond)
	defer stop()
	require.ErrorIs(t, lockJournal(timeout, other), context.DeadlineExceeded)
	c.cfg.JournalDir = path
	_, err = c.Jobs(ctx)
	require.Error(t, err)
	_, err = c.Cancel(ctx, jobHash)
	require.Error(t, err)
}

func TestCommitJournalsTheSaltUntilTheRevealAcrossRestarts(t *testing.T) {
	c, _ := setupClient(t)
	ctx := t.Context()
	result := Result{JobID: jobHash, Digest: common.HexToHash("0xaa"), Salt: common.HexToHash("0xbb")}
	_, err := c.CommitResult(ctx, result)
	require.NoError(t, err)
	restarted, err := NewClient(ctx, c.cfg)
	require.NoError(t, err)
	t.Cleanup(restarted.Close)
	pending, err := restarted.PendingReveals(t.Context())
	require.NoError(t, err)
	require.Equal(t, []Result{result}, pending, "a restarted miner still knows its salt")
	_, err = restarted.Reveal(ctx, result)
	require.NoError(t, err)
	pending, err = c.PendingReveals(t.Context())
	require.NoError(t, err)
	require.Empty(t, pending)
	id, _, err := c.OpenJob(ctx, JobSpec{Reward: big.NewInt(0), ExpiresAt: 99})
	require.NoError(t, err)
	opened, err := restarted.OpenedJobs(t.Context())
	require.NoError(t, err)
	require.Len(t, opened, 1)
	require.Equal(t, id, common.Hash(opened[0]).Hex())
	require.NoError(t, c.ForgetOpened(t.Context(), opened[0]))
	opened, err = c.OpenedJobs(t.Context())
	require.NoError(t, err)
	require.Empty(t, opened)
	path, err := c.recordPath(jobHash, revealRecordSuffix)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, []byte("{}"), 0600))
	_, err = c.PendingReveals(t.Context())
	require.ErrorContains(t, err, "nonzero digest")
}

func TestSettlementReadsAndClientActions(t *testing.T) {
	c, node := setupClient(t)
	ctx := t.Context()
	disclosable, err := c.IsDisclosable(ctx, jobHash)
	require.NoError(t, err)
	require.True(t, disclosable)
	acceptable, err := c.IsAcceptable(ctx, jobHash, common.HexToHash("0xaa"))
	require.NoError(t, err)
	require.True(t, acceptable)
	active, err := c.ActiveMiners(ctx, jobHash)
	require.NoError(t, err)
	require.Equal(t, []string{marketAddress.Hex()}, active)
	deposit, err := c.Contribution(ctx, jobHash)
	require.NoError(t, err)
	require.Equal(t, big.NewInt(7), deposit)
	fee, err := c.CommissionBasisPoints(ctx)
	require.NoError(t, err)
	require.Equal(t, big.NewInt(3500), fee)
	address, err := c.Address()
	require.NoError(t, err)
	require.True(t, common.IsHexAddress(address))
	_, err = c.ExcuseFailure(ctx, jobHash, marketAddress.Hex())
	require.NoError(t, err)
	_, err = c.ExcuseFailure(ctx, jobHash, "not an address")
	require.ErrorContains(t, err, "address")
	_, err = c.WithdrawFunding(ctx, jobHash)
	require.NoError(t, err)
	_, err = c.RecordDisagreement(ctx, jobHash)
	require.NoError(t, err)
	_, err = c.Dispute(ctx, jobHash, marketAddress.Hex(), [32]byte{1})
	require.NoError(t, err)
	_, err = c.Dispute(ctx, jobHash, "", [32]byte{1})
	require.ErrorContains(t, err, "address")
	committed, err := c.Commitments(ctx, jobHash)
	require.NoError(t, err)
	require.Zero(t, committed)
	require.Equal(t, int32(4), node.submissions.Load())
	node.unknownJob.Store(true)
	_, err = c.Job(ctx, jobHash.Hex())
	require.ErrorIs(t, err, ErrUnknownJob)
}
