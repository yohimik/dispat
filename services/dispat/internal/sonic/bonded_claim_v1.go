//go:build !tinygo

package sonic

import (
	"bytes"
	"errors"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
)

const (
	bondedClaimSignatureV1   = "claimBonded(bytes32,bytes32,bool)"
	bondedClaimedSignatureV1 = "Claimed(bytes32,address)"

	bondedClaimJobOffsetV1         = methodSelectorBytes
	bondedClaimProposalOffsetV1    = bondedClaimJobOffsetV1 + common.HashLength
	bondedClaimReplacementOffsetV1 = bondedClaimProposalOffsetV1 + common.HashLength
	bondedClaimCalldataBytesV1     = bondedClaimReplacementOffsetV1 + common.HashLength
	bondedClaimBooleanByteV1       = common.HashLength - 1
	bondedClaimedTopicCountV1      = 3
	bondedClaimedSignatureIndexV1  = 0
	bondedClaimedJobIndexV1        = 1
	bondedClaimedMinerIndexV1      = 2
	bondedClaimedDataBytesV1       = 0
	bondedClaimZeroValueSignV1     = 0
	bondedClaimEqualChainIDV1      = 0

	bondedClaimInvalidDomainErrorV1     = "Sonic bonded claim evidence requires a verified V1 deployment, job and miner"
	bondedClaimInactiveErrorV1          = "Sonic bonded claim evidence requires an open job and a live reserved assignment"
	bondedClaimHistoryCheckpointErrorV1 = "Sonic bonded claim history and assignment state must use the same canonical head"
	bondedClaimHistoryGenerationErrorV1 = "Sonic bonded claim history count does not match the reserved generation"
	bondedClaimHistoryLogErrorV1        = "Sonic bonded claim history contains a malformed, future or out-of-range Claimed event"
	bondedClaimHistoryOrderErrorV1      = "Sonic bonded claim history is unordered or has inconsistent block or transaction coordinates"
	bondedClaimTransactionErrorV1       = "Sonic bonded claim transaction must be a direct zero-value call from the designated miner to the verified marketplace"
	bondedClaimTransactionChainErrorV1  = "Sonic bonded claim transaction does not carry the verified chain ID"
	bondedClaimCalldataErrorV1          = "Sonic bonded claim transaction must contain exact claimBonded calldata for the job"
	bondedClaimProposalErrorV1          = "Sonic bonded claim transaction contains a zero proposal or noncanonical replacement flag"
	bondedClaimReceiptErrorV1           = "Sonic bonded claim receipt is missing, unsuccessful or does not include the latest claim transaction"
	bondedClaimReceiptEventErrorV1      = "Sonic bonded claim receipt must contain exactly one canonical Claimed event matching the latest claim"
)

var (
	bondedClaimSelectorHashV1    = crypto.Keccak256Hash([]byte(bondedClaimSignatureV1))
	bondedClaimedEventV1         = crypto.Keccak256Hash([]byte(bondedClaimedSignatureV1))
	bondedClaimReplacementWordV1 = common.Hash{bondedClaimBooleanByteV1: readinessTrueABIValue}
)

type bondedClaimCheckpointV1 struct {
	blockNumber uint64
	blockHash   common.Hash
}

// bondedClaimStateV1 comes from the caller's verified deployment and canonical
// reads of the job, round, assignment and generation at checkpoint.
type bondedClaimStateV1 struct {
	domain          bondedReadinessDomainV1
	checkpoint      bondedClaimCheckpointV1
	chainTimestamp  uint64
	creationBlock   uint64
	generation      uint64
	claimDeadline   uint64
	jobID           common.Hash
	miner           common.Address
	assignmentPhase AssignmentPhase
	isJobOpen       bool
	isAdmissionOpen bool
}

// bondedClaimHistoryV1 is the caller's complete canonical Claimed log history
// for this deployment, job and miner from job creation through checkpoint.
// The verifier expects one claim event per transaction and validates the log
// metadata supplied by the caller, including block-wide log indexes.
type bondedClaimHistoryV1 struct {
	checkpoint bondedClaimCheckpointV1
	claims     []types.Log
}

// bondedClaimInclusionV1 carries the authenticated top-level transaction and
// receipt. The caller verifies canonical inclusion and the transaction sender.
type bondedClaimInclusionV1 struct {
	transaction *types.Transaction
	receipt     *types.Receipt
	sender      common.Address
}

// verifyBondedClaimV1 binds the reservation to the most recent direct claim.
// A block and timestamp alone cannot distinguish a release and reclaim in the
// same block. Ordered history binds the transaction to the reserved generation.
func verifyBondedClaimV1(state bondedClaimStateV1, history bondedClaimHistoryV1, inclusion bondedClaimInclusionV1) (bondedReadinessClaimV1, error) {
	if state.domain.chainID == nil || state.domain.chainID.Sign() <= zeroReadinessChainIDSign ||
		state.domain.chainID.BitLen() > maximumReadinessChainIDBits || state.domain.marketplace == (common.Address{}) ||
		state.domain.bondedTerms == (common.Hash{}) || state.jobID == (common.Hash{}) || state.miner == (common.Address{}) {
		return bondedReadinessClaimV1{}, errors.New(bondedClaimInvalidDomainErrorV1)
	}
	if !state.isJobOpen || !state.isAdmissionOpen || state.assignmentPhase != PhaseReserved || state.chainTimestamp >= state.claimDeadline {
		return bondedReadinessClaimV1{}, errors.New(bondedClaimInactiveErrorV1)
	}
	if state.checkpoint.blockHash == (common.Hash{}) || state.checkpoint != history.checkpoint || state.creationBlock > state.checkpoint.blockNumber {
		return bondedReadinessClaimV1{}, errors.New(bondedClaimHistoryCheckpointErrorV1)
	}

	latest, err := findLatestBondedClaimV1(state, history.claims)
	if err != nil {
		return bondedReadinessClaimV1{}, err
	}
	transaction := inclusion.transaction
	if transaction == nil || inclusion.sender != state.miner {
		return bondedReadinessClaimV1{}, errors.New(bondedClaimTransactionErrorV1)
	}
	target := transaction.To()
	if target == nil || *target != state.domain.marketplace || transaction.Value().Sign() != bondedClaimZeroValueSignV1 {
		return bondedReadinessClaimV1{}, errors.New(bondedClaimTransactionErrorV1)
	}
	if !transaction.Protected() || transaction.ChainId().Cmp(state.domain.chainID) != bondedClaimEqualChainIDV1 {
		return bondedReadinessClaimV1{}, errors.New(bondedClaimTransactionChainErrorV1)
	}
	input := transaction.Data()
	if len(input) != bondedClaimCalldataBytesV1 ||
		!bytes.Equal(input[:bondedClaimJobOffsetV1], bondedClaimSelectorHashV1[:methodSelectorBytes]) ||
		common.BytesToHash(input[bondedClaimJobOffsetV1:bondedClaimProposalOffsetV1]) != state.jobID {
		return bondedReadinessClaimV1{}, errors.New(bondedClaimCalldataErrorV1)
	}
	proposal := common.BytesToHash(input[bondedClaimProposalOffsetV1:bondedClaimReplacementOffsetV1])
	replacement := common.BytesToHash(input[bondedClaimReplacementOffsetV1:])
	isReplacement := replacement == bondedClaimReplacementWordV1
	if proposal == (common.Hash{}) || (!isReplacement && replacement != (common.Hash{})) {
		return bondedReadinessClaimV1{}, errors.New(bondedClaimProposalErrorV1)
	}

	receipt := inclusion.receipt
	if receipt == nil || receipt.Status != types.ReceiptStatusSuccessful || receipt.TxHash != transaction.Hash() ||
		receipt.TxHash != latest.TxHash || receipt.BlockHash != latest.BlockHash || receipt.BlockNumber == nil ||
		!receipt.BlockNumber.IsUint64() || receipt.BlockNumber.Uint64() != latest.BlockNumber ||
		receipt.TransactionIndex != latest.TxIndex {
		return bondedReadinessClaimV1{}, errors.New(bondedClaimReceiptErrorV1)
	}
	if !hasExactBondedClaimReceiptV1(state, receipt.Logs, latest) {
		return bondedReadinessClaimV1{}, errors.New(bondedClaimReceiptEventErrorV1)
	}
	return bondedReadinessClaimV1{
		jobID: state.jobID, miner: state.miner, generation: state.generation, proposal: proposal, isReplacement: isReplacement,
	}, nil
}

func findLatestBondedClaimV1(state bondedClaimStateV1, claims []types.Log) (types.Log, error) {
	if state.generation == missingReadinessGeneration || uint64(len(claims)) != state.generation {
		return types.Log{}, errors.New(bondedClaimHistoryGenerationErrorV1)
	}
	transactions := make(map[common.Hash]struct{}, len(claims))
	blockNumbers := make(map[common.Hash]uint64)
	var latest types.Log
	for _, event := range claims {
		if !matchesBondedClaimEventV1(event, state) || event.BlockHash == (common.Hash{}) || event.TxHash == (common.Hash{}) ||
			event.BlockNumber < state.creationBlock || event.BlockNumber > state.checkpoint.blockNumber ||
			(event.BlockHash == state.checkpoint.blockHash) != (event.BlockNumber == state.checkpoint.blockNumber) {
			return types.Log{}, errors.New(bondedClaimHistoryLogErrorV1)
		}
		blockNumber, seenBlock := blockNumbers[event.BlockHash]
		_, seenTransaction := transactions[event.TxHash]
		if seenTransaction || (seenBlock && blockNumber != event.BlockNumber) ||
			(latest.BlockHash != (common.Hash{}) && !followsBondedClaimV1(latest, event)) {
			return types.Log{}, errors.New(bondedClaimHistoryOrderErrorV1)
		}
		blockNumbers[event.BlockHash] = event.BlockNumber
		transactions[event.TxHash] = struct{}{}
		latest = event
	}
	return latest, nil
}

func followsBondedClaimV1(previous, current types.Log) bool {
	if current.BlockNumber != previous.BlockNumber {
		return current.BlockNumber > previous.BlockNumber
	}
	return current.BlockHash == previous.BlockHash && current.TxIndex > previous.TxIndex && current.Index > previous.Index
}

func matchesBondedClaimEventV1(event types.Log, state bondedClaimStateV1) bool {
	return !event.Removed && event.Address == state.domain.marketplace &&
		len(event.Topics) == bondedClaimedTopicCountV1 && len(event.Data) == bondedClaimedDataBytesV1 &&
		event.Topics[bondedClaimedSignatureIndexV1] == bondedClaimedEventV1 && event.Topics[bondedClaimedJobIndexV1] == state.jobID &&
		event.Topics[bondedClaimedMinerIndexV1] == common.BytesToHash(state.miner[:])
}

func hasExactBondedClaimReceiptV1(state bondedClaimStateV1, logs []*types.Log, latest types.Log) bool {
	var previous *types.Log
	var matched bool
	for _, event := range logs {
		if event == nil || event.Removed || event.BlockNumber != latest.BlockNumber ||
			event.BlockHash != latest.BlockHash || event.TxHash != latest.TxHash || event.TxIndex != latest.TxIndex ||
			(previous != nil && previous.Index >= event.Index) {
			return false
		}
		previous = event
		if event.Address != state.domain.marketplace || len(event.Topics) <= bondedClaimedSignatureIndexV1 ||
			event.Topics[bondedClaimedSignatureIndexV1] != bondedClaimedEventV1 {
			continue
		}
		if matched || !matchesBondedClaimEventV1(*event, state) || event.Index != latest.Index {
			return false
		}
		matched = true
	}
	return matched
}
