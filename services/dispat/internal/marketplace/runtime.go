// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace

import (
	"context"
	"encoding/json"
	"math/big"

	"github.com/rs/zerolog"
)

// Connection selects a deployment and the local writer by reference.
type Connection struct {
	ChainID                        uint64
	Marketplace, RPCEnv, SignerEnv string
	GasLimit                       string
}

// Factoryx is supplied by the application's composition root.
type Factoryx interface {
	Connect(context.Context, Connection, zerolog.Logger) (Runtimex, error)
	CheckJournal(context.Context, Connection, zerolog.Logger) error
	IsProposalValid(offer, name, key, account, signature string) bool
}

// Runtimex is the compatibility port used by the signed Git task protocol.
// Its narrow capabilities preserve the original wire values and journals while
// independent backends expose their deployment-bound operations separately.
type Runtimex interface {
	Close()
	Deployment() DeploymentRef
	PaymentAsset() AssetRef
	GasAsset() AssetRef
	ParseAmount(AssetRef, string) (Amount, error)
	FormatAmount(Amount) (string, error)
	ConfiguredGasLimit() (Amount, error)
	Discovery() (Discoveryx, error)
	JobReaderx
	WithBudget(context.Context, string, *big.Int) context.Context
	JobPostingx
	JobExecutionx
	JobSettlementx
	CaseServicex
	ChainPositionx
	AccountFundsx
	ChainJournalx
}

type JobPostingx interface {
	OpenJob(ctx context.Context, spec JobCommitment) (string, string, error)
	CommissionBasisPoints(ctx context.Context) (*big.Int, error)
	CommissionTerms(ctx context.Context) (CommissionTerms, error)
	CheckDeployment(ctx context.Context) error
	VerifyDeployment(ctx context.Context) ([]DeploymentCheck, error)
}

type JobExecutionx interface {
	Claim(ctx context.Context, id string) (string, error)
	Confirm(ctx context.Context, id string, miner string) (string, error)
	Assignment(ctx context.Context, id string, miner string) (AssignmentView, error)
	IsFunded(ctx context.Context, id string) (bool, error)
	CommitResult(ctx context.Context, result PendingResult) (string, error)
	Seal(ctx context.Context, id string) (string, error)
	Reveal(ctx context.Context, result PendingResult) (string, error)
	TimeoutAssignment(ctx context.Context, id string, miner string) (string, error)
	ReportFailure(ctx context.Context, id string, evidence [32]byte) (string, error)
	ExcuseFailure(ctx context.Context, id string, miner string) (string, error)
	ActiveMiners(ctx context.Context, id string) ([]string, error)
	Commitments(ctx context.Context, id string) (int, error)
	SignProposal(offer, name, key string) (string, error)
}

type JobSettlementx interface {
	Accept(ctx context.Context, id string, digest [32]byte) (string, error)
	Expire(ctx context.Context, id string) (string, error)
	Cancel(ctx context.Context, id string) (string, error)
	Dispute(ctx context.Context, id string, miner string, evidence [32]byte) (string, error)
	RecordDisagreement(ctx context.Context, id string) (string, error)
	IsDisclosable(ctx context.Context, id string) (bool, error)
	IsAcceptable(ctx context.Context, id string, digest [32]byte) (bool, error)
	MatchingMiners(ctx context.Context, id string, digest [32]byte) ([]string, error)
	Contribution(ctx context.Context, id string) (*big.Int, error)
	Refund(ctx context.Context, id string) (string, error)
	ChallengeEnd(ctx context.Context, id string) (uint64, error)
	Escalate(ctx context.Context, id string) (string, error)
	Finalize(ctx context.Context, id string) (string, error)
	Resolve(ctx context.Context, id string) (string, error)
}

type CaseServicex interface {
	Case(ctx context.Context, id string) (CaseView, error)
	JuryRound(ctx context.Context, id string, round uint8) (RoundView, error)
	Seats(ctx context.Context, id string, round uint8) ([]string, error)
	SeededCases(ctx context.Context, from, to uint64) ([]ObservedRound, error)
	OpenedCases(ctx context.Context, from, to uint64) ([]ObservedRound, error)
	Announcements(ctx context.Context, id string, from, to uint64) ([]string, error)
	AnnounceInputs(ctx context.Context, id string, location string) (string, error)
	Draw(ctx context.Context, id string) (string, error)
	Rule(ctx context.Context, id string) (string, error)
	CloseCase(ctx context.Context, id string) (string, error)
	FreshTickets(ctx context.Context, id string, round uint8, wallet string, count *big.Int) (uint64, error)
	BestTickets(ctx context.Context, id string, round uint8, seatLockWei *big.Int, seats int) ([]uint64, error)
	ClaimSeat(ctx context.Context, id string, ticket uint64) (string, error)
	SeatJury(ctx context.Context, id string) (string, error)
	CommitVote(ctx context.Context, id string, round uint8, digest [32]byte) (string, error)
	RevealVote(ctx context.Context, id string) (string, error)
	Challenge(ctx context.Context, id string) (string, error)
	Appeal(ctx context.Context, id string) (string, error)
	RevealedVotes(ctx context.Context, id string, from, to uint64) (map[uint8]map[string][32]byte, error)
	Turnout(ctx context.Context) ([]RoundTurnout, error)
}

type ChainPositionx interface {
	Job(ctx context.Context, id string) (JobView, error)
	Address() (string, error)
	Account(ctx context.Context, wallet string) (AccountView, error)
	CreatedBlock(ctx context.Context, id string) (uint64, error)
	Head(ctx context.Context) (uint64, error)
	BlockAt(ctx context.Context, unix, below uint64) (uint64, error)
	BlockTime(ctx context.Context, number uint64) (uint64, error)
}

type AccountFundsx interface {
	Balance(ctx context.Context) (*big.Int, error)
	StakeStatus(ctx context.Context, wallet string) (StakeView, error)
	AvailableStake(ctx context.Context, account AssetAccount) (Amount, error)
	RequiredStake(ctx context.Context, job JobRef, rank int) (Amount, error)
	Signer() (AccountRef, error)
	DepositStake(ctx context.Context, amountWei *big.Int) (string, error)
	RequestStakeWithdrawal(ctx context.Context, amountWei *big.Int) (string, error)
	WithdrawStake(ctx context.Context, recipient string) (string, error)
	SetJurorBond(ctx context.Context, bondWei *big.Int) (string, error)
	ReleaseJurorBond(ctx context.Context) (string, error)
	ReleasableBond(ctx context.Context) (*big.Int, error)
	LockableBond(ctx context.Context, wallet string) (*big.Int, error)
	BondBefore(ctx context.Context, wallet string, block uint64) (*big.Int, error)
	PoolCapacity(ctx context.Context, request CapacityRequest) (PoolCapacity, error)
	JurorPool(ctx context.Context) (map[string]*big.Int, error)
}

type ChainJournalx interface {
	PendingReveals(ctx context.Context) ([]PendingResult, error)
	ForgetReveal(ctx context.Context, id string) error
	ForgetUncommittedReveal(ctx context.Context, id string) error
	OpenedJobs(ctx context.Context) ([]string, error)
	ForgetOpened(ctx context.Context, id string) error
	RememberBonded(ctx context.Context, id string, record json.RawMessage) error
	UpdateBonded(ctx context.Context, id string, update func(json.RawMessage) (json.RawMessage, error)) error
	BondedJobs(ctx context.Context) (map[string]json.RawMessage, error)
	ForgetBonded(ctx context.Context, id string) error
	RewardSpent(scope string) (*big.Int, error)
	PendingVotes(ctx context.Context) ([]VoteRecord, error)
	ForgetVote(ctx context.Context, id string) error
	DutyState(ctx context.Context) (DutyProgress, error)
	SaveDutyState(ctx context.Context, state DutyProgress) error
	ExposureLedger(ctx context.Context) (json.RawMessage, error)
	SaveExposureLedger(ctx context.Context, record json.RawMessage) error
}
