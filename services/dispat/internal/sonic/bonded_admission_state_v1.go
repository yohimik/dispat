//go:build !tinygo

package sonic

import (
	"context"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	v1 "github.com/yohimik/dispat/services/dispat/internal/sonic/bindings/v1"
)

const (
	bondedV1StatusMissing = iota
	bondedV1StatusOpen
	bondedV1StatusAccepted
	bondedV1StatusCancelled
	bondedV1StatusExpired
	bondedV1StatusChallengeable
	bondedV1StatusDisputed
	bondedV1StatusSilenced
)

const bondedV1PositionReserved = 1

var bondedV1StatusNames = [...]string{
	bondedV1StatusMissing: "missing", bondedV1StatusOpen: "open", bondedV1StatusAccepted: "accepted",
	bondedV1StatusCancelled: "cancelled", bondedV1StatusExpired: "expired", bondedV1StatusChallengeable: "challengeable",
	bondedV1StatusDisputed: "disputed", bondedV1StatusSilenced: "silenced",
}

type bondedV1Call[T any] struct {
	address common.Address
	input   []byte
	unpack  func([]byte) (T, error)
}

type bondedV1View struct {
	adapter *BondedV1Adapter
	at      BondedV1Checkpoint
}

func readBondedV1[T any](ctx context.Context, view bondedV1View, call bondedV1Call[T]) (T, error) {
	var zero T
	output, err := view.adapter.backend.CallContractAtHash(ctx, ethereum.CallMsg{To: &call.address, Data: call.input}, view.at.BlockHash)
	if err != nil {
		return zero, bondedDeploymentReadErrorV1("V1 contract state", err)
	}
	value, err := call.unpack(output)
	if err != nil {
		return zero, fmt.Errorf("%w: malformed V1 contract reply at %s", errBondedDeploymentCanonicalV1, call.address.Hex())
	}
	return value, nil
}

type bondedV1Attempt struct {
	job   BondedV1JobRef
	miner common.Address
}

// Admission reads assignment phase, capacity, timing and eligibility at the
// verified checkpoint. The caller chooses its immutable proposal class.
func (a *BondedV1Adapter) Admission(ctx context.Context, ref BondedV1JobRef, miner common.Address) (BondedV1Admission, error) {
	attempt := bondedV1Attempt{job: ref, miner: miner}
	view, err := a.admissionView(ctx, attempt)
	if err != nil {
		return BondedV1Admission{}, err
	}
	admission, err := view.admission(ctx, attempt)
	if err != nil {
		return BondedV1Admission{}, err
	}
	if _, err := a.checkpointHeader(ctx, view.at); err != nil {
		return BondedV1Admission{}, err
	}
	return admission, nil
}

func (a *BondedV1Adapter) admissionView(ctx context.Context, attempt bondedV1Attempt) (bondedV1View, error) {
	if err := a.validJob(attempt.job); err != nil {
		return bondedV1View{}, err
	}
	if attempt.miner == (common.Address{}) {
		return bondedV1View{}, errBondedV1Admission
	}
	checkpoint, err := a.checkpoint(ctx)
	return bondedV1View{adapter: a, at: checkpoint}, err
}

func (view bondedV1View) job(ctx context.Context, id common.Hash) (v1.DispatMarketplaceJob, error) {
	a := view.adapter
	job, err := readBondedV1(ctx, view, bondedV1Call[v1.DispatMarketplaceJob]{a.identity.Marketplace, a.market.PackGetJob(id), a.market.UnpackGetJob})
	if err != nil {
		return v1.DispatMarketplaceJob{}, err
	}
	if job.Status == bondedV1StatusMissing || int(job.Status) >= len(bondedV1StatusNames) || !job.Spec.Bonded {
		return v1.DispatMarketplaceJob{}, fmt.Errorf("%w: job is absent or not native bonded work", errBondedV1Admission)
	}
	return job, nil
}

func (view bondedV1View) assignment(ctx context.Context, attempt bondedV1Attempt) (v1.DispatVerificationAssignment, error) {
	a := view.adapter
	return readBondedV1(ctx, view, bondedV1Call[v1.DispatVerificationAssignment]{a.identity.Marketplace,
		a.market.PackGetAssignment(attempt.job.JobID, attempt.miner), a.market.UnpackGetAssignment})
}

func (view bondedV1View) admission(ctx context.Context, attempt bondedV1Attempt) (BondedV1Admission, error) {
	a := view.adapter
	market, id, miner := a.identity.Marketplace, attempt.job.JobID, attempt.miner
	job, err := view.job(ctx, id)
	if err != nil {
		return BondedV1Admission{}, err
	}
	assignment, err := view.assignment(ctx, attempt)
	if err != nil {
		return BondedV1Admission{}, err
	}
	state, err := readBondedV1(ctx, view, bondedV1Call[v1.DispatBondedAdmissionV1State]{market, a.market.PackGetBondedAdmission(id, miner), a.market.UnpackGetBondedAdmission})
	if err != nil {
		return BondedV1Admission{}, err
	}
	round, err := readBondedV1(ctx, view, bondedV1Call[v1.GetRoundOutput]{market, a.market.PackGetRound(id), a.market.UnpackGetRound})
	if err != nil {
		return BondedV1Admission{}, err
	}
	timing, err := verifyBondedTimeoutTermsV1(a.approved.terms)
	if err != nil {
		return BondedV1Admission{}, err
	}
	admission := BondedV1Admission{
		Checkpoint: view.at, Generation: state.ClaimGeneration, Deadline: assignment.Deadline, FirstCommitAt: state.FirstCommitAt, ExpiresAt: job.Spec.ExpiresAt,
		Phase: AssignmentPhase(assignment.Phase), Client: job.Client, JobStatus: bondedV1StatusNames[job.Status],
		IsTerminal:        isBondedV1Terminal(job.Status),
		IsAdmissionOpen:   job.Status == bondedV1StatusOpen && !round.Arg2 && view.at.Timestamp < job.Spec.ExpiresAt,
		ActivationSeconds: timing[bondedTimeoutActivationSlotV1], TimeoutSeconds: job.Spec.Timeout, CommitmentSeconds: timing[bondedTimeoutCommitmentSlotV1],
		ExecutionSeconds: state.ExecutionSeconds, PairingSeconds: state.PairingSeconds, ReserveWei: new(big.Int),
	}
	if admission.Phase == PhaseExecuting {
		position, err := readBondedV1(ctx, view, bondedV1Call[v1.ExecutionPositionsOutput]{a.approved.stake, a.vault.PackExecutionPositions(id, miner), a.vault.UnpackExecutionPositions})
		if err != nil {
			return BondedV1Admission{}, err
		}
		if position.State != bondedV1PositionReserved || position.Amount.Sign() <= 0 {
			return BondedV1Admission{}, fmt.Errorf("%w: executing assignment has no reserved position", errBondedDeploymentCanonicalV1)
		}
		admission.ReserveWei = position.Amount
		return admission, nil
	}
	if !admission.IsAdmissionOpen || (admission.Phase != PhaseMissing && admission.Phase != PhaseReserved) ||
		len(round.Arg0) >= int(job.Spec.MaximumMiners) || len(round.Arg1) >= int(job.Spec.Matches) || job.Client == miner {
		return admission, nil
	}
	window := bondedV1AdmissionWindow{terms: timing, spec: job.Spec, state: state, now: view.at.Timestamp, hasFirst: len(round.Arg1) != 0}
	original, replacement := window.classes()
	if !original && !replacement {
		return admission, nil
	}
	reserve, err := view.eligibleReserve(ctx, attempt, bondedV1Ranks{int(job.Spec.Matches), len(round.Arg1)})
	if err != nil {
		return BondedV1Admission{}, err
	}
	if reserve != nil {
		admission.ReserveWei = reserve
		admission.OriginalAvailable, admission.ReplacementAvailable = original, replacement
	}
	return admission, nil
}

func isBondedV1Terminal(status uint8) bool {
	return status == bondedV1StatusAccepted || status == bondedV1StatusCancelled || status == bondedV1StatusExpired
}

type bondedV1AdmissionWindow struct {
	terms    [bondedTimeoutTimingSlotCountV1]uint64
	spec     v1.MarketTypesJobSpec
	state    v1.DispatBondedAdmissionV1State
	now      uint64
	hasFirst bool
}

func (w bondedV1AdmissionWindow) classes() (original, replacement bool) {
	settlement := w.terms[bondedTimeoutQuorumSlotV1] + w.spec.DisclosureWindow + bondedTimeoutAcceptanceSecondsV1
	execution, pairing := w.state.ExecutionSeconds, w.state.PairingSeconds
	required := execution + settlement - bondedTimeoutInclusiveTickSecondsV1
	if !w.hasFirst {
		required = pairing + bondedTimeoutExecutionSpansV1*execution + settlement - bondedTimeoutOpeningOverlapSecondsV1
	}
	if w.now > w.spec.ExpiresAt || w.spec.ExpiresAt-w.now < required {
		return false, false
	}
	original = w.state.OriginalAdmissions < w.spec.MaximumMiners
	if w.hasFirst {
		if w.now < w.state.FirstCommitAt {
			return false, false
		}
		elapsed := w.now - w.state.FirstCommitAt
		original = original && elapsed <= w.terms[bondedTimeoutOriginalLagSlotV1]
		replacement = w.state.Vacancies != 0 && elapsed < pairing
	}
	return original, replacement
}

type bondedV1Ranks struct {
	matches, committed int
}

func (view bondedV1View) eligibleReserve(ctx context.Context, attempt bondedV1Attempt, ranks bondedV1Ranks) (*big.Int, error) {
	a := view.adapter
	id, miner := attempt.job.JobID, attempt.miner
	funded, err := readBondedV1(ctx, view, bondedV1Call[bool]{a.approved.escrow, a.escrow.PackIsFunded(id), a.escrow.UnpackIsFunded})
	if err != nil || !funded {
		return nil, err
	}
	contribution, err := readBondedV1(ctx, view, bondedV1Call[*big.Int]{a.approved.escrow, a.escrow.PackContributions(id, miner), a.escrow.UnpackContributions})
	if err != nil || contribution.Sign() != 0 {
		return nil, err
	}
	free, err := readBondedV1(ctx, view, bondedV1Call[*big.Int]{a.approved.stake, a.vault.PackFree(miner), a.vault.UnpackFree})
	if err != nil {
		return nil, err
	}
	reserve := new(big.Int)
	for rank := ranks.committed; rank < ranks.matches; rank++ {
		value, err := readBondedV1(ctx, view, bondedV1Call[*big.Int]{a.identity.Marketplace, a.market.PackStakeFor(id, big.NewInt(int64(rank))), a.market.UnpackStakeFor})
		if err != nil {
			return nil, err
		}
		if value.Cmp(reserve) > 0 {
			reserve = value
		}
	}
	if reserve.Sign() <= 0 || free.Cmp(reserve) < 0 {
		return nil, nil
	}
	return reserve, nil
}

func (a BondedV1Admission) allowsClass(replacement bool) bool {
	if replacement {
		return a.ReplacementAvailable
	}
	return a.OriginalAvailable
}

// BondedV1Delivery reports whether a native job reached canonical terminal
// settlement and paid the designated miner for the recorded digest.
type BondedV1Delivery struct {
	Generation         uint64
	Checkpoint         BondedV1Checkpoint
	IsTerminal, IsPaid bool
	Digest             [32]byte
}

// Delivery reads the terminal job and designated miner at one checkpoint.
func (a *BondedV1Adapter) Delivery(ctx context.Context, ref BondedV1JobRef, miner common.Address) (BondedV1Delivery, error) {
	attempt := bondedV1Attempt{job: ref, miner: miner}
	view, err := a.admissionView(ctx, attempt)
	if err != nil {
		return BondedV1Delivery{}, err
	}
	job, err := view.job(ctx, ref.JobID)
	if err != nil {
		return BondedV1Delivery{}, err
	}
	state, err := readBondedV1(ctx, view, bondedV1Call[v1.DispatBondedAdmissionV1State]{a.identity.Marketplace, a.market.PackGetBondedAdmission(ref.JobID, miner), a.market.UnpackGetBondedAdmission})
	if err != nil {
		return BondedV1Delivery{}, err
	}
	delivery := BondedV1Delivery{Generation: state.ClaimGeneration, Checkpoint: view.at, IsTerminal: isBondedV1Terminal(job.Status)}
	if job.Status == bondedV1StatusAccepted {
		assignment, err := view.assignment(ctx, attempt)
		if err != nil {
			return BondedV1Delivery{}, err
		}
		delivery.IsPaid = job.Result != (common.Hash{}) && AssignmentPhase(assignment.Phase) == PhaseRevealed && assignment.Digest == job.Result
		if delivery.IsPaid {
			delivery.Digest = job.Result
		}
	}
	if _, err := a.checkpointHeader(ctx, view.at); err != nil {
		return BondedV1Delivery{}, err
	}
	return delivery, nil
}
