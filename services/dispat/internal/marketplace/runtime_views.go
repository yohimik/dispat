// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace

import (
	"errors"
	"fmt"
	"math/big"
)

var (
	ErrUnknownJob       = errors.New("marketplace job is unknown")
	ErrRejectedEstimate = errors.New("marketplace operation was refused before submission")
	// ErrContractReverted identifies a definite execution failure of this operation.
	ErrContractReverted = errors.New("marketplace operation reverted")
)

type JobCommitment struct {
	Run, Task, Recipe, Policy                 [32]byte
	Partition                                 uint32
	Attempt                                   uint8
	Timeout, ExpiresAt                        uint64
	MinimumReputation, Matches, MaximumMiners uint8
	Reward                                    *big.Int
	Bonded                                    bool
	StakeMultiple                             uint8
	ChallengeWindow, DisclosureWindow         uint64
}

type JobView struct {
	ID, Client, Recipe, Policy, Run, Task, Status      string
	Result                                             [32]byte
	RewardWei                                          *big.Int
	TimeoutSeconds, ExpiresAt                          uint64
	Partition                                          uint32
	MinimumReputation, Matches, MaximumMiners, Attempt uint8
	Bonded                                             bool
	StakeMultiple                                      uint8
	ChallengeWindowSeconds                             uint64
}

type AccountView struct {
	Address                                              string
	MinerScore, ClientScore                              uint8
	CompletedTasks, ClientCompletedTasks, ClientDisputes uint64
	CreditWei                                            *big.Int
}

type AssignmentPhase string

const (
	PhaseMissing   AssignmentPhase = "missing"
	PhaseReserved  AssignmentPhase = "reserved"
	PhaseExecuting AssignmentPhase = "executing"
	PhaseCommitted AssignmentPhase = "committed"
	PhaseRevealed  AssignmentPhase = "revealed"
	PhaseTimedOut  AssignmentPhase = "timed-out"
	PhaseFailed    AssignmentPhase = "failed"
)

type AssignmentView struct {
	Phase              AssignmentPhase
	Deadline           uint64
	Commitment, Digest [32]byte
}

type PendingResult struct {
	JobID        string
	Digest, Salt [32]byte
}

type CasePhase uint8

const (
	CaseNone CasePhase = iota
	CaseSeeding
	CaseClaiming
	CaseVoting
	CaseRuled
	CaseFinal
)

type CaseView struct {
	Phase                                                             CasePhase
	Round                                                             uint8
	HasMajority, IsUpheld, IsSettled, FirstHasMajority, FirstIsUpheld bool
	CreatedBlock, AppealEnd, VotingSeconds                            uint64
	Fee                                                               *big.Int
	Paid, Verdict, FirstVerdict                                       [32]byte
	Appellant                                                         string
}

type RoundView struct {
	HasSeed                                                 bool
	DrawBlock, SeedDeadline, ClaimEnd, CommitEnd, RevealEnd uint64
	Reschedules                                             uint16
	IsUnseated, IsLapsed                                    bool
}

type StakeView struct {
	Address                                      string
	FreeWei, LockedWei, UnbondingWei, CreditWei  *big.Int
	JurorBondWei, SeatLockedWei, MinimumJurorWei *big.Int
	UnbondingAt, UnbondingSeconds                uint64
	ReleasingWei                                 *big.Int
	ReleaseAt, ReleaseDelay                      uint64
}

type DeploymentCheck struct {
	Name, Expected, Found, Problem string
	IsPassed                       bool
}

type VoteRecord struct {
	JobID  string
	Round  uint8
	Digest [32]byte
}

type ObservedRound struct {
	JobID string
	Round uint8
}

type DutyProgress struct {
	Next  uint64
	Cases []string
}

type RoundTurnout struct {
	JobID        string
	Round        uint8
	Seats, Voted int
	RevealEnd    uint64
}

type CapacityRequest struct {
	Client       string
	FeeWei       *big.Int
	CreatedBlock uint64
}

type PoolCapacity struct {
	FrozenWei, BondedWei, ReservedWei, NeedWei *big.Int
}

func (capacity PoolCapacity) BackingWei() *big.Int {
	return new(big.Int).Set(minAmount(capacity.FrozenWei, capacity.BondedWei))
}

func (capacity PoolCapacity) IsAdmitted() bool {
	required := new(big.Int).Add(capacity.ReservedWei, capacity.NeedWei)
	return capacity.BackingWei().Cmp(required) >= 0
}

func (capacity PoolCapacity) Check(format func(*big.Int) string) error {
	if capacity.IsAdmitted() {
		return nil
	}
	return fmt.Errorf("the juror pool's capacity is exhausted (ShallowPool): open bonded jobs reserve %s of the %s of juror bond that can back a new job (bond held before the job's creation outside its client, and not being released), and this job needs %s more, 176 juror fees; the pool must hold 8.8 times the rewards of all open bonded jobs. Wait until open bonded jobs end, lower the reward, or post the work as pinned jobs", format(capacity.ReservedWei), format(capacity.BackingWei()), format(capacity.NeedWei))
}

func minAmount(a, b *big.Int) *big.Int {
	if a.Cmp(b) < 0 {
		return a
	}
	return b
}
