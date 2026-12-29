//go:build !tinygo

package sonic

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"math"
	"math/big"
	"slices"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"

	v1 "github.com/yohimik/dispat/services/dispat/internal/sonic/bindings/v1"
)

const (
	bondedV1MinimumQuorum     = 2
	bondedV1MaximumQuorum     = 3
	bondedV1PositionCommitted = 2
	bondedV1PositionRetired   = 3
	bondedV1RetirementWords   = 2
	bondedV1AbsentRank        = -1
)

var (
	bondedV1ResultCommittedEvent = crypto.Keccak256Hash([]byte("ResultCommitted(bytes32,address,bytes32)"))
	bondedV1ResultRevealedEvent  = crypto.Keccak256Hash([]byte("ResultRevealed(bytes32,address,bytes32)"))
	bondedV1AdmissionClosedEvent = crypto.Keccak256Hash([]byte("AdmissionClosed(bytes32)"))
	bondedV1ConvertedEvent       = crypto.Keccak256Hash([]byte("ExecutionConverted(bytes32,address,uint256)"))
	bondedV1RetiredEvent         = crypto.Keccak256Hash([]byte("ExecutionRetired(bytes32,address,uint256,uint256)"))
)

func (view bondedV1View) precommitRound(ctx context.Context, job v1.DispatMarketplaceJob, id common.Hash) (v1.GetRoundOutput, error) {
	a := view.adapter
	if job.Spec.Matches < bondedV1MinimumQuorum || job.Spec.Matches > bondedV1MaximumQuorum || job.Spec.Matches != job.Spec.MaximumMiners {
		return v1.GetRoundOutput{}, fmt.Errorf("%w: unsupported native quorum", errBondedV1Precommit)
	}
	round, err := readBondedV1(ctx, view, bondedV1Call[v1.GetRoundOutput]{a.identity.Marketplace, a.market.PackGetRound(id), a.market.UnpackGetRound})
	if err != nil {
		return v1.GetRoundOutput{}, err
	}
	if len(round.Arg0) > int(job.Spec.MaximumMiners) || len(round.Arg1) > int(job.Spec.Matches) ||
		!hasUniqueBondedV1Miners(round.Arg0) || !hasUniqueBondedV1Miners(round.Arg1) {
		return v1.GetRoundOutput{}, fmt.Errorf("%w: malformed round miners or commitment order", errBondedV1Precommit)
	}
	return round, nil
}

func hasUniqueBondedV1Miners(miners []common.Address) bool {
	seen := make(map[common.Address]bool, len(miners))
	for _, miner := range miners {
		if miner == (common.Address{}) || seen[miner] {
			return false
		}
		seen[miner] = true
	}
	return true
}

func bondedV1AppendRank(order []common.Address, miner common.Address) int {
	for rank, account := range order {
		if account == miner {
			return rank
		}
	}
	return bondedV1AbsentRank
}

func (view bondedV1View) precommitState(ctx context.Context, attempt bondedV1Attempt) (v1.DispatBondedAdmissionV1State, error) {
	a := view.adapter
	return readBondedV1(ctx, view, bondedV1Call[v1.DispatBondedAdmissionV1State]{a.identity.Marketplace,
		a.market.PackGetBondedAdmission(attempt.job.JobID, attempt.miner), a.market.UnpackGetBondedAdmission})
}

func (view bondedV1View) precommitPosition(ctx context.Context, attempt bondedV1Attempt) (v1.ExecutionPositionsOutput, error) {
	a := view.adapter
	return readBondedV1(ctx, view, bondedV1Call[v1.ExecutionPositionsOutput]{a.approved.stake,
		a.vault.PackExecutionPositions(attempt.job.JobID, attempt.miner), a.vault.UnpackExecutionPositions})
}

func (view bondedV1View) precommitRankQuote(ctx context.Context, id common.Hash, rank int) (*big.Int, error) {
	a := view.adapter
	quote, err := readBondedV1(ctx, view, bondedV1Call[*big.Int]{a.identity.Marketplace, a.market.PackStakeFor(id, big.NewInt(int64(rank))), a.market.UnpackStakeFor})
	if err != nil {
		return nil, err
	}
	if quote == nil || quote.Sign() <= 0 {
		return nil, fmt.Errorf("%w: nonpositive stake quote for append rank %d", errBondedV1Precommit, rank)
	}
	return quote, nil
}

func (view bondedV1View) precommitQuote(ctx context.Context, request BondedV1PrecommitRequest) (BondedV1PrecommitQuote, error) {
	a, attempt := view.adapter, request.Readiness.Claim.attempt()
	activation, err := view.activation(ctx, request.Readiness, request.Readiness.ActivationTxHash)
	if err != nil {
		return BondedV1PrecommitQuote{}, err
	}
	job, err := view.job(ctx, attempt.job.JobID)
	if err != nil {
		return BondedV1PrecommitQuote{}, err
	}
	round, err := view.precommitRound(ctx, job, attempt.job.JobID)
	if err != nil {
		return BondedV1PrecommitQuote{}, err
	}
	if round.Arg2 || len(round.Arg1) >= int(job.Spec.Matches) || bondedV1AppendRank(round.Arg1, attempt.miner) != bondedV1AbsentRank ||
		bondedV1AppendRank(round.Arg0, attempt.miner) == bondedV1AbsentRank {
		return BondedV1PrecommitQuote{}, fmt.Errorf("%w: roster is closed, full, or not an uncommitted seat", errBondedV1Precommit)
	}
	assignment, err := view.assignment(ctx, attempt)
	if err != nil {
		return BondedV1PrecommitQuote{}, err
	}
	if AssignmentPhase(assignment.Phase) != PhaseExecuting || assignment.Deadline != activation.Deadline ||
		assignment.Commitment != (common.Hash{}) || assignment.Digest != (common.Hash{}) {
		return BondedV1PrecommitQuote{}, fmt.Errorf("%w: executing assignment differs from the verified activation", errBondedV1Precommit)
	}
	cutoff := min(activation.Deadline, job.Spec.ExpiresAt)
	if err := view.precommitInclusionWindow(ctx, cutoff, request.InclusionMarginSeconds); err != nil {
		return BondedV1PrecommitQuote{}, err
	}
	quote := BondedV1PrecommitQuote{Checkpoint: view.at, Commitment: a.precommitHash(request), NextRank: len(round.Arg1),
		Deadline: cutoff, ReserveWei: activation.ReserveWei}
	for rank := quote.NextRank; rank < int(job.Spec.Matches); rank++ {
		stake, err := view.precommitRankQuote(ctx, attempt.job.JobID, rank)
		if err != nil {
			return BondedV1PrecommitQuote{}, err
		}
		if stake.Cmp(quote.ReserveWei) > 0 {
			return BondedV1PrecommitQuote{}, fmt.Errorf("%w: tagged reserve cannot cover append rank %d", errBondedV1Precommit, rank)
		}
		if rank == quote.NextRank {
			quote.RankWei = stake
		}
	}
	if _, err := a.checkpointHeader(ctx, view.at); err != nil {
		return BondedV1PrecommitQuote{}, err
	}
	return quote, nil
}

func (view bondedV1View) precommitInclusionWindow(ctx context.Context, cutoff, margin uint64) error {
	a := view.adapter
	number, err := a.backend.BlockNumber(ctx)
	if err != nil {
		return bondedDeploymentReadErrorV1("head block for V1 inclusion", err)
	}
	header, err := readBondedHeaderV1(ctx, a.backend, number)
	if err != nil {
		return err
	}
	if number < view.at.BlockNumber || header.Time < view.at.Timestamp || number == view.at.BlockNumber && header.Hash() != view.at.BlockHash {
		return fmt.Errorf("%w: head does not agree with the confirmed checkpoint", errBondedDeploymentCanonicalV1)
	}
	if margin == 0 || header.Time >= cutoff || cutoff-header.Time <= margin {
		return fmt.Errorf("%w: insufficient time before the exclusive deadline", errBondedV1Precommit)
	}
	_, err = a.checkpointHeader(ctx, view.at)
	return err
}

func (view bondedV1View) precommitBlock(inclusion bondedV1Inclusion) bondedV1View {
	return bondedV1View{adapter: view.adapter, at: BondedV1Checkpoint{
		BlockNumber: inclusion.receipt.BlockNumber.Uint64(), BlockHash: inclusion.receipt.BlockHash, Timestamp: inclusion.timestamp}}
}

func precedesBondedV1Transaction(before, after *types.Receipt) bool {
	switch before.BlockNumber.Cmp(after.BlockNumber) {
	case -1:
		return true
	case 0:
		return before.BlockHash == after.BlockHash && before.TransactionIndex < after.TransactionIndex
	default:
		return false
	}
}

func (view bondedV1View) precommitInclusion(ctx context.Context, request BondedV1PrecommitRequest) (BondedV1PrecommitEvidence, error) {
	a, attempt := view.adapter, request.Readiness.Claim.attempt()
	included, err := view.inclusion(ctx, request.TxHash)
	if err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	commitment := a.precommitHash(request)
	if included.receipt.Status != types.ReceiptStatusSuccessful ||
		!included.matches(attempt.job.Marketplace, attempt.miner, a.market.PackCommitResult(attempt.job.JobID, commitment)) {
		return BondedV1PrecommitEvidence{}, fmt.Errorf("%w: result receipt differs from the signed commitment", errBondedV1Precommit)
	}
	activationInclusion, err := view.inclusion(ctx, request.Readiness.ActivationTxHash)
	if err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	if !precedesBondedV1Transaction(activationInclusion.receipt, included.receipt) {
		return BondedV1PrecommitEvidence{}, fmt.Errorf("%w: activation must precede the commitment", errBondedV1Precommit)
	}
	activation, err := view.precommitBlock(activationInclusion).activation(ctx, request.Readiness, request.Readiness.ActivationTxHash)
	if err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	if included.timestamp < activationInclusion.timestamp || included.timestamp >= activation.Deadline {
		return BondedV1PrecommitEvidence{}, fmt.Errorf("%w: commitment inclusion is outside the activated execution window", errBondedV1Precommit)
	}
	atCommit := view.precommitBlock(included)
	proof, err := atCommit.precommitConversion(ctx, request, included, activation, commitment)
	if err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	if view.at.BlockNumber != atCommit.at.BlockNumber {
		position, err := view.precommitPosition(ctx, attempt)
		if err != nil {
			return BondedV1PrecommitEvidence{}, err
		}
		if position.State == bondedV1PositionRetired && position.Amount.Sign() == 0 {
			if err := view.verifyPrecommitRetirement(ctx, attempt, included, proof.LockWei); err != nil {
				return BondedV1PrecommitEvidence{}, err
			}
			proof.IsRetired = true
		} else if position.State != bondedV1PositionCommitted || position.Amount.Cmp(proof.LockWei) != 0 {
			return BondedV1PrecommitEvidence{}, fmt.Errorf("%w: current tagged position contradicts the conversion", errBondedV1Precommit)
		}
	}
	if _, err := a.checkpointHeader(ctx, view.at); err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	proof.Checkpoint = view.at
	return proof, nil
}

func (view bondedV1View) precommitConversion(ctx context.Context, request BondedV1PrecommitRequest,
	included bondedV1Inclusion, activation BondedV1Activation, commitment common.Hash) (BondedV1PrecommitEvidence, error) {
	a, attempt := view.adapter, request.Readiness.Claim.attempt()
	job, err := view.job(ctx, attempt.job.JobID)
	if err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	if included.timestamp >= job.Spec.ExpiresAt {
		return BondedV1PrecommitEvidence{}, fmt.Errorf("%w: commitment inclusion is outside the job window", errBondedV1Precommit)
	}
	round, err := view.precommitRound(ctx, job, attempt.job.JobID)
	if err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	rank := bondedV1AppendRank(round.Arg1, attempt.miner)
	if rank == bondedV1AbsentRank {
		return BondedV1PrecommitEvidence{}, fmt.Errorf("%w: miner absent from the canonical append order", errBondedV1Precommit)
	}
	state, err := view.precommitState(ctx, attempt)
	if err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	assignment, err := view.assignment(ctx, attempt)
	if err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	if state.ClaimGeneration != request.Readiness.Claim.Generation || assignment.Deadline != activation.Deadline ||
		assignment.Commitment != commitment || !matchesBondedV1Opening(assignment, request.Digest, false) {
		return BondedV1PrecommitEvidence{}, fmt.Errorf("%w: included commitment differs from the assignment", errBondedV1Precommit)
	}
	quote, err := view.precommitRankQuote(ctx, attempt.job.JobID, rank)
	if err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	position, err := view.precommitPosition(ctx, attempt)
	if err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	if position.State != bondedV1PositionCommitted || position.Amount.Cmp(quote) != 0 {
		// An end-of-block retired position supplies no intermediate lock.
		// Preserve the original receipt for a later ordered-state proof.
		return BondedV1PrecommitEvidence{}, fmt.Errorf("%w: receipt block has no matching committed position", errBondedV1Precommit)
	}
	lock, err := readBondedV1(ctx, view, bondedV1Call[*big.Int]{a.identity.Marketplace,
		a.market.PackLocks(attempt.job.JobID, attempt.miner), a.market.UnpackLocks})
	if err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	if lock.Cmp(quote) != 0 || quote.Cmp(activation.ReserveWei) > 0 {
		return BondedV1PrecommitEvidence{}, fmt.Errorf("%w: market lock does not match the authorized append quote", errBondedV1Precommit)
	}
	converted, err := included.event(bondedV1Event{a.approved.stake, bondedV1ConvertedEvent, attempt})
	if err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	committed, err := included.event(bondedV1Event{a.identity.Marketplace, bondedV1ResultCommittedEvent, attempt})
	if err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	if converted.Index >= committed.Index || !bytes.Equal(converted.Data, common.BigToHash(quote).Bytes()) ||
		!bytes.Equal(committed.Data, commitment.Bytes()) {
		return BondedV1PrecommitEvidence{}, fmt.Errorf("%w: commitment or conversion events disagree with the actual rank", errBondedV1Precommit)
	}
	if err := view.verifyPrecommitBlockOrder(ctx, attempt.job, round.Arg1, *committed); err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	if _, err := a.checkpointHeader(ctx, view.at); err != nil {
		return BondedV1PrecommitEvidence{}, err
	}
	return BondedV1PrecommitEvidence{TxHash: committed.TxHash, Commitment: commitment, BlockHash: committed.BlockHash,
		BlockNumber: committed.BlockNumber, TxIndex: committed.TxIndex, LogIndex: committed.Index, Rank: rank,
		ReserveWei: activation.ReserveWei, LockWei: quote, SurplusWei: new(big.Int).Sub(activation.ReserveWei, quote)}, nil
}

func matchesBondedV1Opening(assignment v1.DispatVerificationAssignment, digest common.Hash, requireUnrevealed bool) bool {
	switch AssignmentPhase(assignment.Phase) {
	case PhaseCommitted:
		return assignment.Digest == (common.Hash{})
	case PhaseRevealed:
		return !requireUnrevealed && assignment.Digest == digest
	default:
		return false
	}
}

// A historical block query sees the end of the block. The canonical receipts
// of its append transactions fix the order even when siblings share a block.
func (view bondedV1View) verifyPrecommitBlockOrder(ctx context.Context, job BondedV1JobRef, roster []common.Address, target types.Log) error {
	a := view.adapter
	logs, err := a.backend.FilterLogs(ctx, ethereum.FilterQuery{BlockHash: &view.at.BlockHash,
		Addresses: []common.Address{job.Marketplace}, Topics: [][]common.Hash{{bondedV1ResultCommittedEvent}, {job.JobID}}})
	if err != nil {
		return bondedDeploymentReadErrorV1("V1 append history", err)
	}
	if len(logs) == 0 || len(logs) > len(roster) {
		return fmt.Errorf("%w: commitment block has no consistent append history", errBondedV1Precommit)
	}
	slices.SortFunc(logs, func(a, b types.Log) int { return cmp.Compare(a.TxIndex, b.TxIndex) })
	seenTarget := false
	for offset, log := range logs {
		rank := len(roster) - len(logs) + offset
		miner := roster[rank]
		if log.BlockHash != view.at.BlockHash || log.BlockNumber != view.at.BlockNumber || log.Address != job.Marketplace ||
			len(log.Topics) != 3 || log.Topics[0] != bondedV1ResultCommittedEvent || log.Topics[1] != job.JobID ||
			log.Topics[2] != bondedAddressWordV1(miner) || len(log.Data) != common.HashLength ||
			offset > 0 && (log.TxIndex <= logs[offset-1].TxIndex || log.Index <= logs[offset-1].Index) {
			return fmt.Errorf("%w: same-block append history differs from the canonical order", errBondedV1Precommit)
		}
		included, err := view.precommitCanonicalLog(ctx, log)
		if err != nil {
			return err
		}
		if !included.matches(job.Marketplace, miner, a.market.PackCommitResult(job.JobID, common.BytesToHash(log.Data))) {
			return fmt.Errorf("%w: append history is not the miner's direct commitment call", errBondedV1Precommit)
		}
		seenTarget = seenTarget || log.TxHash == target.TxHash && log.Index == target.Index
	}
	if !seenTarget {
		return fmt.Errorf("%w: the commitment receipt is missing from its block history", errBondedV1Precommit)
	}
	return nil
}

func (view bondedV1View) precommitCanonicalLog(ctx context.Context, wanted types.Log) (bondedV1Inclusion, error) {
	included, err := view.inclusion(ctx, wanted.TxHash)
	if err != nil {
		return bondedV1Inclusion{}, err
	}
	if wanted.Removed || included.receipt.Status != types.ReceiptStatusSuccessful ||
		wanted.TxIndex != included.receipt.TransactionIndex || wanted.BlockHash != included.receipt.BlockHash ||
		wanted.BlockNumber != included.receipt.BlockNumber.Uint64() {
		return bondedV1Inclusion{}, fmt.Errorf("%w: event does not match a successful canonical receipt", errBondedV1Transaction)
	}
	var matches int
	for _, log := range included.receipt.Logs {
		if log != nil && log.Address == wanted.Address && slices.Equal(log.Topics, wanted.Topics) {
			if log.Removed || log.TxHash != wanted.TxHash || log.BlockHash != wanted.BlockHash || log.BlockNumber != wanted.BlockNumber ||
				log.TxIndex != wanted.TxIndex || log.Index != wanted.Index || !bytes.Equal(log.Data, wanted.Data) {
				return bondedV1Inclusion{}, fmt.Errorf("%w: event contradicts its receipt log", errBondedV1Transaction)
			}
			matches++
		}
	}
	if matches != 1 {
		return bondedV1Inclusion{}, fmt.Errorf("%w: canonical receipt log is missing or ambiguous", errBondedV1Transaction)
	}
	return included, nil
}

func (view bondedV1View) verifyPrecommitRetirement(ctx context.Context, attempt bondedV1Attempt, committed bondedV1Inclusion, lock *big.Int) error {
	a := view.adapter
	logs, err := a.backend.FilterLogs(ctx, ethereum.FilterQuery{
		FromBlock: committed.receipt.BlockNumber, ToBlock: new(big.Int).SetUint64(view.at.BlockNumber),
		Addresses: []common.Address{a.approved.stake}, Topics: [][]common.Hash{{bondedV1RetiredEvent}, {attempt.job.JobID}, {bondedAddressWordV1(attempt.miner)}}})
	if err != nil {
		return bondedDeploymentReadErrorV1("V1 tagged retirement", err)
	}
	if len(logs) != 1 || logs[0].Address != a.approved.stake || len(logs[0].Topics) != 3 || logs[0].Topics[0] != bondedV1RetiredEvent ||
		logs[0].Topics[1] != attempt.job.JobID || logs[0].Topics[2] != bondedAddressWordV1(attempt.miner) ||
		len(logs[0].Data) != common.HashLength*bondedV1RetirementWords {
		return fmt.Errorf("%w: no unique tagged retirement follows the conversion", errBondedV1Precommit)
	}
	retired, err := view.precommitCanonicalLog(ctx, logs[0])
	if err != nil {
		return err
	}
	amount := new(big.Int).SetBytes(logs[0].Data[:common.HashLength])
	debit := new(big.Int).SetBytes(logs[0].Data[common.HashLength:])
	if !precedesBondedV1Transaction(committed.receipt, retired.receipt) || amount.Cmp(lock) != 0 || debit.Cmp(amount) > 0 {
		return fmt.Errorf("%w: retirement does not follow or match the converted lock", errBondedV1Precommit)
	}
	return nil
}

type bondedV1DisclosureCheck struct {
	request           BondedV1PrecommitRequest
	requireUnrevealed bool
	before            *types.Receipt
}

func (view bondedV1View) precommitDisclosure(ctx context.Context, check bondedV1DisclosureCheck) (BondedV1DisclosureEvidence, error) {
	request := check.request
	a, attempt := view.adapter, request.Readiness.Claim.attempt()
	proof, err := view.precommitInclusion(ctx, request)
	if err != nil {
		return BondedV1DisclosureEvidence{}, err
	}
	job, err := view.job(ctx, attempt.job.JobID)
	if err != nil {
		return BondedV1DisclosureEvidence{}, err
	}
	round, err := view.precommitRound(ctx, job, attempt.job.JobID)
	if err != nil {
		return BondedV1DisclosureEvidence{}, err
	}
	if proof.IsRetired || job.Status != bondedV1StatusOpen || !round.Arg2 || len(round.Arg1) != int(job.Spec.Matches) ||
		len(round.Arg0) != len(round.Arg1) || bondedV1AppendRank(round.Arg1, attempt.miner) != proof.Rank {
		return BondedV1DisclosureEvidence{}, fmt.Errorf("%w: a full frozen roster with the confirmed miner is required", errBondedV1Disclosure)
	}
	var lastCommitment common.Hash
	for _, miner := range round.Arg1 {
		assignment, err := view.assignment(ctx, bondedV1Attempt{job: attempt.job, miner: miner})
		if err != nil {
			return BondedV1DisclosureEvidence{}, err
		}
		if !slices.Contains(round.Arg0, miner) || assignment.Commitment == (common.Hash{}) ||
			!matchesBondedV1Opening(assignment, assignment.Digest, false) ||
			AssignmentPhase(assignment.Phase) == PhaseRevealed && assignment.Digest == (common.Hash{}) {
			return BondedV1DisclosureEvidence{}, fmt.Errorf("%w: frozen roster includes an invalid commitment", errBondedV1Disclosure)
		}
		if miner == attempt.miner && (assignment.Commitment != proof.Commitment || !matchesBondedV1Opening(assignment, request.Digest, check.requireUnrevealed)) {
			return BondedV1DisclosureEvidence{}, fmt.Errorf("%w: frozen roster does not carry the matching opening", errBondedV1Disclosure)
		}
		lastCommitment = assignment.Commitment
	}
	state, err := view.precommitState(ctx, attempt)
	if err != nil {
		return BondedV1DisclosureEvidence{}, err
	}
	if state.ClaimGeneration != request.Readiness.Claim.Generation || state.FirstCommitAt == 0 || state.QuorumAt < state.FirstCommitAt ||
		state.QuorumAt > view.at.Timestamp {
		return BondedV1DisclosureEvidence{}, fmt.Errorf("%w: frozen quorum time or generation is inconsistent", errBondedV1Disclosure)
	}
	last := bondedV1Attempt{job: attempt.job, miner: round.Arg1[len(round.Arg1)-1]}
	quorum, err := view.verifyPrecommitQuorum(ctx, last, proof, state.QuorumAt, lastCommitment)
	if err != nil {
		return BondedV1DisclosureEvidence{}, err
	}
	if check.before != nil && !precedesBondedV1Transaction(quorum, check.before) {
		return BondedV1DisclosureEvidence{}, fmt.Errorf("%w: quorum closure must precede the reveal", errBondedV1Disclosure)
	}
	cutoff, err := bondedV1DisclosureCutoff(a.approved.terms, job.Spec, state.QuorumAt)
	if err != nil {
		return BondedV1DisclosureEvidence{}, err
	}
	flag, err := readBondedV1(ctx, view, bondedV1Call[bool]{a.identity.Marketplace,
		a.market.PackIsDisclosable(attempt.job.JobID), a.market.UnpackIsDisclosable})
	if err != nil {
		return BondedV1DisclosureEvidence{}, err
	}
	if !flag || cutoff != state.RevealCutoff || view.at.Timestamp >= cutoff {
		return BondedV1DisclosureEvidence{}, fmt.Errorf("%w: disclosure flag and exclusive cutoff do not agree", errBondedV1Disclosure)
	}
	if _, err := a.checkpointHeader(ctx, view.at); err != nil {
		return BondedV1DisclosureEvidence{}, err
	}
	return BondedV1DisclosureEvidence{Checkpoint: view.at, QuorumAt: state.QuorumAt, Cutoff: cutoff}, nil
}

func bondedV1DisclosureCutoff(terms bondedTimeoutTermsV1, spec v1.MarketTypesJobSpec, quorumAt uint64) (uint64, error) {
	timing, err := verifyBondedTimeoutTermsV1(terms)
	if err != nil {
		return 0, err
	}
	if spec.DisclosureWindow < bondedTimeoutMinimumDisclosureSecondsV1 || spec.DisclosureWindow > bondedTimeoutMaximumDisclosureSecondsV1 ||
		spec.ExpiresAt <= bondedTimeoutAcceptanceSecondsV1 {
		return 0, fmt.Errorf("%w: invalid job disclosure bounds", errBondedV1Disclosure)
	}
	span := timing[bondedTimeoutQuorumSlotV1] + spec.DisclosureWindow
	if quorumAt > math.MaxUint64-span {
		return 0, fmt.Errorf("%w: disclosure time overflows", errBondedV1Disclosure)
	}
	return min(quorumAt+span, spec.ExpiresAt-bondedTimeoutAcceptanceSecondsV1), nil
}

func (view bondedV1View) verifyPrecommitQuorum(ctx context.Context, last bondedV1Attempt, proof BondedV1PrecommitEvidence,
	quorumAt uint64, commitment common.Hash) (*types.Receipt, error) {
	a := view.adapter
	logs, err := a.backend.FilterLogs(ctx, ethereum.FilterQuery{
		FromBlock: new(big.Int).SetUint64(proof.BlockNumber), ToBlock: new(big.Int).SetUint64(view.at.BlockNumber),
		Addresses: []common.Address{last.job.Marketplace}, Topics: [][]common.Hash{{bondedV1AdmissionClosedEvent}, {last.job.JobID}}})
	if err != nil {
		return nil, bondedDeploymentReadErrorV1("V1 quorum closure", err)
	}
	if len(logs) != 1 || logs[0].Address != last.job.Marketplace || len(logs[0].Topics) != 2 ||
		logs[0].Topics[0] != bondedV1AdmissionClosedEvent || logs[0].Topics[1] != last.job.JobID || len(logs[0].Data) != 0 {
		return nil, fmt.Errorf("%w: no unique canonical quorum closure", errBondedV1Disclosure)
	}
	closed, err := view.precommitCanonicalLog(ctx, logs[0])
	if err != nil {
		return nil, err
	}
	if closed.timestamp != quorumAt || logs[0].BlockNumber < proof.BlockNumber ||
		logs[0].BlockNumber == proof.BlockNumber && (logs[0].BlockHash != proof.BlockHash || logs[0].TxIndex < proof.TxIndex ||
			logs[0].TxIndex == proof.TxIndex && logs[0].TxHash != proof.TxHash) ||
		!closed.matches(last.job.Marketplace, last.miner, a.market.PackCommitResult(last.job.JobID, commitment)) {
		return nil, fmt.Errorf("%w: recorded quorum did not close at the last append", errBondedV1Disclosure)
	}
	appended, err := closed.event(bondedV1Event{last.job.Marketplace, bondedV1ResultCommittedEvent, last})
	if err != nil {
		return nil, err
	}
	if logs[0].Index >= appended.Index || !bytes.Equal(appended.Data, commitment.Bytes()) {
		return nil, fmt.Errorf("%w: quorum closure is not ordered within the last commitment", errBondedV1Disclosure)
	}
	return closed.receipt, nil
}

func (view bondedV1View) precommitReveal(ctx context.Context, request BondedV1PrecommitRequest, revealHash common.Hash) (BondedV1RevealEvidence, error) {
	a, attempt := view.adapter, request.Readiness.Claim.attempt()
	included, err := view.inclusion(ctx, revealHash)
	if err != nil {
		return BondedV1RevealEvidence{}, err
	}
	if included.receipt.Status != types.ReceiptStatusSuccessful ||
		!included.matches(attempt.job.Marketplace, attempt.miner, a.market.PackReveal(attempt.job.JobID, request.Digest, request.Salt)) {
		return BondedV1RevealEvidence{}, fmt.Errorf("%w: included reveal is not the signed opening", errBondedV1Disclosure)
	}
	committed, err := view.inclusion(ctx, request.TxHash)
	if err != nil {
		return BondedV1RevealEvidence{}, err
	}
	if !precedesBondedV1Transaction(committed.receipt, included.receipt) {
		return BondedV1RevealEvidence{}, fmt.Errorf("%w: commitment must precede the reveal", errBondedV1Disclosure)
	}
	atReveal := view.precommitBlock(included)
	if _, err := atReveal.precommitDisclosure(ctx, bondedV1DisclosureCheck{request: request, before: included.receipt}); err != nil {
		return BondedV1RevealEvidence{}, err
	}
	assignment, err := atReveal.assignment(ctx, attempt)
	if err != nil {
		return BondedV1RevealEvidence{}, err
	}
	log, err := included.event(bondedV1Event{attempt.job.Marketplace, bondedV1ResultRevealedEvent, attempt})
	if err != nil {
		return BondedV1RevealEvidence{}, err
	}
	if AssignmentPhase(assignment.Phase) != PhaseRevealed || assignment.Digest != request.Digest || !bytes.Equal(log.Data, request.Digest.Bytes()) {
		return BondedV1RevealEvidence{}, fmt.Errorf("%w: reveal state or event differs from the signed digest", errBondedV1Disclosure)
	}
	if _, err := a.checkpointHeader(ctx, atReveal.at); err != nil {
		return BondedV1RevealEvidence{}, err
	}
	if _, err := a.checkpointHeader(ctx, view.at); err != nil {
		return BondedV1RevealEvidence{}, err
	}
	return BondedV1RevealEvidence{Checkpoint: view.at, TxHash: revealHash, Digest: request.Digest,
		BlockNumber: log.BlockNumber, BlockHash: log.BlockHash, TxIndex: log.TxIndex, LogIndex: log.Index}, nil
}
