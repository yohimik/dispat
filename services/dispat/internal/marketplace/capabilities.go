// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace

import (
	"context"
	"time"
)

type OperationStage string

const (
	OperationSubmitted OperationStage = "submitted"
	OperationIncluded  OperationStage = "included"
	OperationCommitted OperationStage = "committed"
	OperationRefused   OperationStage = "refused"
)

type Refusal struct {
	Code    string
	Message string
}

// Evidence separates a submitted operation, its inclusion on a candidate
// history, and a committed effect according to the deployment's finality policy.
// Only committed evidence authorizes downstream actions that require finality.
type Evidence struct {
	Operation OperationRef
	Stage     OperationStage
	Anchor    AnchorRef
	Refusal   Refusal
}

// JobIntent is the identity of a requested effect. Retries reuse Intent; a new
// effect uses a new Intent, even if its other arguments are identical.
type JobIntent struct {
	Intent IntentRef
	Job    JobRef
}

type JobMode string

const (
	Pinned JobMode = "pinned"
	Bonded JobMode = "bonded"
)

type JobPhase string

const (
	JobFunding       JobPhase = "funding"
	JobOpen          JobPhase = "open"
	JobDisputed      JobPhase = "disputed"
	JobChallengeable JobPhase = "challengeable"
	JobSilenced      JobPhase = "silenced"
	JobSettled       JobPhase = "settled"
	JobExpired       JobPhase = "expired"
	JobCancelled     JobPhase = "cancelled"
)

type JobSpec struct {
	Mode             JobMode
	Recipe           Digest
	Reward           Amount
	ExpiresAt        time.Time
	ExecutionTimeout time.Duration
	Matches          int
	MaximumWorkers   int
	EligibleWorkers  []AccountRef
	Work             WorkCommitment
	Policy           JobPolicy
}

type Job struct {
	Ref     JobRef
	Sponsor AccountRef
	Spec    JobSpec
	Phase   JobPhase
	// AmountFunded is invalid when the backend cannot measure partial or
	// already-released funding. FullyFunded is the deployment's admission status.
	AmountFunded Amount
	FullyFunded  bool
}

// Postingx validates the deployment and submits new jobs or funds an
// existing job. An open request reserves its job reference while pending.
type Postingx interface {
	CheckDeployment(context.Context, DeploymentRef) error
	Open(context.Context, OpenRequest) (PostedJob, error)
	Fund(context.Context, FundRequest) (Evidence, error)
}

type OpenRequest struct {
	Intent  IntentRef
	Sponsor AccountRef
	Spec    JobSpec
}

type PostedJob struct {
	Job      JobRef
	Evidence Evidence
}

type FundRequest struct {
	JobIntent
	Sponsor AccountRef
	Amount  Amount
}

type Assignment struct {
	Job             JobRef
	Generation      GenerationRef
	Worker          AccountRef
	Deadline        time.Time
	Activation      Evidence
	ResultDisclosed bool
}

// JobReaderx inspects policy, identity and funding for a deployment-bound job.
type JobReaderx interface {
	Inspect(context.Context, JobRef) (Job, error)
}

// Assignmentx owns the encoding and persistence of commitment material.
// Callers pass the artifact digest, and the backend retains what it needs to
// reveal it. A claimed assignment or pending activation cannot authorize work.
type Assignmentx interface {
	JobReaderx
	Assignment(context.Context, GenerationRef) (Assignment, error)
	Claim(context.Context, ClaimRequest) (ClaimedAssignment, error)
	Activate(context.Context, AssignmentIntent) (Evidence, error)
	Commit(context.Context, ResultRequest) (Evidence, error)
	Reveal(context.Context, ResultRequest) (Evidence, error)
	Timeout(context.Context, AssignmentIntent) (Evidence, error)
}

type ClaimRequest struct {
	JobIntent
	Worker AccountRef
}

type ClaimedAssignment struct {
	Generation GenerationRef
	Evidence   Evidence
}

type AssignmentIntent struct {
	Intent     IntentRef
	Generation GenerationRef
}

type ResultRequest struct {
	AssignmentIntent
	Digest Digest
}

type JuryPhase string

const (
	JuryAwaitingDraw JuryPhase = "awaiting-draw"
	JuryVoting       JuryPhase = "voting"
	JuryResolved     JuryPhase = "resolved"
)

type JuryRound struct {
	Number   uint32
	Phase    JuryPhase
	Deadline time.Time
	Roster   []AccountRef
}

type JuryCase struct {
	Ref   CaseRef
	Job   JobRef
	Round JuryRound
}

type ChallengeRequest struct {
	JobIntent
	Challenger AccountRef
	Evidence   Digest
}

type OpenedCase struct {
	Case     CaseRef
	Evidence Evidence
}

type JuryIntent struct {
	Intent IntentRef
	Case   CaseRef
	Round  uint32
}

type SeatRequest struct {
	JuryIntent
	Juror AccountRef
}

type VoteRequest struct {
	SeatRequest
	Digest Digest
}

type Juryx interface {
	Case(context.Context, CaseRef) (JuryCase, error)
	IsEligible(context.Context, SeatRequest) (bool, error)
	Challenge(context.Context, ChallengeRequest) (OpenedCase, error)
	Appeal(context.Context, JuryIntent) (Evidence, error)
	Draw(context.Context, JuryIntent) (Evidence, error)
	ClaimSeat(context.Context, SeatRequest) (Evidence, error)
	Vote(context.Context, VoteRequest) (Evidence, error)
	Resolve(context.Context, JuryIntent) (Evidence, error)
}

type Settlement struct {
	Job      JobRef
	Phase    JobPhase
	Outcome  Digest
	Payments []RankedPayment
	Anchor   AnchorRef
}

type RankedPayment struct {
	Recipient AccountRef
	Amount    Amount
	Rank      uint32
}

type AcceptRequest struct {
	JobIntent
	Outcome Digest
}

type DisputeRequest struct {
	JobIntent
	Worker   AccountRef
	Evidence Digest
}

type Settlementx interface {
	Settlement(context.Context, JobRef) (Settlement, error)
	Accept(context.Context, AcceptRequest) (Evidence, error)
	Expire(context.Context, JobIntent) (Evidence, error)
	Cancel(context.Context, JobIntent) (Evidence, error)
	Dispute(context.Context, DisputeRequest) (Evidence, error)
}

type PageRequest struct {
	Deployment DeploymentRef
	Anchor     AnchorRef
	After      CursorRef
	Limit      int
}

type Snapshot struct {
	Anchor            AnchorRef
	IsHistoryComplete bool
}

type JobPage struct {
	Snapshot Snapshot
	Next     CursorRef
	Jobs     []Job
}

type Event struct {
	Job       JobRef
	Phase     JobPhase
	Operation OperationRef
}

type EventPage struct {
	Snapshot Snapshot
	Next     CursorRef
	Events   []Event
}

// Discoveryx returns reads tied to a canonical view. An invalidated anchor or
// a cursor from another view must fail instead of silently shifting the view.
type Discoveryx interface {
	Jobs(context.Context, PageRequest) (JobPage, error)
	Events(context.Context, PageRequest) (EventPage, error)
	Operation(context.Context, OperationRef) (Evidence, error)
}

type AssetAccount struct {
	Account AccountRef
	Asset   AssetRef
}

type FundsRequest struct {
	Account AssetAccount
	Anchor  AnchorRef
}

type FundsSnapshot struct {
	Anchor        AnchorRef
	WalletBalance Amount
	FreeStake     Amount
	LockedStake   Amount
	JurorBond     Amount
	ReleasingBond Amount
	EscrowCredit  Amount
	StakeCredit   Amount
}

type TransferRequest struct {
	Intent  IntentRef
	Account AccountRef
	Amount  Amount
}

type RefundRequest struct {
	JobIntent
	Sponsor AccountRef
	Asset   AssetRef
}

// Fundsx reads named chain amounts at one canonical anchor. A zero requested
// anchor selects the current view. The backend owns transaction fees, allowances
// and permits required to carry out an intent.
type Fundsx interface {
	ReadFunds(context.Context, FundsRequest) (FundsSnapshot, error)
	DepositStake(context.Context, TransferRequest) (Evidence, error)
	SetBond(context.Context, TransferRequest) (Evidence, error)
	Refund(context.Context, RefundRequest) (Evidence, error)
	Withdraw(context.Context, TransferRequest) (Evidence, error)
}
