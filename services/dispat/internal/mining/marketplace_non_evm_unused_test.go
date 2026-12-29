//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"encoding/json"
	"math/big"

	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

// Unused capabilities are explicit, so an added method or an EVM type in an
// existing signature breaks the compile-time check. An accidental call fails.
func (*memoryMiningRuntime) ParseAmount(marketapi.AssetRef, string) (marketapi.Amount, error) {
	panic("unexpected ParseAmount")
}

func (*memoryMiningRuntime) Discovery() (marketapi.Discoveryx, error) {
	panic("unexpected Discovery")
}

func (*memoryMiningRuntime) OpenJob(ctx context.Context, spec marketapi.JobCommitment) (string, string, error) {
	panic("unexpected OpenJob")
}

func (*memoryMiningRuntime) CommissionBasisPoints(ctx context.Context) (*big.Int, error) {
	panic("unexpected CommissionBasisPoints")
}

func (*memoryMiningRuntime) CommissionTerms(ctx context.Context) (marketapi.CommissionTerms, error) {
	panic("unexpected CommissionTerms")
}

func (*memoryMiningRuntime) CheckDeployment(ctx context.Context) error {
	panic("unexpected CheckDeployment")
}

func (*memoryMiningRuntime) VerifyDeployment(ctx context.Context) ([]marketapi.DeploymentCheck, error) {
	panic("unexpected VerifyDeployment")
}

func (*memoryMiningRuntime) IsFunded(ctx context.Context, id string) (bool, error) {
	panic("unexpected IsFunded")
}

func (*memoryMiningRuntime) Seal(ctx context.Context, id string) (string, error) {
	panic("unexpected Seal")
}

func (*memoryMiningRuntime) TimeoutAssignment(ctx context.Context, id string, miner string) (string, error) {
	panic("unexpected TimeoutAssignment")
}

func (*memoryMiningRuntime) ReportFailure(ctx context.Context, id string, evidence [32]byte) (string, error) {
	panic("unexpected ReportFailure")
}

func (*memoryMiningRuntime) ExcuseFailure(ctx context.Context, id string, miner string) (string, error) {
	panic("unexpected ExcuseFailure")
}

func (*memoryMiningRuntime) ActiveMiners(ctx context.Context, id string) ([]string, error) {
	panic("unexpected ActiveMiners")
}

func (*memoryMiningRuntime) SignProposal(offer, name, key string) (string, error) {
	panic("unexpected SignProposal")
}

func (*memoryMiningRuntime) Expire(ctx context.Context, id string) (string, error) {
	panic("unexpected Expire")
}

func (*memoryMiningRuntime) Cancel(ctx context.Context, id string) (string, error) {
	panic("unexpected Cancel")
}

func (*memoryMiningRuntime) Dispute(ctx context.Context, id string, miner string, evidence [32]byte) (string, error) {
	panic("unexpected Dispute")
}

func (*memoryMiningRuntime) RecordDisagreement(ctx context.Context, id string) (string, error) {
	panic("unexpected RecordDisagreement")
}

func (*memoryMiningRuntime) IsDisclosable(ctx context.Context, id string) (bool, error) {
	panic("unexpected IsDisclosable")
}

func (*memoryMiningRuntime) IsAcceptable(ctx context.Context, id string, digest [32]byte) (bool, error) {
	panic("unexpected IsAcceptable")
}

func (*memoryMiningRuntime) MatchingMiners(ctx context.Context, id string, digest [32]byte) ([]string, error) {
	panic("unexpected MatchingMiners")
}

func (*memoryMiningRuntime) Contribution(ctx context.Context, id string) (*big.Int, error) {
	panic("unexpected Contribution")
}

func (*memoryMiningRuntime) Refund(ctx context.Context, id string) (string, error) {
	panic("unexpected Refund")
}

func (*memoryMiningRuntime) ChallengeEnd(ctx context.Context, id string) (uint64, error) {
	panic("unexpected ChallengeEnd")
}

func (*memoryMiningRuntime) Escalate(ctx context.Context, id string) (string, error) {
	panic("unexpected Escalate")
}

func (*memoryMiningRuntime) Finalize(ctx context.Context, id string) (string, error) {
	panic("unexpected Finalize")
}

func (*memoryMiningRuntime) Resolve(ctx context.Context, id string) (string, error) {
	panic("unexpected Resolve")
}

func (*memoryMiningRuntime) Case(ctx context.Context, id string) (marketapi.CaseView, error) {
	panic("unexpected Case")
}

func (*memoryMiningRuntime) JuryRound(ctx context.Context, id string, round uint8) (marketapi.RoundView, error) {
	panic("unexpected JuryRound")
}

func (*memoryMiningRuntime) Seats(ctx context.Context, id string, round uint8) ([]string, error) {
	panic("unexpected Seats")
}

func (*memoryMiningRuntime) SeededCases(ctx context.Context, from, to uint64) ([]marketapi.ObservedRound, error) {
	panic("unexpected SeededCases")
}

func (*memoryMiningRuntime) OpenedCases(ctx context.Context, from, to uint64) ([]marketapi.ObservedRound, error) {
	panic("unexpected OpenedCases")
}

func (*memoryMiningRuntime) Announcements(ctx context.Context, id string, from, to uint64) ([]string, error) {
	panic("unexpected Announcements")
}

func (*memoryMiningRuntime) AnnounceInputs(ctx context.Context, id string, location string) (string, error) {
	panic("unexpected AnnounceInputs")
}

func (*memoryMiningRuntime) Draw(ctx context.Context, id string) (string, error) {
	panic("unexpected Draw")
}

func (*memoryMiningRuntime) Rule(ctx context.Context, id string) (string, error) {
	panic("unexpected Rule")
}

func (*memoryMiningRuntime) CloseCase(ctx context.Context, id string) (string, error) {
	panic("unexpected CloseCase")
}

func (*memoryMiningRuntime) FreshTickets(ctx context.Context, id string, round uint8, wallet string, count *big.Int) (uint64, error) {
	panic("unexpected FreshTickets")
}

func (*memoryMiningRuntime) BestTickets(ctx context.Context, id string, round uint8, seatLockWei *big.Int, seats int) ([]uint64, error) {
	panic("unexpected BestTickets")
}

func (*memoryMiningRuntime) ClaimSeat(ctx context.Context, id string, ticket uint64) (string, error) {
	panic("unexpected ClaimSeat")
}

func (*memoryMiningRuntime) SeatJury(ctx context.Context, id string) (string, error) {
	panic("unexpected SeatJury")
}

func (*memoryMiningRuntime) CommitVote(ctx context.Context, id string, round uint8, digest [32]byte) (string, error) {
	panic("unexpected CommitVote")
}

func (*memoryMiningRuntime) RevealVote(ctx context.Context, id string) (string, error) {
	panic("unexpected RevealVote")
}

func (*memoryMiningRuntime) Challenge(ctx context.Context, id string) (string, error) {
	panic("unexpected Challenge")
}

func (*memoryMiningRuntime) Appeal(ctx context.Context, id string) (string, error) {
	panic("unexpected Appeal")
}

func (*memoryMiningRuntime) RevealedVotes(ctx context.Context, id string, from, to uint64) (map[uint8]map[string][32]byte, error) {
	panic("unexpected RevealedVotes")
}

func (*memoryMiningRuntime) Turnout(ctx context.Context) ([]marketapi.RoundTurnout, error) {
	panic("unexpected Turnout")
}

func (*memoryMiningRuntime) Address() (string, error) {
	panic("unexpected Address")
}

func (*memoryMiningRuntime) CreatedBlock(ctx context.Context, id string) (uint64, error) {
	panic("unexpected CreatedBlock")
}

func (*memoryMiningRuntime) Head(ctx context.Context) (uint64, error) {
	panic("unexpected Head")
}

func (*memoryMiningRuntime) BlockAt(ctx context.Context, unix, below uint64) (uint64, error) {
	panic("unexpected BlockAt")
}

func (*memoryMiningRuntime) BlockTime(ctx context.Context, number uint64) (uint64, error) {
	panic("unexpected BlockTime")
}

func (*memoryMiningRuntime) Balance(ctx context.Context) (*big.Int, error) {
	panic("unexpected Balance")
}

func (*memoryMiningRuntime) StakeStatus(ctx context.Context, wallet string) (marketapi.StakeView, error) {
	panic("unexpected StakeStatus")
}

func (*memoryMiningRuntime) DepositStake(ctx context.Context, amountWei *big.Int) (string, error) {
	panic("unexpected DepositStake")
}

func (*memoryMiningRuntime) RequestStakeWithdrawal(ctx context.Context, amountWei *big.Int) (string, error) {
	panic("unexpected RequestStakeWithdrawal")
}

func (*memoryMiningRuntime) WithdrawStake(ctx context.Context, recipient string) (string, error) {
	panic("unexpected WithdrawStake")
}

func (*memoryMiningRuntime) SetJurorBond(ctx context.Context, bondWei *big.Int) (string, error) {
	panic("unexpected SetJurorBond")
}

func (*memoryMiningRuntime) ReleaseJurorBond(ctx context.Context) (string, error) {
	panic("unexpected ReleaseJurorBond")
}

func (*memoryMiningRuntime) ReleasableBond(ctx context.Context) (*big.Int, error) {
	panic("unexpected ReleasableBond")
}

func (*memoryMiningRuntime) LockableBond(ctx context.Context, wallet string) (*big.Int, error) {
	panic("unexpected LockableBond")
}

func (*memoryMiningRuntime) BondBefore(ctx context.Context, wallet string, block uint64) (*big.Int, error) {
	panic("unexpected BondBefore")
}

func (*memoryMiningRuntime) PoolCapacity(ctx context.Context, request marketapi.CapacityRequest) (marketapi.PoolCapacity, error) {
	panic("unexpected PoolCapacity")
}

func (*memoryMiningRuntime) JurorPool(ctx context.Context) (map[string]*big.Int, error) {
	panic("unexpected JurorPool")
}

func (*memoryMiningRuntime) PendingReveals(ctx context.Context) ([]marketapi.PendingResult, error) {
	panic("unexpected PendingReveals")
}

func (*memoryMiningRuntime) ForgetReveal(ctx context.Context, id string) error {
	panic("unexpected ForgetReveal")
}

func (*memoryMiningRuntime) ForgetUncommittedReveal(ctx context.Context, id string) error {
	panic("unexpected ForgetUncommittedReveal")
}

func (*memoryMiningRuntime) OpenedJobs(ctx context.Context) ([]string, error) {
	panic("unexpected OpenedJobs")
}

func (*memoryMiningRuntime) RememberBonded(ctx context.Context, id string, record json.RawMessage) error {
	panic("unexpected RememberBonded")
}

func (*memoryMiningRuntime) UpdateBonded(ctx context.Context, id string, update func(json.RawMessage) (json.RawMessage, error)) error {
	panic("unexpected UpdateBonded")
}

func (*memoryMiningRuntime) BondedJobs(ctx context.Context) (map[string]json.RawMessage, error) {
	panic("unexpected BondedJobs")
}

func (*memoryMiningRuntime) ForgetBonded(ctx context.Context, id string) error {
	panic("unexpected ForgetBonded")
}

func (*memoryMiningRuntime) RewardSpent(scope string) (*big.Int, error) {
	panic("unexpected RewardSpent")
}

func (*memoryMiningRuntime) PendingVotes(ctx context.Context) ([]marketapi.VoteRecord, error) {
	panic("unexpected PendingVotes")
}

func (*memoryMiningRuntime) ForgetVote(ctx context.Context, id string) error {
	panic("unexpected ForgetVote")
}

func (*memoryMiningRuntime) DutyState(ctx context.Context) (marketapi.DutyProgress, error) {
	panic("unexpected DutyState")
}

func (*memoryMiningRuntime) SaveDutyState(ctx context.Context, state marketapi.DutyProgress) error {
	panic("unexpected SaveDutyState")
}

func (*memoryMiningRuntime) ExposureLedger(ctx context.Context) (json.RawMessage, error) {
	panic("unexpected ExposureLedger")
}

func (*memoryMiningRuntime) SaveExposureLedger(ctx context.Context, record json.RawMessage) error {
	panic("unexpected SaveExposureLedger")
}
