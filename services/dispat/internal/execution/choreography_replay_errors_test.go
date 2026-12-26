// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	replayErrorsRoot          = "complete-root"
	replayErrorsEpoch         = "complete-event"
	replayErrorsFirst         = "first"
	replayErrorsWorker        = "worker"
	replayErrorsJoiner        = "joiner"
	replayErrorsStranger      = "stranger"
	replayErrorsWorkerTask    = "core:build"
	replayErrorsLocalTask     = "core:local"
	replayErrorsMissingTask   = "zz:missing"
	replayErrorsPackage       = "core"
	replayErrorsReservation   = "reservation-build"
	replayErrorsLocalRoot     = "reservation-local"
	replayErrorsNextOID       = "next-oid"
	replayErrorsClaimOID      = "claim-oid"
	replayErrorsResultOID     = "result-oid"
	replayErrorsOutputOID     = "output-oid"
	replayErrorsTerminalOID   = "terminal-oid"
	replayErrorsLedgerOID     = "ledger-oid"
	replayErrorsOtherRoot     = "another-root"
	replayErrorsAuthority     = "0123456789abcdef0123456789abcdef"
	replayErrorsOtherAuth     = "fedcba9876543210fedcba9876543210"
	replayErrorsPlatform      = "linux/amd64"
	replayErrorsBadTime       = "not-a-time"
	replayErrorsDeadline      = "2026-01-01T00:00:00Z"
	replayErrorsProposal      = "proposal"
	replayErrorsDigest        = "proposal-digest"
	replayErrorsInputs        = "inputs-digest"
	replayErrorsBlocker       = "core-dependency"
	replayErrorsSlotOID       = "slot-oid"
	replayErrorsSlotBranch    = "slot-branch"
	replayErrorsBadPickup     = "zz"
	replayErrorsUnsupported   = ChoreographyEventKind("unsupported-kind")
	replayErrorsFailed        = "failed"
	replayErrorsNodeCapacity  = 2
	replayErrorsLowCapacity   = 1
	replayErrorsHighCapacity  = 3
	replayErrorsBudget        = 4
	replayErrorsWeight        = 1
	replayErrorsFirstAttempt  = 1
	replayErrorsSecondAttempt = 2
	replayErrorsAdmission     = 60
	replayErrorsSHA1Hex       = 40
	replayErrorsCursorOID     = "cursor-oid"
	replayErrorsCursorStep    = 1
)

var (
	replayErrorsValidateCause = errors.New("replay test: outcome refused")
	replayErrorsApplyCause    = errors.New("replay test: outcome not applied")
	replayErrorsPickupID      = strings.Repeat("a", choreographyPickupIDHexChars)
	replayErrorsOtherPickupID = strings.Repeat("b", choreographyPickupIDHexChars)
)

// replayErrorsPolicy refuses or fails to apply an outcome when told to, so a
// replayed event that reaches the shared evaluator can be shown to stop there.
type replayErrorsPolicy struct {
	validateErr error
	applyErr    error
	applied     map[string]string
}

func (p *replayErrorsPolicy) ValidateOutcome(string, string) error { return p.validateErr }

func (p *replayErrorsPolicy) ApplyOutcome(pkg, status string) error {
	if p.applyErr != nil {
		return p.applyErr
	}
	p.applied[pkg] = status
	return nil
}

func (p *replayErrorsPolicy) ShouldSkip(string) (bool, string, error) { return false, "", nil }

func replayErrorsBinding() ChoreographyRunBinding {
	return ChoreographyRunBinding{Run: "run", Generation: "generation", PlanDigest: "plan", GraphDigest: "graph"}
}

func replayErrorsOptions(persist ChoreographyPersistable, policy ChoreographyOutcomePolicyx) FirstNodeBrokerOptions {
	binding := replayErrorsBinding()
	worker := ChoreographyTaskSpec{Task: replayErrorsWorkerTask, Package: replayErrorsPackage, Kind: KindBuild,
		Branch: FormatChoreographyTaskBranch(binding.Run, replayErrorsWorkerTask), ReservationOID: replayErrorsReservation,
		Budget: ChoreographyBudgetBuild, Weight: replayErrorsWeight, Placement: PlacementWorker,
		EligibleNodes: []string{replayErrorsFirst, replayErrorsWorker}}
	local := ChoreographyTaskSpec{Task: replayErrorsLocalTask, Package: replayErrorsPackage, Kind: KindBuild,
		Branch: FormatChoreographyTaskBranch(binding.Run, replayErrorsLocalTask), ReservationOID: replayErrorsLocalRoot,
		Budget: ChoreographyBudgetBuild, Weight: replayErrorsWeight, Placement: PlacementOrchestrator,
		LocalAuthority: true, EligibleNodes: []string{replayErrorsFirst}}
	return FirstNodeBrokerOptions{Binding: binding, GraphRootOID: replayErrorsRoot,
		InitialMembershipEpochOID: replayErrorsEpoch, FirstNode: replayErrorsFirst,
		Tasks: []ChoreographyTaskSpec{worker, local},
		Members: []ChoreographyRuntimeNode{
			{Name: replayErrorsFirst, Capacity: replayErrorsNodeCapacity, Platform: replayErrorsPlatform, First: true, AuthorityID: replayErrorsAuthority},
			{Name: replayErrorsWorker, Capacity: replayErrorsNodeCapacity, Platform: replayErrorsPlatform, AuthorityID: replayErrorsAuthority}},
		NodeCapacity:  map[string]int{replayErrorsFirst: replayErrorsNodeCapacity, replayErrorsWorker: replayErrorsNodeCapacity},
		Budgets:       map[string]int{ChoreographyBudgetBuild: replayErrorsBudget},
		JoinPolicy:    ChoreographyJoinPolicy{AdmissionDurationSeconds: replayErrorsAdmission},
		OutcomePolicy: policy, Persist: persist}
}

func replayErrorsBroker(t *testing.T) (*FirstNodeBroker, *replayErrorsPolicy) {
	t.Helper()
	policy := &replayErrorsPolicy{applied: map[string]string{}}
	broker, err := NewFirstNodeBroker(replayErrorsOptions(&noClaimTestPersist{}, policy))
	require.NoError(t, err)
	return broker, policy
}

func replayErrorsWorkerEvent(kind ChoreographyEventKind) ChoreographyEvent {
	return ChoreographyEvent{Kind: kind, Task: replayErrorsWorkerTask, TaskOID: replayErrorsNextOID,
		GraphRootOID: replayErrorsRoot, Attempt: replayErrorsFirstAttempt, Node: replayErrorsWorker,
		Package: replayErrorsPackage, Budget: ChoreographyBudgetBuild, Weight: replayErrorsWeight}
}

func replayErrorsClaimed(b *FirstNodeBroker, task *indexedChoreographyTask) {
	task.claim, task.owner, task.tip = replayErrorsClaimOID, replayErrorsWorker, replayErrorsClaimOID
	b.used[ChoreographyBudgetBuild] = replayErrorsWeight
	b.nodeUsed[replayErrorsWorker] = replayErrorsWeight
}

func replayErrorsResulted(b *FirstNodeBroker, task *indexedChoreographyTask) {
	replayErrorsClaimed(b, task)
	task.result, task.tip, task.resultOutputOID = replayErrorsResultOID, replayErrorsResultOID, replayErrorsOutputOID
}

func replayErrorsWithPickup(task *indexedChoreographyTask) {
	task.pickups = map[string]*indexedChoreographyPickup{replayErrorsPickupID: {id: replayErrorsPickupID,
		attempt: replayErrorsFirstAttempt, node: replayErrorsWorker, claimOID: replayErrorsClaimOID}}
}

func replayErrorsTerminalPending(task *indexedChoreographyTask) {
	task.terminal, task.tip = true, replayErrorsTerminalOID
}

func replayErrorsMember(name string, capacity int, authority string) *ChoreographyRuntimeNode {
	return &ChoreographyRuntimeNode{Name: name, Capacity: capacity, Platform: replayErrorsPlatform, AuthorityID: authority}
}

func replayErrorsMemberEvent(kind ChoreographyEventKind, member *ChoreographyRuntimeNode) ChoreographyEvent {
	return ChoreographyEvent{Kind: kind, Task: choreographyMembershipTaskID, Node: member.Name, Member: member,
		GraphRootOID: replayErrorsRoot, LedgerOID: replayErrorsLedgerOID}
}

func replayErrorsSettledEvent(kind ChoreographyEventKind) ChoreographyEvent {
	return ChoreographyEvent{Kind: kind, Task: replayErrorsWorkerTask, TaskOID: replayErrorsTerminalOID,
		PriorTaskOID: replayErrorsTerminalOID, GraphRootOID: replayErrorsRoot, Package: replayErrorsPackage,
		Attempt: replayErrorsFirstAttempt, PackageOutcome: replayErrorsFailed}
}

type replayErrorsRow struct {
	name  string
	setup func(*FirstNodeBroker, *indexedChoreographyTask, *replayErrorsPolicy)
	event func(*FirstNodeBroker) ChoreographyEvent
	want  string
	cause error
	// keeps says the refusal must leave the replayed task and capacity as
	// they were: the check happens before any field is written.
	keeps bool
	check func(*testing.T, *FirstNodeBroker, *indexedChoreographyTask)
}

func replayErrorsNothing(*FirstNodeBroker, *indexedChoreographyTask, *replayErrorsPolicy) {}

func replayErrorsKind(kind ChoreographyEventKind, edit func(*ChoreographyEvent)) func(*FirstNodeBroker) ChoreographyEvent {
	return func(*FirstNodeBroker) ChoreographyEvent {
		event := replayErrorsWorkerEvent(kind)
		if edit != nil {
			edit(&event)
		}
		return event
	}
}

func replayErrorsFixed(event ChoreographyEvent) func(*FirstNodeBroker) ChoreographyEvent {
	return func(*FirstNodeBroker) ChoreographyEvent { return event }
}

func replayErrorsValidClaim(b *FirstNodeBroker) ChoreographyEvent {
	event := replayErrorsWorkerEvent(ChoreographyClaimAccepted)
	event.InputsDigest, event.ProposalDigest, event.ProposalID = replayErrorsInputs, replayErrorsDigest, replayErrorsProposal
	event.MembershipEpochOID = b.memberEpoch[replayErrorsWorker]
	event.CapacityAuthorityID = b.members[replayErrorsWorker].AuthorityID
	event.PickupID = replayErrorsPickupID
	event.LeaseIntentID = nodeSlotLeaseID(NodeSlotIntent{Run: b.binding.Run, Task: replayErrorsWorkerTask,
		Attempt: replayErrorsFirstAttempt, PickupID: replayErrorsPickupID})
	event.LeaseWeight = replayErrorsWeight
	return event
}

func replayErrorsPickupDecision(kind ChoreographyEventKind) func(*FirstNodeBroker) ChoreographyEvent {
	return replayErrorsKind(kind, func(e *ChoreographyEvent) {
		e.PickupID, e.ClaimOID, e.PriorTaskOID, e.PackageOutcome = replayErrorsPickupID, replayErrorsClaimOID,
			replayErrorsReservation, replayErrorsFailed
	})
}

func replayErrorsLocalDecision(b *FirstNodeBroker) ChoreographyEvent {
	event := replayErrorsWorkerEvent(ChoreographyTerminal)
	event.Task, event.Node, event.PriorTaskOID, event.PackageOutcome = replayErrorsLocalTask, replayErrorsFirst,
		replayErrorsClaimOID, replayErrorsFailed
	return event
}

func replayErrorsLocalClaimed(b *FirstNodeBroker, _ *indexedChoreographyTask, _ *replayErrorsPolicy) {
	local := b.tasks[replayErrorsLocalTask]
	local.claim, local.owner = replayErrorsClaimOID, replayErrorsFirst
}

func replayErrorsOfferedDecision(kind ChoreographyEventKind, outcome string) func(*FirstNodeBroker) ChoreographyEvent {
	return replayErrorsKind(kind, func(e *ChoreographyEvent) {
		e.PriorTaskOID, e.Budget, e.Weight, e.PackageOutcome = replayErrorsReservation, "", 0, outcome
	})
}

func replayErrorsOffered(fenced bool) func(*FirstNodeBroker, *indexedChoreographyTask, *replayErrorsPolicy) {
	return func(_ *FirstNodeBroker, task *indexedChoreographyTask, _ *replayErrorsPolicy) {
		task.offeredNode = replayErrorsWorker
		if fenced {
			task.queueFence = task.tip
		}
	}
}

func replayErrorsClaimedDecision(kind ChoreographyEventKind, outcome string, succeeded bool) func(*FirstNodeBroker) ChoreographyEvent {
	return replayErrorsKind(kind, func(e *ChoreographyEvent) {
		e.ResultReceiptOID, e.OutputOID, e.PackageOutcome, e.Succeeded = replayErrorsResultOID, replayErrorsOutputOID, outcome, succeeded
	})
}

func replayErrorsResultedSetup(b *FirstNodeBroker, task *indexedChoreographyTask, _ *replayErrorsPolicy) {
	replayErrorsResulted(b, task)
}

func replayErrorsRefuse(validate, apply bool, more func(*FirstNodeBroker, *indexedChoreographyTask)) func(*FirstNodeBroker, *indexedChoreographyTask, *replayErrorsPolicy) {
	return func(b *FirstNodeBroker, task *indexedChoreographyTask, policy *replayErrorsPolicy) {
		if more != nil {
			more(b, task)
		}
		if validate {
			policy.validateErr = replayErrorsValidateCause
		}
		if apply {
			policy.applyErr = replayErrorsApplyCause
		}
	}
}

func replayErrorsPendingSettlement(_ *FirstNodeBroker, task *indexedChoreographyTask) {
	replayErrorsTerminalPending(task)
	task.pendingPackageSettlement = true
}

func replayErrorsPendingInert(_ *FirstNodeBroker, task *indexedChoreographyTask) {
	replayErrorsTerminalPending(task)
	task.pendingInertCancel = true
}

func replayErrorsPendingNoClaim(_ *FirstNodeBroker, task *indexedChoreographyTask) {
	replayErrorsTerminalPending(task)
	task.pendingNoClaim = true
}

func replayErrorsInertSettled(b *FirstNodeBroker) ChoreographyEvent {
	event := replayErrorsSettledEvent(ChoreographyInertCancelSettled)
	event.BlockedBy = choreographyInertCancelCause
	return event
}

func replayErrorsNoClaimSettled(b *FirstNodeBroker) ChoreographyEvent {
	event := replayErrorsSettledEvent(ChoreographyNoClaimPackageSettled)
	event.BlockedBy = choreographyNoClaimCause(PlacementWorker)
	return event
}

func replayErrorsBlocked(b *FirstNodeBroker) ChoreographyEvent {
	event := replayErrorsWorkerEvent(ChoreographyBlocked)
	event.BlockedBy, event.PriorTaskOID, event.PackageOutcome = replayErrorsBlocker, replayErrorsReservation, replayErrorsFailed
	return event
}

func replayErrorsRows() []replayErrorsRow {
	runEvent := func(kind ChoreographyEventKind) ChoreographyEvent {
		return ChoreographyEvent{Kind: kind, Task: choreographyRunTaskID, TaskOID: replayErrorsRoot,
			GraphRootOID: replayErrorsRoot, LedgerOID: replayErrorsLedgerOID}
	}
	stopping := func(b *FirstNodeBroker, task *indexedChoreographyTask, _ *replayErrorsPolicy) { b.stopping = true }
	return []replayErrorsRow{
		{name: "event after seal", setup: func(b *FirstNodeBroker, _ *indexedChoreographyTask, _ *replayErrorsPolicy) { b.sealed = true },
			event: replayErrorsKind(ChoreographyTerminal, nil), want: choreographyReplayPostSealError, keeps: true},
		{name: "initialization names another root", setup: replayErrorsNothing,
			event: func(*FirstNodeBroker) ChoreographyEvent {
				event := runEvent(ChoreographyInitializationComplete)
				event.GraphRootOID = replayErrorsOtherRoot
				return event
			}, want: choreographyReplayInitRootError, keeps: true},
		{name: "execution start with unreadable time", setup: replayErrorsNothing,
			event: func(*FirstNodeBroker) ChoreographyEvent {
				event := runEvent(ChoreographyExecutionStarted)
				event.ExecutionStartedUTC = replayErrorsBadTime
				return event
			}, want: choreographyInvalidExecutionStartError, keeps: true,
			check: func(t *testing.T, b *FirstNodeBroker, _ *indexedChoreographyTask) {
				require.False(t, b.executionStarted)
			}},
		{name: "invalidation on a task ref", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyInputInvalidation, nil), want: choreographyReplayInvalidationError, keeps: true},
		{name: "invalidation names an unknown task", setup: replayErrorsNothing,
			event: func(*FirstNodeBroker) ChoreographyEvent {
				event := runEvent(ChoreographyInputInvalidation)
				event.OldPreparedOID = strings.Repeat("a", replayErrorsSHA1Hex)
				event.NewPreparedOID = strings.Repeat("b", replayErrorsSHA1Hex)
				event.AffectedTasks = []string{replayErrorsMissingTask}
				return event
			}, want: choreographyReplayInvalidationTaskError, keeps: true,
			check: func(t *testing.T, b *FirstNodeBroker, _ *indexedChoreographyTask) { require.False(t, b.stopping) }},
		{name: "membership event without a node", setup: replayErrorsNothing,
			event: func(*FirstNodeBroker) ChoreographyEvent {
				event := replayErrorsMemberEvent(ChoreographyMemberJoined, replayErrorsMember(replayErrorsJoiner, replayErrorsNodeCapacity, replayErrorsAuthority))
				event.Node = ""
				return event
			}, want: choreographyReplayMemberRootError, keeps: true},
		{name: "join replaces an admitted member", setup: replayErrorsNothing,
			event: replayErrorsFixed(replayErrorsMemberEvent(ChoreographyMemberJoined,
				replayErrorsMember(replayErrorsWorker, replayErrorsNodeCapacity, replayErrorsOtherAuth))),
			want: choreographyReplayMemberReplacementError, keeps: true,
			check: func(t *testing.T, b *FirstNodeBroker, _ *indexedChoreographyTask) {
				require.Equal(t, replayErrorsAuthority, b.members[replayErrorsWorker].AuthorityID)
			}},
		{name: "join admits a new member", setup: replayErrorsNothing,
			event: replayErrorsFixed(replayErrorsMemberEvent(ChoreographyMemberJoined,
				replayErrorsMember(replayErrorsJoiner, replayErrorsNodeCapacity, replayErrorsOtherAuth))),
			check: func(t *testing.T, b *FirstNodeBroker, _ *indexedChoreographyTask) {
				require.Equal(t, replayErrorsOtherAuth, b.members[replayErrorsJoiner].AuthorityID)
				require.Equal(t, replayErrorsNodeCapacity, b.nodeCaps[replayErrorsJoiner])
				require.Equal(t, replayErrorsLedgerOID, b.memberEpoch[replayErrorsJoiner])
			}},
		{name: "drain names another authority", setup: replayErrorsNothing,
			event: replayErrorsFixed(replayErrorsMemberEvent(ChoreographyMemberDraining,
				replayErrorsMember(replayErrorsWorker, replayErrorsNodeCapacity, replayErrorsOtherAuth))),
			want: choreographyReplayMemberAuthorityError, keeps: true,
			check: func(t *testing.T, b *FirstNodeBroker, _ *indexedChoreographyTask) {
				require.False(t, b.draining[replayErrorsWorker])
			}},
		{name: "drain marks the member", setup: replayErrorsNothing,
			event: replayErrorsFixed(replayErrorsMemberEvent(ChoreographyMemberDraining,
				replayErrorsMember(replayErrorsWorker, replayErrorsNodeCapacity, replayErrorsAuthority))),
			check: func(t *testing.T, b *FirstNodeBroker, _ *indexedChoreographyTask) {
				require.True(t, b.draining[replayErrorsWorker])
				require.Equal(t, replayErrorsLedgerOID, b.memberEpoch[replayErrorsWorker])
			}},
		{name: "capacity below accepted claims",
			setup: func(b *FirstNodeBroker, _ *indexedChoreographyTask, _ *replayErrorsPolicy) {
				b.nodeUsed[replayErrorsWorker] = replayErrorsNodeCapacity
			},
			event: replayErrorsFixed(replayErrorsMemberEvent(ChoreographyMemberCapacityChanged,
				replayErrorsMember(replayErrorsWorker, replayErrorsLowCapacity, replayErrorsAuthority))),
			want: choreographyReplayCapacityError, keeps: true,
			check: func(t *testing.T, b *FirstNodeBroker, _ *indexedChoreographyTask) {
				require.Equal(t, replayErrorsNodeCapacity, b.nodeCaps[replayErrorsWorker])
			}},
		{name: "capacity raised", setup: replayErrorsNothing,
			event: replayErrorsFixed(replayErrorsMemberEvent(ChoreographyMemberCapacityChanged,
				replayErrorsMember(replayErrorsWorker, replayErrorsHighCapacity, replayErrorsAuthority))),
			check: func(t *testing.T, b *FirstNodeBroker, _ *indexedChoreographyTask) {
				require.Equal(t, replayErrorsHighCapacity, b.nodeCaps[replayErrorsWorker])
			}},
		{name: "stopping on a task ref", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyRunStopping, nil), want: choreographyReplayStopError, keeps: true,
			check: func(t *testing.T, b *FirstNodeBroker, _ *indexedChoreographyTask) { require.False(t, b.stopping) }},
		{name: "seal before stopping", setup: replayErrorsNothing,
			event: replayErrorsFixed(runEvent(ChoreographyRunSealed)), want: choreographyReplaySealError, keeps: true},
		{name: "seal keeps an active claim",
			setup: func(b *FirstNodeBroker, task *indexedChoreographyTask, p *replayErrorsPolicy) {
				stopping(b, task, p)
				replayErrorsClaimed(b, task)
			},
			event: func(*FirstNodeBroker) ChoreographyEvent {
				event := runEvent(ChoreographyRunSealed)
				event.Aborted = true
				return event
			}, want: choreographyReplaySealClaimError, keeps: true,
			check: func(t *testing.T, b *FirstNodeBroker, _ *indexedChoreographyTask) { require.False(t, b.sealed) }},
		{name: "seal keeps an unsettled pickup",
			setup: func(b *FirstNodeBroker, task *indexedChoreographyTask, p *replayErrorsPolicy) {
				stopping(b, task, p)
				replayErrorsWithPickup(task)
			},
			event: func(*FirstNodeBroker) ChoreographyEvent {
				event := runEvent(ChoreographyRunSealed)
				event.Aborted = true
				return event
			}, want: choreographyReplaySealClaimError, keeps: true},
		{name: "normal seal with unfinished tasks", setup: stopping,
			event: replayErrorsFixed(runEvent(ChoreographyRunSealed)), want: choreographyReplaySealTaskError, keeps: true},
		{name: "event names no task", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyTerminal, func(e *ChoreographyEvent) { e.Task = replayErrorsMissingTask }),
			want:  choreographyReplayUnknownTaskError, keeps: true},
		{name: "claim with a malformed pickup", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyClaimAccepted, func(e *ChoreographyEvent) { e.PickupID = replayErrorsBadPickup }),
			want:  choreographyAttemptPickupIdentityError, keeps: true},
		{name: "pickup settlement without a pickup", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyPickupSettled, func(e *ChoreographyEvent) { e.PickupID = replayErrorsPickupID }),
			want:  choreographyReplayDecisionError, keeps: true},
		{name: "contact loss without a pickup", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyPickupContactLost, func(e *ChoreographyEvent) { e.PickupID = replayErrorsPickupID }),
			want:  choreographyReplayClaimError, keeps: true},
		{name: "ready frame for another attempt", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyFrameReady, func(e *ChoreographyEvent) { e.Attempt = replayErrorsSecondAttempt }),
			want:  choreographyReplayFrameError, keeps: true},
		{name: "offer to an ineligible node", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyAssignmentOffered, func(e *ChoreographyEvent) { e.Node = replayErrorsStranger }),
			want:  choreographyReplayOfferError, keeps: true},
		{name: "offer to a worker with its slot", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyAssignmentOffered, func(e *ChoreographyEvent) {
				e.PriorTaskOID, e.InputsDigest = replayErrorsReservation, CompiledClaimInputDigest(e.TaskOID)
				e.SlotOID, e.SlotBranch = replayErrorsSlotOID, replayErrorsSlotBranch
			}),
			check: func(t *testing.T, _ *FirstNodeBroker, task *indexedChoreographyTask) {
				require.Equal(t, replayErrorsNextOID, task.tip)
				require.Equal(t, replayErrorsWorker, task.offeredNode)
			}},
		{name: "refusal without a proposal digest", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyClaimRefused, nil), want: choreographyReplayRefusalError, keeps: true},
		{name: "claim before execution start", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyClaimAccepted, nil), want: choreographyReplayClaimError, keeps: true},
		{name: "claim repeats a pickup",
			setup: func(b *FirstNodeBroker, task *indexedChoreographyTask, _ *replayErrorsPolicy) {
				b.executionStarted = true
				replayErrorsWithPickup(task)
			},
			event: replayErrorsValidClaim, want: choreographyReplayClaimError,
			check: func(t *testing.T, b *FirstNodeBroker, _ *indexedChoreographyTask) {
				require.Zero(t, b.used[ChoreographyBudgetBuild], "a refused claim charges no capacity")
			}},
		{name: "receipt ack without a pickup", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyAckAccepted, func(e *ChoreographyEvent) {
				e.PickupID, e.ResultReceiptOID = replayErrorsPickupID, replayErrorsResultOID
			}), want: choreographyReplayReplyError, keeps: true},
		{name: "ack without a pickup", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyAckAccepted, func(e *ChoreographyEvent) { e.PickupID = replayErrorsPickupID }),
			want:  choreographyReplayReplyError, keeps: true},
		{name: "result without a pickup", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyResultAccepted, func(e *ChoreographyEvent) { e.PickupID = replayErrorsPickupID }),
			want:  choreographyReplayReplyError, keeps: true},
		{name: "result without a claim", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyResultAccepted, nil), want: choreographyReplayReplyError, keeps: true},
		{name: "cancel without a claim", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyCancelIssued, nil), want: choreographyReplayCancelError, keeps: true},
		{name: "cancel with an unreadable reply deadline",
			setup: func(b *FirstNodeBroker, task *indexedChoreographyTask, _ *replayErrorsPolicy) {
				replayErrorsClaimed(b, task)
			},
			event: replayErrorsKind(ChoreographyCancelIssued, func(e *ChoreographyEvent) {
				e.PriorTaskOID, e.PickupID, e.CancelReplyDeadlineUTC = replayErrorsClaimOID, replayErrorsPickupID, replayErrorsBadTime
			}), want: choreographyReplayCancelError, keeps: true},
		{name: "cancel names another pickup",
			setup: func(b *FirstNodeBroker, task *indexedChoreographyTask, _ *replayErrorsPolicy) {
				replayErrorsClaimed(b, task)
				replayErrorsWithPickup(task)
			},
			event: replayErrorsKind(ChoreographyCancelIssued, func(e *ChoreographyEvent) {
				e.PriorTaskOID, e.PickupID, e.CancelReplyDeadlineUTC = replayErrorsClaimOID, replayErrorsOtherPickupID, replayErrorsDeadline
			}), want: choreographyReplayCancelError,
			check: func(t *testing.T, _ *FirstNodeBroker, task *indexedChoreographyTask) {
				require.Empty(t, task.pickups[replayErrorsPickupID].cancelOID)
			}},
		{name: "queue fence for an unoffered task", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyQueueFenced, nil), want: choreographyReplayQueueFenceError, keeps: true},
		{name: "queue fence of the offered task", setup: replayErrorsOffered(false),
			event: replayErrorsKind(ChoreographyQueueFenced, func(e *ChoreographyEvent) { e.PriorTaskOID = replayErrorsReservation }),
			check: func(t *testing.T, _ *FirstNodeBroker, task *indexedChoreographyTask) {
				require.Equal(t, replayErrorsNextOID, task.queueFence)
				require.Equal(t, replayErrorsReservation, task.queueOffered)
			}},
		{name: "pickup retry without a pickup", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyRetryReady, func(e *ChoreographyEvent) { e.PickupID = replayErrorsPickupID }),
			want:  choreographyReplayDecisionError, keeps: true},
		{name: "pickup terminal with a refused outcome",
			setup: replayErrorsRefuse(true, false, func(_ *FirstNodeBroker, task *indexedChoreographyTask) { replayErrorsWithPickup(task) }),
			event: replayErrorsPickupDecision(ChoreographyTerminal), cause: replayErrorsValidateCause, keeps: true},
		{name: "pickup terminal whose outcome is not applied",
			setup: replayErrorsRefuse(false, true, func(_ *FirstNodeBroker, task *indexedChoreographyTask) { replayErrorsWithPickup(task) }),
			event: replayErrorsPickupDecision(ChoreographyTerminal), cause: replayErrorsApplyCause},
		{name: "local outcome of the wrong kind", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyRetryReady, func(e *ChoreographyEvent) { e.Task = replayErrorsLocalTask }),
			want:  choreographyReplayLocalOutcomeError, keeps: true},
		{name: "local outcome refused", setup: func(b *FirstNodeBroker, task *indexedChoreographyTask, p *replayErrorsPolicy) {
			replayErrorsLocalClaimed(b, task, p)
			p.validateErr = replayErrorsValidateCause
		}, event: replayErrorsLocalDecision, cause: replayErrorsValidateCause},
		{name: "local outcome not applied", setup: func(b *FirstNodeBroker, task *indexedChoreographyTask, p *replayErrorsPolicy) {
			replayErrorsLocalClaimed(b, task, p)
			p.applyErr = replayErrorsApplyCause
		}, event: replayErrorsLocalDecision, cause: replayErrorsApplyCause},
		{name: "fenced offer terminal refused",
			setup: replayErrorsRefuse(true, false, func(b *FirstNodeBroker, task *indexedChoreographyTask) {
				replayErrorsOffered(true)(b, task, nil)
			}),
			event: replayErrorsOfferedDecision(ChoreographyTerminal, replayErrorsFailed), cause: replayErrorsValidateCause, keeps: true},
		{name: "unclaimed offer retried", setup: replayErrorsOffered(false),
			event: replayErrorsOfferedDecision(ChoreographyRetryReady, ""),
			check: func(t *testing.T, _ *FirstNodeBroker, task *indexedChoreographyTask) {
				require.Equal(t, replayErrorsSecondAttempt, task.attempt)
				require.Empty(t, task.offeredNode)
			}},
		{name: "fenced offer terminal not applied",
			setup: replayErrorsRefuse(false, true, func(b *FirstNodeBroker, task *indexedChoreographyTask) {
				replayErrorsOffered(true)(b, task, nil)
			}),
			event: replayErrorsOfferedDecision(ChoreographyTerminal, replayErrorsFailed), cause: replayErrorsApplyCause},
		{name: "fenced offer terminal", setup: replayErrorsOffered(true),
			event: replayErrorsOfferedDecision(ChoreographyTerminal, replayErrorsFailed),
			check: func(t *testing.T, b *FirstNodeBroker, task *indexedChoreographyTask) {
				require.True(t, task.terminal)
				require.Equal(t, replayErrorsFailed, b.packageState[replayErrorsPackage])
			}},
		{name: "decision without a claim", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyTerminal, nil), want: choreographyReplayDecisionError, keeps: true},
		{name: "retry that succeeded", setup: replayErrorsResultedSetup,
			event: replayErrorsClaimedDecision(ChoreographyRetryReady, "", true), want: choreographyReplayRetryPackageError, keeps: true},
		{name: "decision refused", setup: replayErrorsRefuse(true, false, replayErrorsResulted),
			event: replayErrorsClaimedDecision(ChoreographyTerminal, replayErrorsFailed, false), cause: replayErrorsValidateCause, keeps: true},
		{name: "decision retried", setup: replayErrorsResultedSetup,
			event: replayErrorsClaimedDecision(ChoreographyRetryReady, "", false),
			check: func(t *testing.T, b *FirstNodeBroker, task *indexedChoreographyTask) {
				require.Equal(t, replayErrorsSecondAttempt, task.attempt)
				require.Zero(t, b.used[ChoreographyBudgetBuild])
				require.Empty(t, task.claim)
			}},
		{name: "decision not applied", setup: replayErrorsRefuse(false, true, replayErrorsResulted),
			event: replayErrorsClaimedDecision(ChoreographyTerminal, replayErrorsFailed, false), cause: replayErrorsApplyCause},
		{name: "decision waits for package settlement", setup: replayErrorsResultedSetup,
			event: replayErrorsClaimedDecision(ChoreographyTerminal, "", true),
			check: func(t *testing.T, _ *FirstNodeBroker, task *indexedChoreographyTask) {
				require.True(t, task.terminal)
				require.True(t, task.pendingPackageSettlement)
			}},
		{name: "package settlement without a pending result", setup: replayErrorsNothing,
			event: replayErrorsFixed(replayErrorsSettledEvent(ChoreographyTaskPackageSettled)),
			want:  choreographyReplayTaskPackageSettlementError, keeps: true},
		{name: "package settlement refused", setup: replayErrorsRefuse(true, false, replayErrorsPendingSettlement),
			event: replayErrorsFixed(replayErrorsSettledEvent(ChoreographyTaskPackageSettled)), cause: replayErrorsValidateCause, keeps: true},
		{name: "package settlement not applied", setup: replayErrorsRefuse(false, true, replayErrorsPendingSettlement),
			event: replayErrorsFixed(replayErrorsSettledEvent(ChoreographyTaskPackageSettled)), cause: replayErrorsApplyCause, keeps: true},
		{name: "no-claim expiry from a worker", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyNoClaimExpired, nil), want: choreographyReplayNoClaimDeadlineError, keeps: true},
		{name: "no-claim expiry with a package outcome", setup: replayErrorsNothing,
			event: func(b *FirstNodeBroker) ChoreographyEvent {
				digest, err := digestChoreographyAdmissionPolicy(b.joinPolicy)
				if err != nil {
					panic(err)
				}
				event := replayErrorsWorkerEvent(ChoreographyNoClaimExpired)
				event.Node, event.PriorTaskOID, event.PackageOutcome = "", replayErrorsReservation, replayErrorsFailed
				event.BlockedBy, event.MissingPlacement = choreographyNoClaimCause(PlacementWorker), string(PlacementWorker)
				event.AdmissionDeadlineUTC, event.AdmissionPolicyDigest = b.admissionDeadlineUTC, digest
				return event
			}, want: choreographyReplayNoClaimOutcomeError, keeps: true},
		{name: "inert settlement without a pending cancel", setup: replayErrorsNothing,
			event: replayErrorsInertSettled, want: choreographyInertCancelStateError, keeps: true},
		{name: "inert settlement refused", setup: replayErrorsRefuse(true, false, replayErrorsPendingInert),
			event: replayErrorsInertSettled, cause: replayErrorsValidateCause, keeps: true},
		{name: "inert settlement not applied", setup: replayErrorsRefuse(false, true, replayErrorsPendingInert),
			event: replayErrorsInertSettled, cause: replayErrorsApplyCause, keeps: true},
		{name: "no-claim settlement without a pending failure", setup: replayErrorsNothing,
			event: replayErrorsNoClaimSettled, want: choreographyReplayNoClaimSettlementError, keeps: true},
		{name: "no-claim settlement refused", setup: replayErrorsRefuse(true, false, replayErrorsPendingNoClaim),
			event: replayErrorsNoClaimSettled, cause: replayErrorsValidateCause, keeps: true},
		{name: "no-claim settlement not applied", setup: replayErrorsRefuse(false, true, replayErrorsPendingNoClaim),
			event: replayErrorsNoClaimSettled, cause: replayErrorsApplyCause, keeps: true},
		{name: "blocked event without a cause", setup: replayErrorsNothing,
			event: replayErrorsKind(ChoreographyBlocked, nil), want: choreographyReplayBlockedTaskError, keeps: true},
		{name: "blocked event repeats a failed package",
			setup: func(b *FirstNodeBroker, _ *indexedChoreographyTask, _ *replayErrorsPolicy) {
				b.packageState[replayErrorsPackage] = replayErrorsFailed
			},
			event: replayErrorsBlocked, want: choreographyReplayBlockedOutcomeError, keeps: true},
		{name: "blocked event refused", setup: replayErrorsRefuse(true, false, nil),
			event: replayErrorsBlocked, cause: replayErrorsValidateCause, keeps: true},
		{name: "blocked event not applied", setup: replayErrorsRefuse(false, true, nil),
			event: replayErrorsBlocked, cause: replayErrorsApplyCause,
			check: func(t *testing.T, b *FirstNodeBroker, _ *indexedChoreographyTask) {
				require.Empty(t, b.packageState[replayErrorsPackage])
			}},
		{name: "blocked event settles the package", setup: replayErrorsNothing, event: replayErrorsBlocked,
			check: func(t *testing.T, b *FirstNodeBroker, task *indexedChoreographyTask) {
				require.True(t, task.terminal)
				require.Equal(t, replayErrorsFailed, b.packageState[replayErrorsPackage])
			}},
		{name: "unsupported event kind", setup: replayErrorsNothing,
			event: replayErrorsKind(replayErrorsUnsupported, nil),
			want:  fmt.Sprintf(choreographyReplayUnsupportedEventErrorFormat, replayErrorsUnsupported), keeps: true},
	}
}

func TestReplayErrorsEventsRefusedOrApplied(t *testing.T) {
	for _, row := range replayErrorsRows() {
		t.Run(row.name, func(t *testing.T) {
			broker, policy := replayErrorsBroker(t)
			task := broker.tasks[replayErrorsWorkerTask]
			row.setup(broker, task, policy)
			event := row.event(broker)
			before, used, nodeUsed := *task, broker.used[ChoreographyBudgetBuild], broker.nodeUsed[replayErrorsWorker]
			err := broker.replayEvent(event)
			switch {
			case row.cause != nil:
				require.ErrorIs(t, err, row.cause)
			case row.want != "":
				require.EqualError(t, err, row.want)
			default:
				require.NoError(t, err)
			}
			if row.keeps {
				require.Equal(t, before, *task, "a refused event leaves the replayed task as it was")
				require.Equal(t, used, broker.used[ChoreographyBudgetBuild])
				require.Equal(t, nodeUsed, broker.nodeUsed[replayErrorsWorker])
			}
			if row.check != nil {
				row.check(t, broker, task)
			}
		})
	}
}

// replayErrorsPersist serves fixed ledger pages and heads to a recovering
// first node and fails the step a row names.
type replayErrorsPersist struct {
	ChoreographyPersistable
	pages   []ChoreographyEventPage
	readErr error
	head    ChoreographyEventCursor
	headErr error
	stopErr error
	stops   int
}

func (p *replayErrorsPersist) ReadEvents(context.Context, ChoreographyEventCursor, int) (ChoreographyEventPage, error) {
	if p.readErr != nil {
		return ChoreographyEventPage{}, p.readErr
	}
	page := p.pages[0]
	if len(p.pages) > 1 {
		p.pages = p.pages[1:]
	}
	return page, nil
}

func (p *replayErrorsPersist) LedgerHead(context.Context) (ChoreographyEventCursor, error) {
	return p.head, p.headErr
}

func (p *replayErrorsPersist) StopClaims(context.Context) (ChoreographyEventCursor, error) {
	p.stops++
	return ChoreographyEventCursor{}, p.stopErr
}

func TestReplayErrorsRecoveryStopsAtTheFailingStep(t *testing.T) {
	readCause := errors.New("replay test: ledger unreadable")
	headCause := errors.New("replay test: head unreadable")
	stopCause := errors.New("replay test: stop not written")
	cursor := ChoreographyEventCursor{OID: replayErrorsCursorOID, Sequence: replayErrorsCursorStep}
	invalidation := ChoreographyEvent{Kind: ChoreographyInputInvalidation, Task: choreographyRunTaskID,
		TaskOID: replayErrorsRoot, GraphRootOID: replayErrorsRoot, LedgerOID: replayErrorsLedgerOID,
		OldPreparedOID: strings.Repeat("a", replayErrorsSHA1Hex), NewPreparedOID: strings.Repeat("b", replayErrorsSHA1Hex),
		AffectedTasks: []string{replayErrorsWorkerTask}}
	rows := []struct {
		name      string
		persist   *replayErrorsPersist
		noTasks   bool
		cancelled bool
		want      string
		cause     error
		stops     int
	}{
		{name: "incomplete options", persist: &replayErrorsPersist{}, noTasks: true,
			want: choreographyBrokerIncompleteFirstNodeBrokerConfigurationError},
		{name: "context ended", persist: &replayErrorsPersist{}, cancelled: true, cause: context.Canceled},
		{name: "ledger read fails", persist: &replayErrorsPersist{readErr: readCause}, cause: readCause},
		{name: "empty page claims more", persist: &replayErrorsPersist{pages: []ChoreographyEventPage{{More: true}}},
			want: choreographyReplayPageAdvanceError},
		{name: "replayed event refused", persist: &replayErrorsPersist{pages: []ChoreographyEventPage{{Cursor: cursor,
			Events: []ChoreographyEvent{{Kind: replayErrorsUnsupported, Task: replayErrorsWorkerTask, TaskOID: replayErrorsNextOID}}}}},
			want: fmt.Sprintf(choreographyReplayUnsupportedEventErrorFormat, replayErrorsUnsupported)},
		{name: "head read fails", persist: &replayErrorsPersist{pages: []ChoreographyEventPage{{}}, headErr: headCause},
			cause: headCause},
		{name: "stop after invalidation fails", persist: &replayErrorsPersist{head: cursor, stopErr: stopCause,
			pages: []ChoreographyEventPage{{Cursor: cursor, Head: cursor, Events: []ChoreographyEvent{invalidation}}}},
			cause: stopCause, stops: 1},
		{name: "head moved behind the cursor", persist: &replayErrorsPersist{pages: []ChoreographyEventPage{{}},
			head: ChoreographyEventCursor{OID: replayErrorsCursorOID}}, want: choreographyReplayCursorAdvanceError},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			opts := replayErrorsOptions(row.persist, &replayErrorsPolicy{applied: map[string]string{}})
			if row.noTasks {
				opts.Tasks = nil
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if row.cancelled {
				cancel()
			}
			broker, err := RecoverFirstNodeBroker(ctx, opts)
			require.Nil(t, broker, "a failed recovery hands back no broker")
			if row.cause != nil {
				require.ErrorIs(t, err, row.cause)
			} else {
				require.EqualError(t, err, row.want)
			}
			require.Equal(t, row.stops, row.persist.stops)
		})
	}
}
