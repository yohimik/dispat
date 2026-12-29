//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"context"
	"errors"
	"fmt"
	"math"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/ethereum/go-ethereum/ethclient"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/bindings"
)

type discoveryFixture struct {
	*marketplaceDiscovery
	headers         []*types.Header
	head            int
	logCalls        int
	numberCalls     int
	parentCalls     int
	stateCalls      int
	logs            map[common.Hash][]types.Log
	states          map[common.Hash]bindings.DispatMarketplaceJob
	balance         *big.Int
	poolState       *big.Int
	alterNumber     func(int) (*types.Header, error)
	alterParent     func() (*types.Header, error)
	logErr          error
	callErr         error
	isBadJobOutput  bool
	isBadPoolOutput bool
	wrongCall       bool
	receipt         *types.Receipt
	receiptErr      error
	tx              *types.Transaction
	txErr           error
	isPending       bool
	askedHash       common.Hash
	askedIndex      uint
	t               *testing.T
}

func newDiscoveryFixture(t *testing.T, head int) *discoveryFixture {
	t.Helper()
	network := marketplace.NetworkRef{Backend: "sonic", Token: "1407"}
	fixture := &discoveryFixture{head: head, logs: make(map[common.Hash][]types.Log),
		states: make(map[common.Hash]bindings.DispatMarketplaceJob), balance: big.NewInt(3), poolState: big.NewInt(1), t: t}
	fixture.marketplaceDiscovery = &marketplaceDiscovery{deployment: marketplace.DeploymentRef{Network: network, Token: "market-one"},
		asset: marketplace.AssetRef{Network: network, Token: "native"}, market: common.HexToAddress("0x1234"), escrow: common.HexToAddress("0x5678"),
		chainID: big.NewInt(1407), jobs: bindings.NewMarketplace(), rpc: fixture, call: fixture.callFixture}
	var parent common.Hash
	for height := 0; height <= head; height++ {
		header := &types.Header{Number: big.NewInt(int64(height)), ParentHash: parent, Time: uint64(height), Extra: []byte("offline")}
		fixture.headers = append(fixture.headers, header)
		parent = header.Hash()
	}
	return fixture
}

func (fixture *discoveryFixture) HeaderByNumber(_ context.Context, height *big.Int) (*types.Header, error) {
	fixture.numberCalls++
	if fixture.alterNumber != nil {
		return fixture.alterNumber(fixture.numberCalls)
	}
	if height == nil {
		return fixture.headers[fixture.head], nil
	}
	if !height.IsInt64() || height.Int64() < 0 || height.Int64() > int64(fixture.head) {
		return nil, ethereum.NotFound
	}
	return fixture.headers[height.Int64()], nil
}

func (fixture *discoveryFixture) HeaderByHash(_ context.Context, hash common.Hash) (*types.Header, error) {
	fixture.parentCalls++
	if fixture.alterParent != nil {
		return fixture.alterParent()
	}
	for _, header := range fixture.headers {
		if header.Hash() == hash {
			return header, nil
		}
	}
	return nil, ethereum.NotFound
}

func (fixture *discoveryFixture) FilterLogs(_ context.Context, filter ethereum.FilterQuery) ([]types.Log, error) {
	fixture.logCalls++
	require.NotNil(fixture.t, filter.BlockHash)
	require.Nil(fixture.t, filter.FromBlock)
	require.Nil(fixture.t, filter.ToBlock)
	require.Equal(fixture.t, []common.Address{fixture.market}, filter.Addresses)
	require.NotEmpty(fixture.t, filter.Topics[0])
	return fixture.logs[*filter.BlockHash], fixture.logErr
}

func (fixture *discoveryFixture) TransactionReceipt(_ context.Context, hash common.Hash) (*types.Receipt, error) {
	fixture.askedHash = hash
	return fixture.receipt, fixture.receiptErr
}

func (fixture *discoveryFixture) TransactionByHash(_ context.Context, hash common.Hash) (*types.Transaction, bool, error) {
	fixture.askedHash = hash
	return fixture.tx, fixture.isPending, fixture.txErr
}

func (fixture *discoveryFixture) TransactionInBlock(_ context.Context, block common.Hash, index uint) (*types.Transaction, error) {
	fixture.askedHash, fixture.askedIndex = block, index
	return fixture.tx, fixture.txErr
}

func (fixture *discoveryFixture) callFixture(_ context.Context, output any, method string, params ...any) error {
	fixture.stateCalls++
	require.Equal(fixture.t, "eth_call", method)
	require.Len(fixture.t, params, 2)
	arg := params[1].(rpc.BlockNumberOrHash)
	require.True(fixture.t, arg.RequireCanonical)
	require.Nil(fixture.t, arg.BlockNumber)
	require.Equal(fixture.t, fixture.headers[fixture.head].Hash(), *arg.BlockHash)
	if fixture.callErr != nil && (!fixture.wrongCall || fixture.stateCalls == 2) {
		return fixture.callErr
	}
	call := params[0].(map[string]any)
	input := call["input"].(hexutil.Bytes)
	id := common.BytesToHash(input[4:])
	entry := fixture.states[id]
	result := output.(*hexutil.Bytes)
	if call["to"] == fixture.market {
		require.Equal(fixture.t, fixture.jobs.PackGetJob(id), []byte(input))
		if fixture.isBadJobOutput {
			*result = []byte{1}
			return nil
		}
		metadata, err := bindings.MarketplaceMetaData.ParseABI()
		require.NoError(fixture.t, err)
		*result, err = metadata.Methods["getJob"].Outputs.Pack(entry)
		require.NoError(fixture.t, err)
		return nil
	}
	require.Equal(fixture.t, fixture.escrow, call["to"])
	require.Equal(fixture.t, crypto.Keccak256([]byte("pools(bytes32)"))[:4], []byte(input[:4]))
	if fixture.isBadPoolOutput {
		*result = []byte{1}
		return nil
	}
	*result = make(hexutil.Bytes, 128)
	copy((*result)[:32], entry.GroupId[:])
	entry.Spec.Reward.FillBytes((*result)[32:64])
	fixture.balance.FillBytes((*result)[64:96])
	fixture.poolState.FillBytes((*result)[96:128])
	return nil
}

func (fixture *discoveryFixture) log(height int, index uint, signature string, topics int, words int) types.Log {
	header := fixture.headers[height]
	log := types.Log{Address: fixture.market, BlockHash: header.Hash(), BlockNumber: uint64(height),
		TxHash: common.BigToHash(big.NewInt(int64(index) + 501)), Index: index, Data: make([]byte, words*32), Topics: make([]common.Hash, topics)}
	log.Topics[0] = crypto.Keccak256Hash([]byte(signature))
	log.Topics[1] = common.BigToHash(big.NewInt(int64(index) + 201))
	return log
}

func (fixture *discoveryFixture) openJob(height int, index uint) types.Log {
	log := fixture.log(height, index, "JobOpened(bytes32,address,bytes32)", 4, 0)
	fixture.logs[log.BlockHash] = append(fixture.logs[log.BlockHash], log)
	fixture.states[log.Topics[1]] = bindings.DispatMarketplaceJob{Client: common.HexToAddress("0xBEEF"), Status: discoveryOpenStatus, GroupId: [32]byte{7},
		Spec: bindings.MarketTypesJobSpec{Run: [32]byte{1}, Task: [32]byte{2}, Policy: [32]byte{3}, Attempt: 4, Partition: 5, MinimumReputation: 6, StakeMultiple: 7, ChallengeWindow: 8, DisclosureWindow: 9, Reward: big.NewInt(7), Timeout: 17, ExpiresAt: 1956, Matches: 1, MaximumMiners: 2, Recipe: [32]byte{9}}}
	return log
}

func (fixture *discoveryFixture) request() marketplace.PageRequest {
	return marketplace.PageRequest{Deployment: fixture.deployment, Limit: maximumRecentJobs}
}

func TestMarketplaceDiscoveryAnchorsAndPaginates(t *testing.T) {
	fixture := newDiscoveryFixture(t, 3)
	last := fixture.openJob(3, 5)
	first := fixture.openJob(3, 1)
	older := fixture.openJob(1, 0)
	entry := fixture.states[older.Topics[1]]
	entry.Spec.Bonded, entry.Status = true, discoveryDisputedStatus
	fixture.states[older.Topics[1]] = entry

	request := fixture.request()
	request.Limit = 1
	page, err := fixture.Jobs(t.Context(), request)
	require.NoError(t, err)
	require.True(t, page.Snapshot.IsHistoryComplete)
	require.Equal(t, fixture.deployment, page.Snapshot.Anchor.Deployment)
	require.Equal(t, "3/"+fixture.headers[3].Hash().Hex(), page.Snapshot.Anchor.Token)
	require.Equal(t, []marketplace.Job{{
		Ref:     marketplace.JobRef{Deployment: fixture.deployment, Token: first.Topics[1].Hex()},
		Sponsor: marketplace.AccountRef{Deployment: fixture.deployment, Token: common.HexToAddress("0xBEEF").Hex()},
		Spec: marketplace.JobSpec{Mode: marketplace.Pinned, Recipe: marketplace.Digest{9}, Reward: discoveryAmount(t, fixture.asset, "7"),
			ExpiresAt: time.Unix(1956, 0).UTC(), ExecutionTimeout: 17 * time.Second, Matches: 1, MaximumWorkers: 2,
			Work:   marketplace.WorkCommitment{Run: marketplace.Digest{1}, Task: marketplace.Digest{2}, Policy: marketplace.Digest{3}, Attempt: 4, Partition: 5},
			Policy: marketplace.JobPolicy{MinimumReputation: 6, StakeMultiple: 7, ChallengeSeconds: 8, DisclosureSeconds: 9}},
		Phase: marketplace.JobFunding, AmountFunded: discoveryAmount(t, fixture.asset, "3"),
	}}, page.Jobs)

	request.Anchor, request.After = page.Snapshot.Anchor, page.Next
	page, err = fixture.Jobs(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, last.Topics[1].Hex(), page.Jobs[0].Ref.Token)
	request.After = page.Next
	request.Limit = 2
	page, err = fixture.Jobs(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, older.Topics[1].Hex(), page.Jobs[0].Ref.Token)
	require.Equal(t, marketplace.JobDisputed, page.Jobs[0].Phase)
	require.Equal(t, marketplace.Bonded, page.Jobs[0].Spec.Mode)
	require.Empty(t, page.Next)
	require.Equal(t, 5, fixture.stateCalls)
	require.Empty(t, page.Jobs[0].AmountFunded)
	require.False(t, page.Jobs[0].FullyFunded)
}

func discoveryAmount(t *testing.T, asset marketplace.AssetRef, amount string) marketplace.Amount {
	t.Helper()
	result, err := marketplace.NewAmount(asset, amount)
	require.NoError(t, err)
	return result
}

func TestMarketplaceDiscoveryEventsUseCanonicalWindow(t *testing.T) {
	events := []struct {
		signature     string
		topics, words int
		phase         marketplace.JobPhase
	}{
		{"JobOpened(bytes32,address,bytes32)", 4, 0, marketplace.JobOpen},
		{"JobAccepted(bytes32,bytes32)", 3, 0, marketplace.JobSettled},
		{"JobCancelled(bytes32)", 2, 0, marketplace.JobCancelled},
		{"JobExpired(bytes32)", 2, 0, marketplace.JobExpired},
		{"JobDisputed(bytes32,address)", 3, 0, marketplace.JobDisputed},
		{"JobChallengeable(bytes32,bytes32,uint64)", 3, 1, marketplace.JobChallengeable},
		{"JobSilenced(bytes32,bytes32,uint64)", 3, 1, marketplace.JobSilenced},
	}
	fixture := newDiscoveryFixture(t, initialRangeBlocks+3)
	fixture.firstBlock = 4
	request := fixture.request()
	page, err := fixture.Events(t.Context(), request)
	require.NoError(t, err)
	require.Empty(t, page.Events)
	require.False(t, page.Snapshot.IsHistoryComplete)
	require.NotEmpty(t, page.Next)
	require.Equal(t, discoveryBlocksPerPage, fixture.logCalls)
	block := fixture.head - discoveryBlocksPerPage
	for i, event := range events {
		log := fixture.log(block, uint(i), event.signature, event.topics, event.words)
		fixture.logs[log.BlockHash] = append(fixture.logs[log.BlockHash], log)
	}
	request.Anchor, request.After = page.Snapshot.Anchor, page.Next
	request.Limit = len(events) + 1
	page, err = fixture.Events(t.Context(), request)
	require.NoError(t, err)
	require.Len(t, page.Events, len(events))
	for i, event := range events {
		log := fixture.logs[fixture.headers[block].Hash()][i]
		require.Equal(t, marketplace.Event{Job: marketplace.JobRef{Deployment: fixture.deployment, Token: log.Topics[1].Hex()},
			Operation: marketplace.OperationRef{Deployment: fixture.deployment, Token: log.TxHash.Hex()}, Phase: event.phase}, page.Events[i])
	}
	require.False(t, page.Snapshot.IsHistoryComplete)
	require.Zero(t, fixture.stateCalls)
	require.Equal(t, 2*discoveryBlocksPerPage-1, fixture.parentCalls)

	fixture.firstBlock = uint64(fixture.head) + 1
	page, err = fixture.Events(t.Context(), fixture.request())
	require.NoError(t, err)
	require.False(t, page.Snapshot.IsHistoryComplete)
	require.Empty(t, page.Events)
	require.Empty(t, page.Next)
}

func TestMarketplaceDiscoveryRejectsMovedViewsAndBadCursors(t *testing.T) {
	controls := []struct {
		name, message string
		alter         func(*discoveryFixture, *marketplace.PageRequest)
	}{
		{"deployment", discoveryScopeError, func(f *discoveryFixture, r *marketplace.PageRequest) { r.Deployment.Token = "other" }},
		{"asset-network", discoveryScopeError, func(f *discoveryFixture, r *marketplace.PageRequest) { f.asset.Network.Token = "other" }},
		{"limit", discoveryLimitError, func(f *discoveryFixture, r *marketplace.PageRequest) { r.Limit = maximumRecentJobs + 1 }},
		{"no-anchor", discoveryCursorError, func(f *discoveryFixture, r *marketplace.PageRequest) { r.Anchor = marketplace.AnchorRef{} }},
		{"anchor-scope", discoveryScopeError, func(f *discoveryFixture, r *marketplace.PageRequest) { r.Anchor.Deployment.Token = "other" }},
		{"anchor-format", discoveryAnchorError, func(f *discoveryFixture, r *marketplace.PageRequest) { r.Anchor.Token = "2" }},
		{"anchor-hash-format", discoveryAnchorError, func(f *discoveryFixture, r *marketplace.PageRequest) { r.Anchor.Token = "2/0xff" }},
		{"anchor-height-format", discoveryAnchorError, func(f *discoveryFixture, r *marketplace.PageRequest) { r.Anchor.Token = "0" + r.Anchor.Token }},
		{"anchor-other-block", discoveryAnchorError, func(f *discoveryFixture, r *marketplace.PageRequest) {
			r.Anchor.Token = "2/" + f.headers[1].Hash().Hex()
		}},
		{"anchor-current-height-unavailable", discoveryAnchorError, func(f *discoveryFixture, r *marketplace.PageRequest) { f.head-- }},
		{"anchor-wrong-height-reply", discoveryAnchorError, func(f *discoveryFixture, r *marketplace.PageRequest) {
			f.alterNumber = func(int) (*types.Header, error) { return f.headers[1], nil }
		}},
		{"cursor-scope", discoveryCursorError, func(f *discoveryFixture, r *marketplace.PageRequest) { r.After.Deployment.Token = "other" }},
		{"cursor-other-view", discoveryCursorError, func(f *discoveryFixture, r *marketplace.PageRequest) {
			r.After.Token = strings.Replace(r.After.Token, f.headers[2].Hash().Hex(), f.headers[1].Hash().Hex(), 1)
		}},
		{"cursor-other-operation", discoveryCursorError, func(f *discoveryFixture, r *marketplace.PageRequest) {
			r.After.Token = strings.Replace(r.After.Token, "events/", "jobs/", 1)
		}},
		{"cursor-height-too-high", discoveryCursorError, func(f *discoveryFixture, r *marketplace.PageRequest) {
			r.After.Token = strings.Replace(r.After.Token, "events/2/", "events/3/", 1)
		}},
		{"cursor-height-too-old", discoveryCursorError, func(f *discoveryFixture, r *marketplace.PageRequest) {
			f.firstBlock = 2
			r.After.Token = strings.Replace(r.After.Token, "events/2/", "events/1/", 1)
		}},
		{"cursor-index-format", discoveryCursorError, func(f *discoveryFixture, r *marketplace.PageRequest) { r.After.Token = r.After.Token + "x" }},
		{"cursor-block-format", discoveryCursorError, func(f *discoveryFixture, r *marketplace.PageRequest) {
			r.After.Token = strings.Replace(r.After.Token, "/"+f.headers[2].Hash().Hex()+"/2", "/0x12/2", 1)
		}},
		{"cursor-block-not-ancestor", discoveryCursorError, func(f *discoveryFixture, r *marketplace.PageRequest) {
			r.After.Token = strings.TrimSuffix(r.After.Token, f.headers[2].Hash().Hex()+"/2") + f.headers[1].Hash().Hex() + "/2"
		}},
		{"cursor-log-not-found", discoveryCursorError, func(f *discoveryFixture, r *marketplace.PageRequest) {
			r.After.Token = strings.TrimSuffix(r.After.Token, "/2") + "/3"
		}},
		{"reorg-before-return", discoveryAnchorError, func(f *discoveryFixture, r *marketplace.PageRequest) {
			f.alterNumber = func(call int) (*types.Header, error) {
				if call == 3 {
					return f.headers[2], nil
				}
				moved := types.CopyHeader(f.headers[2])
				moved.Time++
				return moved, nil
			}
		}},
	}
	for _, control := range controls {
		t.Run(control.name, func(t *testing.T) {
			fixture := newDiscoveryFixture(t, 2)
			fixture.openJob(2, 1)
			fixture.openJob(2, 4)
			request := fixture.request()
			request.Limit = 1
			page, err := fixture.Events(t.Context(), request)
			require.NoError(t, err)
			request.Anchor, request.After = page.Snapshot.Anchor, page.Next
			control.alter(fixture, &request)
			page, err = fixture.Events(t.Context(), request)
			require.ErrorContains(t, err, control.message)
			require.Empty(t, page)
		})
	}
}

func TestMarketplaceDiscoveryRefusesInconsistentReadback(t *testing.T) {
	controls := []struct {
		name, message string
		alter         func(*discoveryFixture, *types.Log)
	}{
		{"log-rpc-refused", discoveryReadError, func(f *discoveryFixture, _ *types.Log) { f.logErr = errors.New("endpoint credentials") }},
		{"parent-rpc-refused", discoveryHistoryError, func(f *discoveryFixture, _ *types.Log) {
			f.alterParent = func() (*types.Header, error) { return nil, ethereum.NotFound }
		}},
		{"parent-invalid", discoveryHistoryError, func(f *discoveryFixture, _ *types.Log) {
			f.alterParent = func() (*types.Header, error) { return f.headers[1], nil }
		}},
		{"log-reorg-removed", discoveryLogError, func(f *discoveryFixture, log *types.Log) { log.Removed = true }},
		{"log-deployment", discoveryLogError, func(f *discoveryFixture, log *types.Log) { log.Address = f.escrow }},
		{"log-block", discoveryLogError, func(f *discoveryFixture, log *types.Log) { log.BlockHash = f.headers[0].Hash() }},
		{"log-height", discoveryLogError, func(f *discoveryFixture, log *types.Log) { log.BlockNumber++ }},
		{"log-transaction", discoveryLogError, func(f *discoveryFixture, log *types.Log) { log.TxHash = common.Hash{} }},
		{"log-index", discoveryLogError, func(f *discoveryFixture, log *types.Log) { log.Index = ^uint(0) }},
		{"log-data", discoveryLogError, func(f *discoveryFixture, log *types.Log) { log.Data = []byte{1} }},
		{"log-topics", discoveryLogError, func(f *discoveryFixture, log *types.Log) { log.Topics = log.Topics[:1] }},
		{"log-job", discoveryLogError, func(f *discoveryFixture, log *types.Log) { log.Topics[1] = common.Hash{} }},
		{"log-unexpected-event", discoveryLogError, func(f *discoveryFixture, log *types.Log) { log.Topics[0] = common.Hash{1} }},
		{"log-duplicate", discoveryLogError, func(f *discoveryFixture, log *types.Log) { f.logs[log.BlockHash] = append(f.logs[log.BlockHash], *log) }},
		{"canonical-state-refused", discoveryStateReadError, func(f *discoveryFixture, _ *types.Log) { f.callErr = errors.New("endpoint credentials") }},
		{"escrow-state-refused", discoveryStateReadError, func(f *discoveryFixture, _ *types.Log) {
			f.callErr = errors.New("endpoint credentials")
			f.wrongCall = true
		}},
		{"job-bad-output", discoveryJobError, func(f *discoveryFixture, _ *types.Log) { f.isBadJobOutput = true }},
		{"job-unknown", discoveryJobError, func(f *discoveryFixture, log *types.Log) {
			entry := f.states[log.Topics[1]]
			entry.Status = 0
			f.states[log.Topics[1]] = entry
		}},
		{"job-timeout-overflow", discoveryJobError, func(f *discoveryFixture, log *types.Log) {
			entry := f.states[log.Topics[1]]
			entry.Spec.Timeout = math.MaxUint64
			f.states[log.Topics[1]] = entry
		}},
		{"job-invalid-pool", discoveryJobError, func(f *discoveryFixture, _ *types.Log) { f.isBadPoolOutput = true }},
		{"job-overfunded", discoveryJobError, func(f *discoveryFixture, _ *types.Log) { f.balance.SetInt64(8) }},
		{"job-missing-pool", discoveryJobError, func(f *discoveryFixture, _ *types.Log) { f.poolState.SetInt64(0) }},
		{"job-invalid-asset", "canonical unsigned base units", func(f *discoveryFixture, _ *types.Log) { f.asset.Token = "" }},
		{"job-reorg-before-return", discoveryAnchorError, func(f *discoveryFixture, _ *types.Log) {
			f.alterNumber = func(call int) (*types.Header, error) {
				if call == 1 {
					return f.headers[1], nil
				}
				moved := types.CopyHeader(f.headers[1])
				moved.Time++
				return moved, nil
			}
		}},
	}
	for _, control := range controls {
		t.Run(control.name, func(t *testing.T) {
			fixture := newDiscoveryFixture(t, 1)
			log := fixture.openJob(1, 1)
			control.alter(fixture, &log)
			fixture.logs[fixture.headers[1].Hash()][0] = log
			page, err := fixture.Jobs(t.Context(), fixture.request())
			require.ErrorContains(t, err, control.message)
			require.NotContains(t, err.Error(), "endpoint credentials")
			require.Empty(t, page)
		})
	}
	for status, phase := range map[uint8]marketplace.JobPhase{discoveryOpenStatus: marketplace.JobOpen,
		discoveryAcceptedStatus: marketplace.JobSettled, discoveryCancelledStatus: marketplace.JobCancelled,
		discoveryExpiredStatus: marketplace.JobExpired, discoveryChallengeableStatus: marketplace.JobChallengeable, discoverySilencedStatus: marketplace.JobSilenced} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			fixture := newDiscoveryFixture(t, 0)
			log := fixture.openJob(0, 0)
			entry := fixture.states[log.Topics[1]]
			entry.Status = status
			fixture.states[log.Topics[1]] = entry
			fixture.balance.SetInt64(7)
			page, err := fixture.Jobs(t.Context(), fixture.request())
			require.NoError(t, err)
			require.Equal(t, phase, page.Jobs[0].Phase)
			require.Equal(t, status == discoveryOpenStatus, page.Jobs[0].FullyFunded)
		})
	}
}

func TestMarketplaceDiscoveryUsesCanonicalOperationEvidence(t *testing.T) {
	controls := []struct {
		name    string
		stage   marketplace.OperationStage
		message string
		alter   func(*discoveryFixture, *marketplace.OperationRef)
	}{
		{"included", marketplace.OperationIncluded, "", func(*discoveryFixture, *marketplace.OperationRef) {}},
		{"canonical-revert", marketplace.OperationRefused, "", func(f *discoveryFixture, _ *marketplace.OperationRef) { f.receipt.Status = 0 }},
		{"pending", marketplace.OperationSubmitted, "", func(f *discoveryFixture, _ *marketplace.OperationRef) {
			f.receiptErr, f.isPending = ethereum.NotFound, true
		}},
		{"deployment", "", discoveryScopeError, func(f *discoveryFixture, r *marketplace.OperationRef) { r.Deployment.Token = "other" }},
		{"hash-format", "", discoveryOperationError, func(f *discoveryFixture, r *marketplace.OperationRef) { r.Token = strings.ToUpper(r.Token) }},
		{"receipt-readback", "", discoveryReadError, func(f *discoveryFixture, _ *marketplace.OperationRef) {
			f.receiptErr = errors.New("endpoint credentials")
		}},
		{"receipt-unknown", "", discoveryOperationError, func(f *discoveryFixture, _ *marketplace.OperationRef) {
			f.receiptErr, f.txErr = ethereum.NotFound, ethereum.NotFound
		}},
		{"receipt-absent-but-not-pending", "", discoveryOperationError, func(f *discoveryFixture, _ *marketplace.OperationRef) { f.receiptErr = ethereum.NotFound }},
		{"receipt-wrong-transaction", "", discoveryOperationError, func(f *discoveryFixture, _ *marketplace.OperationRef) { f.receipt.TxHash = common.Hash{1} }},
		{"receipt-wrong-execution-result", "", discoveryOperationError, func(f *discoveryFixture, _ *marketplace.OperationRef) { f.receipt.Status = 2 }},
		{"receipt-pre-status-encoding", "", discoveryOperationError, func(f *discoveryFixture, _ *marketplace.OperationRef) { f.receipt.PostState = []byte{1} }},
		{"receipt-moved-block", "", discoveryAnchorError, func(f *discoveryFixture, _ *marketplace.OperationRef) { f.receipt.BlockHash = f.headers[0].Hash() }},
		{"transaction-not-in-block", "", discoveryOperationError, func(f *discoveryFixture, _ *marketplace.OperationRef) { f.txErr = ethereum.NotFound }},
		{"transaction-wrong-index", "", discoveryOperationError, func(f *discoveryFixture, _ *marketplace.OperationRef) {
			f.tx = types.NewTx(&types.DynamicFeeTx{ChainID: f.chainID, To: &f.market, Nonce: 2})
		}},
		{"transaction-unrelated", "", discoveryOperationError, func(f *discoveryFixture, r *marketplace.OperationRef) {
			address := common.Address{1}
			f.tx = types.NewTx(&types.DynamicFeeTx{ChainID: f.chainID, To: &address})
			r.Token = f.tx.Hash().Hex()
			f.receipt.TxHash = f.tx.Hash()
		}},
		{"transaction-other-chain", "", discoveryOperationError, func(f *discoveryFixture, r *marketplace.OperationRef) {
			f.tx = types.NewTx(&types.DynamicFeeTx{ChainID: big.NewInt(90), To: &f.escrow})
			r.Token = f.tx.Hash().Hex()
			f.receipt.TxHash = f.tx.Hash()
		}},
		{"receipt-anchor-unavailable", "", discoveryAnchorError, func(f *discoveryFixture, _ *marketplace.OperationRef) { f.head = 0 }},
		{"receipt-reorg-before-return", "", discoveryAnchorError, func(f *discoveryFixture, _ *marketplace.OperationRef) {
			f.alterNumber = func(call int) (*types.Header, error) {
				if call == 1 {
					return f.headers[1], nil
				}
				moved := types.CopyHeader(f.headers[1])
				moved.Time++
				return moved, nil
			}
		}},
	}
	for _, control := range controls {
		t.Run(control.name, func(t *testing.T) {
			fixture := newDiscoveryFixture(t, 1)
			fixture.tx = types.NewTx(&types.DynamicFeeTx{ChainID: fixture.chainID, To: &fixture.escrow})
			fixture.receipt = &types.Receipt{TxHash: fixture.tx.Hash(), BlockNumber: big.NewInt(1), BlockHash: fixture.headers[1].Hash(), Status: types.ReceiptStatusSuccessful, TransactionIndex: 5}
			ref := marketplace.OperationRef{Deployment: fixture.deployment, Token: fixture.tx.Hash().Hex()}
			control.alter(fixture, &ref)
			result, err := fixture.Operation(t.Context(), ref)
			if control.message != "" {
				require.ErrorContains(t, err, control.message)
				require.NotContains(t, err.Error(), "endpoint credentials")
				require.Empty(t, result)
				return
			}
			require.NoError(t, err)
			require.Equal(t, ref, result.Operation)
			require.Equal(t, control.stage, result.Stage)
			if result.Stage == marketplace.OperationSubmitted {
				require.Equal(t, fixture.tx.Hash(), fixture.askedHash)
				require.Empty(t, result.Anchor)
				return
			}
			require.Equal(t, fixture.receipt.BlockHash, fixture.askedHash)
			require.Equal(t, fixture.receipt.TransactionIndex, fixture.askedIndex)
			require.Equal(t, fixture.deployment, result.Anchor.Deployment)
			if result.Stage == marketplace.OperationRefused {
				require.Equal(t, "evm-revert", result.Refusal.Code)
			}
		})
	}
}

type discoveryWireRPC struct {
	address common.Address
	anchor  common.Hash
}

func (fixture discoveryWireRPC) Call(_ context.Context, args map[string]any, block rpc.BlockNumberOrHash) (hexutil.Bytes, error) {
	if !block.RequireCanonical || block.BlockNumber != nil || block.BlockHash == nil || *block.BlockHash != fixture.anchor ||
		args["to"] != fixture.address.Hex() || args["input"] != "0xab" {
		return nil, errors.New("wire request did not select the canonical block hash and exact call")
	}
	return []byte{0xcd}, nil
}

func TestMarketplaceDiscoveryWiresEIP1898(t *testing.T) {
	fixture := newDiscoveryFixture(t, 1)
	anchor := fixture.headers[1].Hash()
	server := rpc.NewServer()
	t.Cleanup(server.Stop)
	require.NoError(t, server.RegisterName("eth", discoveryWireRPC{address: fixture.market, anchor: anchor}))
	client := ethclient.NewClient(rpc.DialInProc(server))
	t.Cleanup(client.Close)
	discovery := newMarketplaceDiscovery(&Client{cfg: Config{FirstBlock: 1}, market: fixture.market, escrow: fixture.escrow,
		jobs: fixture.jobs, rpc: client, chainID: fixture.chainID}, fixture.deployment, fixture.asset)
	output, err := discovery.callAt(t.Context(), anchor, fixture.market, []byte{0xab})
	require.NoError(t, err)
	require.Equal(t, []byte{0xcd}, output)
	require.Equal(t, uint64(1), discovery.firstBlock)
}
