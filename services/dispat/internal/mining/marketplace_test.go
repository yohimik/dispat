//go:build !tinygo && !windows

package mining

import (
	"context"
	"errors"
	"math"
	"math/big"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

// This loopback RPC answers reads and estimates only. No signed transfer is
// accepted. The claim and settlement tests exercise the real generated ABI.
type marketCall struct {
	To    common.Address
	Input hexutil.Bytes
	Value *hexutil.Big
}

type marketView struct {
	job            bindings.DispatMarketplaceJob
	assignment     bindings.DispatVerificationAssignment
	funded         bool
	completed      uint64
	reject         string
	clientDisputes uint64
	// Zero means the deployed 35%.
	commissionBasisPoints int64
}

type marketRPC struct {
	view      atomic.Value
	estimates chan marketCall
	contracts map[common.Address]*abi.ABI
}

func (*marketRPC) ChainId() hexutil.Uint64                                   { return 146 }
func (*marketRPC) GasPrice() hexutil.Uint64                                  { return 10 }
func (*marketRPC) GetTransactionCount(common.Address, string) hexutil.Uint64 { return 0 }
func (*marketRPC) GetCode(common.Address, string) hexutil.Bytes              { return []byte{1} }
func (*marketRPC) GetBlockByNumber(string, bool) *types.Header {
	return &types.Header{Number: big.NewInt(50), Difficulty: big.NewInt(1)}
}
func (s *marketRPC) EstimateGas(call marketCall) (hexutil.Uint64, error) {
	s.estimates <- call
	if s.view.Load().(marketView).reject == "estimate" {
		return 0, errors.New("stale job")
	}
	return 50000, nil
}

func (s *marketRPC) Call(call marketCall, _ string) (hexutil.Bytes, error) {
	contract := s.contracts[call.To]
	if contract == nil {
		return nil, errors.New("unexpected contract")
	}
	method, err := contract.MethodById(call.Input)
	if err != nil {
		return nil, err
	}
	state := s.view.Load().(marketView)
	if method.Name == state.reject {
		return nil, errors.New("RPC unavailable")
	}
	var result any
	switch method.Name {
	case "escrow":
		result = common.Address{2}
	case "reputation":
		result = common.Address{3}
	case "getJob":
		result = state.job
	case "getAssignment":
		result = state.assignment
	case "isFunded":
		result = state.funded
	case "minerHistory":
		if state.reject == "miner" && common.BytesToAddress(call.Input[4:]) != state.job.Client {
			return nil, errors.New("miner unavailable")
		}
		result = bindings.ReputationHistoryStats{CompletedTasks: state.completed, Score: 42}
	case "clientHistory":
		result = bindings.ReputationHistoryStats{CompletedTasks: 40, Score: 12}
	case "clientActivity":
		return method.Outputs.Pack(uint64(0), uint64(0), state.clientDisputes)
	case "credits", "contributions":
		result = big.NewInt(0)
	case "isDisclosable":
		result = true
	case "COMMISSION_BPS":
		result = big.NewInt(deployedCommissionBasisPoints)
		if state.commissionBasisPoints != 0 {
			result = big.NewInt(state.commissionBasisPoints)
		}
	default:
		return nil, errors.New("unexpected ABI method")
	}
	return method.Outputs.Pack(result)
}

const deployedCommissionBasisPoints = 3500

type marketFixture struct {
	node           *marketRPC
	work           Work
	view           marketView
	project, miner *marketplace
	wallet         string
}

func newMarketFixture(t *testing.T) marketFixture {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("XDG_CONFIG_HOME", dir)
	work := Work{ID: "partition", Run: "run", Task: "task", JobID: common.Hash{1}.Hex(), Count: 1, Attempt: 1, ExpiresAt: time.Now().Add(time.Hour).Unix(), MinimumCompletedJobs: 100,
		Terms: Offer{Reward: "1 S", TimeoutSeconds: 30, Matches: 2, MaximumMiners: 3, MinimumReputation: 10, ClientScore: 99, MinerScore: 99, EstimatedGas: "0 S"}}
	spec, err := jobSpec(work)
	require.NoError(t, err)
	wireSpec := bindings.MarketTypesJobSpec{
		Run: spec.Run, Task: spec.Task, Partition: spec.Partition, Attempt: spec.Attempt, Recipe: spec.Recipe, Policy: spec.Policy,
		Timeout: spec.Timeout, ExpiresAt: spec.ExpiresAt, MinimumReputation: spec.MinimumReputation, Matches: spec.Matches,
		MaximumMiners: spec.MaximumMiners, Reward: spec.Reward, Bonded: spec.Bonded, StakeMultiple: spec.StakeMultiple,
		ChallengeWindow: spec.ChallengeWindow, DisclosureWindow: spec.DisclosureWindow,
	}
	view := marketView{job: bindings.DispatMarketplaceJob{Spec: wireSpec, Client: common.Address{4}, Status: 1}, assignment: bindings.DispatVerificationAssignment{Phase: 2, Deadline: 1999999999}, funded: true, completed: 100}
	jobs, err := bindings.MarketplaceMetaData.ParseABI()
	require.NoError(t, err)
	escrow, err := bindings.EscrowMetaData.ParseABI()
	require.NoError(t, err)
	history, err := bindings.ReputationMetaData.ParseABI()
	require.NoError(t, err)
	node := &marketRPC{contracts: map[common.Address]*abi.ABI{{1}: jobs, {2}: escrow, {3}: history}, estimates: make(chan marketCall, 16)}
	node.view.Store(view)
	handler := rpc.NewServer()
	require.NoError(t, handler.RegisterName("eth", node))
	t.Cleanup(handler.Stop)
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	t.Setenv("TEST_MARKET_RPC", server.URL)
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	t.Setenv("TEST_MINER_KEY", hexutil.Encode(crypto.FromECDSA(key)))
	wallet := crypto.PubkeyToAddress(key.PublicKey).Hex()
	projectKey, err := crypto.GenerateKey()
	require.NoError(t, err)
	t.Setenv("TEST_PROJECT_KEY", hexutil.Encode(crypto.FromECDSA(projectKey)))
	chain := &models.SonicConfig{ChainID: 146, Marketplace: common.Address{1}.Hex(), RPCEnv: "TEST_MARKET_RPC", SignerEnv: "TEST_PROJECT_KEY"}
	miner, err := MinerChain(t.Context(), &models.MinerConfig{Sonic: chain, SignerEnv: "TEST_MINER_KEY", Economics: &models.MinerEconomics{MaximumGasPerAttempt: "0.000000000000000001 S"}}, zerolog.Nop(), sonic.MarketplaceFactory{})
	require.NoError(t, err)
	t.Cleanup(miner.Close)
	project, err := OpenChain(t.Context(), &models.MarketplaceConfig{Sonic: chain, Rewards: &models.RewardConfig{MaximumPerRun: "0.5 S", MaximumGasPerRun: "1 S", MaximumCommission: "35%"}}, zerolog.Nop(), sonic.MarketplaceFactory{})
	require.NoError(t, err)
	t.Cleanup(project.Close)
	return marketFixture{node: node, work: work, view: view, project: project.(*marketplace), miner: miner.(*marketplace), wallet: wallet}
}

func TestInspectReconcilesSonicTermsAndRejectsUnsafeAssignments(t *testing.T) {
	f := newMarketFixture(t)
	ctx := t.Context()
	offer, wallet, err := f.miner.Inspect(ctx, f.work)
	require.NoError(t, err)
	require.Equal(t, f.wallet, wallet)
	require.Equal(t, 42, offer.MinerScore)
	require.Equal(t, 12, offer.ClientScore)
	require.Equal(t, "0.000000000000000001 S", offer.EstimatedGas)
	p := proposal{Offer: "oid", Name: "worker", Wallet: wallet}
	p.WalletSignature, err = f.miner.signProposal(p, "git-key")
	require.NoError(t, err)
	require.True(t, verifyProposal(p, "git-key", sonic.MarketplaceFactory{}))
	require.False(t, verifyProposal(p, "another-key", sonic.MarketplaceFactory{}))
	for _, tc := range []struct {
		name, reason string
		change       func(*Work, *marketView)
	}{
		{"malformed", invalidWorkError, func(w *Work, _ *marketView) { w.Attempt = 0 }},
		{"wrong recipe", jobCommitmentError, func(w *Work, _ *marketView) { w.Commands = []string{"changed"} }},
		{"unfunded", jobCommitmentError, func(_ *Work, s *marketView) { s.funded = false }},
		{"settled", jobCommitmentError, func(_ *Work, s *marketView) { s.job.Status = 2 }},
		{"self dealing", "own job", func(_ *Work, s *marketView) { s.job.Client = common.HexToAddress(wallet) }},
		{"insufficient history", "insufficient completed", func(_ *Work, s *marketView) { s.completed = 99 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			work, state := f.work, f.view
			tc.change(&work, &state)
			f.node.view.Store(state)
			offer, wallet, err := f.miner.Inspect(ctx, work)
			require.ErrorContains(t, err, tc.reason)
			require.Empty(t, wallet)
			require.Zero(t, offer)
		})
	}
	for _, method := range []string{"getJob", "isFunded", "clientHistory", "clientActivity", "miner"} {
		state := f.view
		state.reject = method
		f.node.view.Store(state)
		_, _, err := f.miner.Inspect(ctx, f.work)
		require.ErrorContains(t, err, "contract read failed", method)
	}
	require.Empty(t, f.node.estimates)
}

func TestAssignmentProofAndHistoryRequireConfirmedChainState(t *testing.T) {
	f := newMarketFixture(t)
	ctx := t.Context()
	verify := func() (int64, error) { return f.miner.verifyAssignment(ctx, f.work.JobID, f.wallet) }
	deadline, err := verify()
	require.NoError(t, err)
	require.Equal(t, int64(f.view.assignment.Deadline), deadline)
	require.NoError(t, verifyMinerHistory(ctx, f.project, f.wallet, 100))
	require.ErrorContains(t, verifyMinerHistory(ctx, f.project, f.wallet, 101), "insufficient")
	for _, phase := range []uint8{0, 1, 3, 4, 5, 6} {
		state := f.view
		state.assignment.Phase = phase
		f.node.view.Store(state)
		_, err = verify()
		require.ErrorContains(t, err, "confirmed assignment")
	}
	state := f.view
	state.assignment.Deadline = math.MaxUint64
	f.node.view.Store(state)
	_, err = verify()
	require.ErrorContains(t, err, "confirmed assignment")
	state.reject = "getAssignment"
	f.node.view.Store(state)
	_, err = verify()
	require.ErrorContains(t, err, "contract read failed")
	state.reject = "minerHistory"
	f.node.view.Store(state)
	require.ErrorContains(t, verifyMinerHistory(ctx, f.project, f.wallet, 1), "contract read failed")
}

func TestMarketplaceCannotSpendPastLocalLimitsOrOnUnreadableJob(t *testing.T) {
	f := newMarketFixture(t)
	ctx := t.Context()
	id := f.work.JobID
	digest, salt := [32]byte{1}, [32]byte{2}
	state := f.view
	state.reject = "getJob"
	f.node.view.Store(state)
	require.ErrorContains(t, f.project.Confirm(ctx, id, f.wallet), "contract read failed")
	require.ErrorContains(t, f.project.Seal(ctx, id), "contract read failed")
	require.ErrorContains(t, f.project.Accept(ctx, id, digest), "contract read failed")
	_, err := f.project.Open(ctx, Work{})
	require.ErrorContains(t, err, invalidWorkError)
	require.Empty(t, f.node.estimates)
	f.node.view.Store(f.view)
	_, err = f.project.Open(ctx, f.work)
	require.ErrorContains(t, err, "run budget")
	require.Len(t, f.node.estimates, 1)
	attempt := <-f.node.estimates
	require.Equal(t, big.NewInt(1_000_000_000_000_000_000), attempt.Value.ToInt())
	jobs := bindings.NewMarketplace()
	state = f.view
	state.reject = "estimate"
	f.node.view.Store(state)
	for _, tc := range []struct {
		name   string
		action func() error
		input  []byte
	}{
		{"confirm", func() error { return f.project.Confirm(ctx, id, f.wallet) }, jobs.PackConfirm(common.HexToHash(id), common.HexToAddress(f.wallet))},
		{"seal", func() error { return f.project.Seal(ctx, id) }, jobs.PackSeal(common.HexToHash(id))},
		{"accept", func() error { return f.project.Accept(ctx, id, digest) }, jobs.PackAccept(common.HexToHash(id), digest)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.ErrorContains(t, tc.action(), "rejected during estimation")
			require.Len(t, f.node.estimates, 1)
			call := <-f.node.estimates
			require.Equal(t, tc.input, []byte(call.Input))
		})
	}
	f.node.view.Store(f.view)
	for _, tc := range []struct {
		name   string
		action func() error
		input  []byte
	}{
		{"claim", func() error { return f.miner.Claim(ctx, id) }, jobs.PackClaim(common.HexToHash(id))},
		{"failure", func() error { return f.miner.reportFailure(ctx, id, digest) }, jobs.PackReportFailure(common.HexToHash(id), digest)},
		{"commit", func() error { return f.miner.Commit(ctx, id, digest, salt) }, nil},
		{"reveal", func() error { return f.miner.Reveal(ctx, id, digest, salt) }, jobs.PackReveal(common.HexToHash(id), digest, salt)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.ErrorContains(t, tc.action(), "gas spending limit")
			require.Len(t, f.node.estimates, 1)
			call := <-f.node.estimates
			require.Equal(t, common.Address{1}, call.To)
			if tc.input != nil {
				require.Equal(t, tc.input, []byte(call.Input))
			}
		})
	}
}

func TestSonicRefusesOverspendBeforePublishingOffer(t *testing.T) {
	f := newMarketFixture(t)
	project, _ := localMailbox(t)
	r := round{mailbox: project, chain: f.project, job: f.work, log: zerolog.Nop()}
	_, err := r.perform(t.Context(), time.Second)
	require.ErrorContains(t, err, "run budget")
	refs, err := project.list(t.Context(), project.source, "*")
	require.NoError(t, err)
	require.Empty(t, refs)
}

func TestSonicAdmissionRequiresWalletProofAndCompletedJobs(t *testing.T) {
	f := newMarketFixture(t)
	project, _ := localMailbox(t)
	peer := roundPeer(t)
	ctx := t.Context()
	r := round{mailbox: project, chain: f.project, job: f.work, advert: nonce(), log: zerolog.Nop(), seen: map[string]bool{}}
	r.factory = sonic.MarketplaceFactory{}
	r.job.MinimumCompletedJobs = 101
	p := proposal{Offer: r.advert, Name: "builder", Wallet: f.wallet}
	ref := r.job.ID + "/pending/"
	_, err := peer.publish(ctx, peer.artifacts, ref+nonce(), p)
	require.NoError(t, err)
	p.WalletSignature, err = f.miner.signProposal(p, peer.identity())
	require.NoError(t, err)
	_, err = peer.publish(ctx, peer.artifacts, ref+nonce(), p)
	require.NoError(t, err)
	wait, stop := context.WithTimeout(ctx, 1500*time.Millisecond)
	defer stop()
	require.ErrorIs(t, r.admit(wait, 1), context.DeadlineExceeded)
	require.Len(t, r.seen, 2)
	require.Empty(t, f.node.estimates)
	require.Empty(t, r.admitted)
	// A valid proposal still needs a successful on-chain confirmation. One
	// without a confirmable reservation is skipped: it must not end admission.
	r.job.MinimumCompletedJobs = 100
	r.seen = map[string]bool{}
	state := f.view
	state.reject = "estimate"
	f.node.view.Store(state)
	wait, stop = context.WithTimeout(ctx, 3*time.Second)
	defer stop()
	require.ErrorIs(t, r.admit(wait, 1), context.DeadlineExceeded)
	require.Len(t, f.node.estimates, 1)
	require.False(t, r.approvalStarted)
	require.Empty(t, r.admitted)
	refs, err := project.list(ctx, project.source, "*/assigned/*")
	require.NoError(t, err)
	require.Empty(t, refs)
}

func TestOpenChainComparesTheCeilingWithTheDeployedCommission(t *testing.T) {
	f := newMarketFixture(t)
	view := f.view
	view.commissionBasisPoints = 4000
	f.node.view.Store(view)
	chain := &models.SonicConfig{ChainID: 146, Marketplace: common.Address{1}.Hex(), RPCEnv: "TEST_MARKET_RPC", SignerEnv: "TEST_PROJECT_KEY"}
	rewards := &models.RewardConfig{MaximumPerRun: "0.5 S", MaximumGasPerRun: "1 S", MaximumCommission: "35%"}
	_, err := OpenChain(t.Context(), &models.MarketplaceConfig{Sonic: chain, Rewards: rewards}, zerolog.Nop(), sonic.MarketplaceFactory{})
	require.ErrorContains(t, err, "commission")
	rewards.MaximumCommission = "40%"
	project, err := OpenChain(t.Context(), &models.MarketplaceConfig{Sonic: chain, Rewards: rewards}, zerolog.Nop(), sonic.MarketplaceFactory{})
	require.NoError(t, err)
	project.Close()
}

func TestRestartedMinerResumesOnlyLiveJournaledReveals(t *testing.T) {
	f := newMarketFixture(t)
	ctx := t.Context()
	result := sonic.Result{JobID: common.HexToHash(f.work.JobID), Digest: [32]byte{1}, Salt: [32]byte{2}}
	// The salt reaches the journal before the commit transaction is signed.
	intent := marketapi.PendingResult{JobID: common.Hash(result.JobID).Hex(), Digest: result.Digest, Salt: result.Salt}
	_, err := f.miner.client.CommitResult(ctx, intent)
	require.Error(t, err)
	observeReveals := func() ([]sonic.Result, error) {
		observed, err := f.miner.client.PendingReveals(t.Context())
		if observed == nil {
			return nil, err
		}
		pending := make([]sonic.Result, len(observed))
		for i, reveal := range observed {
			pending[i] = sonic.Result{JobID: common.HexToHash(reveal.JobID), Digest: reveal.Digest, Salt: reveal.Salt}
		}
		return pending, err
	}
	pending, err := observeReveals()
	require.NoError(t, err)
	require.Equal(t, []sonic.Result{result}, pending)
	state := f.view
	state.assignment.Phase = uint8(sonic.PhaseCommitted)
	f.node.view.Store(state)
	require.Error(t, f.miner.resumeReveal(ctx, f.wallet, intent), "this loopback RPC accepts no transaction")
	pending, err = observeReveals()
	require.NoError(t, err)
	require.Len(t, pending, 1, "an undisclosed commitment stays journaled")
	f.node.view.Store(f.view)
	require.NoError(t, f.miner.resumeReveal(ctx, f.wallet, intent))
	pending, err = observeReveals()
	require.NoError(t, err)
	require.Empty(t, pending, "a commitment that never reached the chain is forgotten")
}
