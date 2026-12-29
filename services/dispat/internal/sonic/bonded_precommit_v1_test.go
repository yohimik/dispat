//go:build !tinygo

package sonic

import (
	"context"
	"crypto/ecdsa"
	"errors"
	"maps"
	"math/big"
	"slices"
	"testing"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/accounts/abi"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"

	v1 "github.com/yohimik/dispat/services/dispat/internal/sonic/bindings/v1"
)

const (
	precommitTestPairGross     = 80
	precommitTestPairFirst     = 132
	precommitTestPairSecond    = 108
	precommitTestTrioGross     = 10000
	precommitTestTrioFirst     = 7800
	precommitTestTrioSecond    = 7725
	precommitTestTrioThird     = 8375
	precommitTestOldTrioThird  = 8125
	precommitTestStakeMultiple = 3
	precommitTestInitialTime   = 210
	precommitTestCommitBlock   = bondedV1TestConfirmed + 1
	precommitTestCommitTime    = 230
	precommitTestRevealBlock   = precommitTestCommitBlock + 1
	precommitTestRevealTime    = 250
	precommitTestMargin        = 2
)

type precommitTestSnapshot struct {
	job         v1.DispatMarketplaceJob
	state       v1.DispatBondedAdmissionV1State
	round       v1.GetRoundOutput
	assignments map[common.Address]v1.DispatVerificationAssignment
	positions   map[common.Address]v1.ExecutionPositionsOutput
	locks       map[common.Address]*big.Int
	disclosable bool
}

func (s precommitTestSnapshot) clone() precommitTestSnapshot {
	s.round.Arg0 = slices.Clone(s.round.Arg0)
	s.round.Arg1 = slices.Clone(s.round.Arg1)
	s.assignments = maps.Clone(s.assignments)
	s.positions = maps.Clone(s.positions)
	s.locks = maps.Clone(s.locks)
	return s
}

type precommitTestNode struct {
	*bondedV1EvidenceNode
	request  BondedV1PrecommitRequest
	stateAt  map[common.Hash]precommitTestSnapshot
	quotes   []int64
	siblings []*ecdsa.PrivateKey
	seenFree bool
}

func newPrecommitTestNode(t *testing.T, trio bool) *precommitTestNode {
	t.Helper()
	n := newBondedV1EvidenceNode(t)
	quotes := []int64{precommitTestPairFirst, precommitTestPairSecond}
	gross := int64(precommitTestPairGross)
	if trio {
		quotes = []int64{precommitTestTrioFirst, precommitTestTrioSecond, precommitTestTrioThird}
		gross = precommitTestTrioGross
	} else {
		setPrecommitTestCommission(t, n, 0)
	}
	n.jobData.Spec.Matches = uint8(len(quotes))
	n.jobData.Spec.MaximumMiners = n.jobData.Spec.Matches
	n.jobData.Spec.StakeMultiple = precommitTestStakeMultiple
	n.jobData.Spec.Reward = big.NewInt(gross)
	r := n.request(false)
	r = n.reserveClaim(r, n.sign(n.miner, 1, n.market.PackClaimBonded(n.job.JobID, r.Proposal, false)))
	ready := n.provisionalReadiness(r)
	activation := n.includeActivation(n.sign(n.miner, 2, n.market.PackActivateBonded(n.job.JobID, ready.contractTuple(), ready.Signature)))
	ready.ActivationTxHash = activation.TxHash
	reserve := slices.Max(quotes)
	n.position.Amount = big.NewInt(reserve)
	activation.Logs[0].Data = common.BigToHash(n.position.Amount).Bytes()
	n.free = new(big.Int)
	p := &precommitTestNode{bondedV1EvidenceNode: n, quotes: quotes, stateAt: make(map[common.Hash]precommitTestSnapshot),
		request: BondedV1PrecommitRequest{Readiness: ready, OfferID: common.Hash{1}, DeliveryRef: common.Hash{2},
			Digest: common.Hash{3}, Salt: common.Hash{4}, InclusionMarginSeconds: precommitTestMargin}}
	snapshot := precommitTestSnapshot{job: n.jobData, state: n.state,
		assignments: map[common.Address]v1.DispatVerificationAssignment{n.wallet: n.phase},
		positions:   map[common.Address]v1.ExecutionPositionsOutput{n.wallet: n.position}, locks: make(map[common.Address]*big.Int)}
	snapshot.round.Arg0 = []common.Address{n.wallet}
	for range len(quotes) - 1 {
		sibling, err := crypto.GenerateKey()
		require.NoError(t, err)
		p.siblings = append(p.siblings, sibling)
		snapshot.round.Arg0 = append(snapshot.round.Arg0, crypto.PubkeyToAddress(sibling.PublicKey))
	}
	p.stateAt[activation.BlockHash] = snapshot.clone()
	n.backend = p
	n.prepare = func(_ context.Context, key *ecdsa.PrivateKey, input []byte) (*types.Transaction, error) {
		n.signed++
		return n.sign(key, uint64(n.signed)+2, input), nil
	}
	p.advance(bondedV1TestConfirmed, precommitTestInitialTime, snapshot)
	return p
}

func setPrecommitTestCommission(t *testing.T, n *bondedV1EvidenceNode, rate int64) {
	t.Helper()
	terms := n.approved.terms
	terms.commissionValue = big.NewInt(rate)
	terms.bondedTerms = hashTestBondedTimeoutTermsV1(t, terms, 1)
	n.approved.terms = terms
	values := map[string]common.Hash{"commissionValue": common.BigToHash(terms.commissionValue), "bondedTerms": terms.bondedTerms}
	for address, code := range map[common.Address]v1.ExpectedCode{n.job.Marketplace: v1.MarketplaceCode, n.approved.escrow: v1.EscrowCode} {
		for _, immutable := range code.Immutables {
			if value, ok := values[immutable.Name]; ok {
				for _, span := range immutable.Ranges {
					copy(n.code[address][span.Start:span.Start+span.Length], value[:])
				}
			}
		}
	}
	n.answers(n.job.Marketplace, values)
	n.answers(n.approved.escrow, map[string]common.Hash{"commissionValue": values["commissionValue"]})
}

func (n *precommitTestNode) header(number, timestamp uint64) *types.Header {
	return &types.Header{Number: new(big.Int).SetUint64(number), Time: timestamp}
}

func (n *precommitTestNode) advance(number, timestamp uint64, state precommitTestSnapshot) {
	n.headers[number] = n.header(number, timestamp)
	n.head = number + scanConfirmationBlocks
	n.headers[n.head] = n.header(n.head, timestamp+1)
	n.bondedDeploymentTestReaderV1.checkpoint = n.headers[number].Hash()
	n.stateAt[n.bondedDeploymentTestReaderV1.checkpoint] = state.clone()
}

func (n *precommitTestNode) tip() precommitTestSnapshot {
	return n.stateAt[n.bondedDeploymentTestReaderV1.checkpoint].clone()
}

func (n *precommitTestNode) restart() *BondedV1Adapter {
	adapter := *n.BondedV1Adapter
	adapter.client = &Client{cfg: n.client.cfg, chainID: n.client.chainID, market: n.client.market}
	return &adapter
}

func (n *precommitTestNode) CodeAtHash(_ context.Context, address common.Address, block common.Hash) ([]byte, error) {
	_, ok := n.stateAt[block]
	require.True(n.t, ok, "code read was not anchored to known block %s", block)
	return n.code[address], nil
}

func (n *precommitTestNode) CallContractAtHash(_ context.Context, call ethereum.CallMsg, block common.Hash) ([]byte, error) {
	state, ok := n.stateAt[block]
	require.True(n.t, ok, "state read was not anchored to known block %s", block)
	require.NotNil(n.t, call.To)
	if len(call.Data) == 4 {
		return n.calls[bondedDeploymentTestCallV1{*call.To, [4]byte(call.Data)}], nil
	}
	var contract *abi.ABI
	var err error
	switch *call.To {
	case n.job.Marketplace:
		contract, err = v1.MarketplaceMetaData.ParseABI()
	case n.approved.stake:
		contract, err = v1.StakeMetaData.ParseABI()
	default:
		n.t.Fatalf("unexpected state target %s", call.To)
	}
	require.NoError(n.t, err)
	method, err := contract.MethodById(call.Data)
	require.NoError(n.t, err)
	args, err := method.Inputs.Unpack(call.Data[4:])
	require.NoError(n.t, err)
	if method.Name != "free" {
		require.Equal(n.t, n.job.JobID, common.Hash(args[0].([32]byte)))
	}
	switch method.Name {
	case "getJob":
		return method.Outputs.Pack(state.job)
	case "getRound":
		return method.Outputs.Pack(state.round.Arg0, state.round.Arg1, state.round.Arg2)
	case "getBondedAdmission":
		return method.Outputs.Pack(state.state)
	case "getAssignment":
		return method.Outputs.Pack(state.assignments[args[1].(common.Address)])
	case "executionPositions":
		position := state.positions[args[1].(common.Address)]
		if position.Amount == nil {
			position.Amount = new(big.Int)
		}
		return method.Outputs.Pack(position.State, position.Amount)
	case "locks":
		lock := state.locks[args[1].(common.Address)]
		if lock == nil {
			lock = new(big.Int)
		}
		return method.Outputs.Pack(lock)
	case "stakeFor":
		return method.Outputs.Pack(big.NewInt(n.quotes[args[1].(*big.Int).Uint64()]))
	case "isDisclosable":
		return method.Outputs.Pack(state.disclosable)
	case "free":
		n.seenFree = true
		return method.Outputs.Pack(n.free)
	default:
		return n.answer(*method, call.Data[4:])
	}
}

func (n *precommitTestNode) FilterLogs(_ context.Context, query ethereum.FilterQuery) ([]types.Log, error) {
	var matched []types.Log
	for _, log := range n.events {
		if query.BlockHash != nil && *query.BlockHash != log.BlockHash ||
			query.FromBlock != nil && log.BlockNumber < query.FromBlock.Uint64() ||
			query.ToBlock != nil && log.BlockNumber > query.ToBlock.Uint64() ||
			len(query.Addresses) != 0 && !slices.Contains(query.Addresses, log.Address) || len(log.Topics) < len(query.Topics) {
			continue
		}
		matches := true
		for index, accepted := range query.Topics {
			if len(accepted) != 0 && !slices.Contains(accepted, log.Topics[index]) {
				matches = false
			}
		}
		if matches {
			matched = append(matched, log)
		}
	}
	return matched, nil
}

func (n *precommitTestNode) addLog(receipt *types.Receipt, contract common.Address, topic common.Hash, miner common.Address, data []byte) *types.Log {
	log := n.eventFor(receipt, contract, topic, data)
	if miner == (common.Address{}) {
		log.Topics = log.Topics[:2]
	} else {
		log.Topics[2] = bondedAddressWordV1(miner)
	}
	n.events = append(n.events, *log)
	return log
}

func (n *precommitTestNode) begin(t *testing.T) BondedV1PrecommitRequest {
	t.Helper()
	r := n.request
	n.broadcastErr = errors.New(bondedV1TestPrivateError)
	sent, err := n.CommitPrecommit(t.Context(), r)
	require.ErrorIs(t, err, ErrBondedV1PrecommitUnconfirmed)
	require.NotContains(t, err.Error(), bondedV1TestPrivateError)
	require.NotEqual(t, common.Hash{}, sent.TxHash)
	r.TxHash = sent.TxHash
	return r
}

func (n *precommitTestNode) includeCommit(state *precommitTestSnapshot, tx *types.Transaction,
	miner common.Address, number uint64, commitment common.Hash) *types.Receipt {
	n.t.Helper()
	rank := len(state.round.Arg1)
	receipt := n.include(tx, number, types.ReceiptStatusSuccessful)
	if rank == 0 {
		state.state.FirstCommitAt = n.headers[number].Time
	}
	state.round.Arg1 = append(state.round.Arg1, miner)
	if len(state.round.Arg1) == int(state.job.Spec.Matches) {
		state.round.Arg2 = true
		state.state.QuorumAt = n.headers[number].Time
		state.state.RevealCutoff = state.state.QuorumAt + 10 + state.job.Spec.DisclosureWindow
		state.disclosable = true
		n.addLog(receipt, n.job.Marketplace, bondedV1AdmissionClosedEvent, common.Address{}, nil)
	}
	lock := big.NewInt(n.quotes[rank])
	state.locks[miner] = lock
	state.positions[miner] = v1.ExecutionPositionsOutput{State: bondedV1PositionCommitted, Amount: lock}
	assignment := state.assignments[miner]
	assignment.Phase, assignment.Commitment = uint8(PhaseCommitted), commitment
	state.assignments[miner] = assignment
	n.addLog(receipt, n.approved.stake, bondedV1ConvertedEvent, miner, common.BigToHash(lock).Bytes())
	n.addLog(receipt, n.job.Marketplace, bondedV1ResultCommittedEvent, miner, commitment.Bytes())
	return receipt
}

func (n *precommitTestNode) addPrecommitBlock(request BondedV1PrecommitRequest, siblingsFirst int, timestamp uint64) *types.Receipt {
	n.headers[precommitTestCommitBlock] = n.header(precommitTestCommitBlock, timestamp)
	snapshot := n.tip()
	for index := range siblingsFirst {
		n.addSiblingCommit(&snapshot, index, precommitTestCommitBlock)
	}
	commitment := n.precommitHash(request)
	receipt := n.includeCommit(&snapshot, n.sent[0], n.wallet, precommitTestCommitBlock, commitment)
	n.advance(precommitTestCommitBlock, timestamp, snapshot)
	return receipt
}

func (n *precommitTestNode) addSiblingCommit(state *precommitTestSnapshot, index int, block uint64) {
	sibling := n.siblings[index]
	miner := crypto.PubkeyToAddress(sibling.PublicKey)
	commitment := common.BigToHash(big.NewInt(71 + int64(index)))
	tx := n.sign(sibling, 1, n.market.PackCommitResult(n.job.JobID, commitment))
	n.includeCommit(state, tx, miner, block, commitment)
}
