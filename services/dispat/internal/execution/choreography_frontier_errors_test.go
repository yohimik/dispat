// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	frontierErrorsRootOID      = "frontier-errors-root"
	frontierErrorsNode         = "node-a"
	frontierErrorsOtherNode    = "node-b"
	frontierErrorsTask         = "core:build"
	frontierErrorsChild        = "app:build"
	frontierErrorsGate         = "gate:virtual"
	frontierErrorsPackage      = "core"
	frontierErrorsChildPackage = "app"
	frontierErrorsGatePackage  = "gate"
	frontierErrorsReservation  = "core-reservation"
	frontierErrorsNextTip      = "core-next-tip"
	frontierErrorsOffer        = "core-offer"
	frontierErrorsClaim        = "core-claim"
	frontierErrorsPickup       = "core-pickup"
	frontierErrorsReceipt      = "core-receipt"
	frontierErrorsOutput       = "core-output"
	frontierErrorsCancel       = "core-cancel"
	frontierErrorsTerminalOID  = "core-terminal"
	frontierErrorsLedgerOID    = "ledger-one"
	frontierErrorsSucceeded    = "succeeded"
	frontierErrorsCapacity     = 2
	frontierErrorsFirstAttempt = 1
	frontierErrorsSequence     = 1
)

var (
	frontierErrorsSkipFailure  = errors.New("frontier errors: skip policy failed")
	frontierErrorsApplyFailure = errors.New("frontier errors: outcome policy failed")
)

// frontierErrorsPolicy is an outcome policy whose ShouldSkip and ApplyOutcome
// fail on demand, so the frontier's propagation of a policy error is visible.
type frontierErrorsPolicy struct {
	skipErr  error
	applyErr error
	applied  map[string]string
}

func (p *frontierErrorsPolicy) ValidateOutcome(string, string) error { return nil }

func (p *frontierErrorsPolicy) ApplyOutcome(pkg, status string) error {
	if p.applyErr != nil {
		return p.applyErr
	}
	p.applied[pkg] = status
	return nil
}

func (p *frontierErrorsPolicy) ShouldSkip(string) (bool, string, error) {
	return false, "", p.skipErr
}

func frontierErrorsBinding() ChoreographyRunBinding {
	return ChoreographyRunBinding{Run: "run", Generation: "gen", PlanDigest: "plan", GraphDigest: "graph"}
}

func frontierErrorsSpecs() []ChoreographyTaskSpec {
	return []ChoreographyTaskSpec{
		{Task: frontierErrorsTask, Package: frontierErrorsPackage, Kind: KindBuild,
			ReservationOID: frontierErrorsReservation, Weight: 1, Placement: PlacementWorker,
			EligibleNodes: []string{frontierErrorsNode, frontierErrorsOtherNode}},
		{Task: frontierErrorsChild, Package: frontierErrorsChildPackage, Kind: KindBuild,
			ReservationOID: "app-reservation", Weight: 1, Placement: PlacementWorker,
			EligibleNodes: []string{frontierErrorsNode}, Predecessors: []string{frontierErrorsTask}},
		{Task: frontierErrorsGate, Package: frontierErrorsGatePackage, Virtual: true,
			Predecessors: []string{frontierErrorsTask}},
	}
}

// frontierErrorsFrontier is an initialized, started compiled frontier with
// one claimable task whose children are a real task and a virtual gate.
func frontierErrorsFrontier(t *testing.T) (*ChoreographyFrontier, *frontierErrorsPolicy) {
	t.Helper()
	frontier, err := NewCompiledChoreographyFrontier(CompiledChoreographyFrontierOptions{
		Binding: frontierErrorsBinding(), GraphRootOID: frontierErrorsRootOID,
		Node:  ChoreographyRuntimeNode{Name: frontierErrorsNode, Capacity: frontierErrorsCapacity, Platform: "linux/amd64"},
		Tasks: frontierErrorsSpecs()})
	require.NoError(t, err)
	policy := &frontierErrorsPolicy{applied: map[string]string{}}
	require.NoError(t, frontier.AttachOutcomePolicy(policy))
	frontier.initialized, frontier.started = true, true
	return frontier, policy
}

func frontierErrorsEvent(kind ChoreographyEventKind) ChoreographyEvent {
	return ChoreographyEvent{Kind: kind, Sequence: frontierErrorsSequence, Task: frontierErrorsTask,
		Attempt: frontierErrorsFirstAttempt, TaskOID: frontierErrorsNextTip,
		PriorTaskOID: frontierErrorsReservation, GraphRootOID: frontierErrorsRootOID}
}

func frontierErrorsPickupOf(task *choreographyFrontierTask) *choreographyFrontierPickup {
	pickup := &choreographyFrontierPickup{claimOID: frontierErrorsClaim, node: frontierErrorsOtherNode,
		attempt: frontierErrorsFirstAttempt, resultReceiptOID: frontierErrorsReceipt, outputOID: frontierErrorsOutput}
	task.pickups[frontierErrorsPickup] = pickup
	task.currentPickupID = frontierErrorsPickup
	task.state = frontierBusy
	return pickup
}

func frontierErrorsPickupEvent(kind ChoreographyEventKind) ChoreographyEvent {
	event := frontierErrorsEvent(kind)
	event.PickupID, event.ClaimOID, event.Node = frontierErrorsPickup, frontierErrorsClaim, frontierErrorsOtherNode
	event.ResultReceiptOID, event.OutputOID = frontierErrorsReceipt, frontierErrorsOutput
	return event
}

type frontierErrorsRow struct {
	name    string
	prepare func(f *ChoreographyFrontier, task *choreographyFrontierTask, policy *frontierErrorsPolicy)
	event   func() ChoreographyEvent
	want    string
	wantIs  error
}

func frontierErrorsRejections() []frontierErrorsRow {
	none := func(*ChoreographyFrontier, *choreographyFrontierTask, *frontierErrorsPolicy) {}
	failSkip := func(_ *ChoreographyFrontier, _ *choreographyFrontierTask, p *frontierErrorsPolicy) {
		p.skipErr = frontierErrorsSkipFailure
	}
	kind := func(k ChoreographyEventKind, mutate func(*ChoreographyEvent)) func() ChoreographyEvent {
		return func() ChoreographyEvent {
			event := frontierErrorsEvent(k)
			mutate(&event)
			return event
		}
	}
	pickupKind := func(k ChoreographyEventKind, mutate func(*ChoreographyEvent)) func() ChoreographyEvent {
		return func() ChoreographyEvent {
			event := frontierErrorsPickupEvent(k)
			mutate(&event)
			return event
		}
	}
	keep := func(*ChoreographyEvent) {}
	terminalOf := func(k ChoreographyEventKind, tip string) func(*ChoreographyFrontier, *choreographyFrontierTask, *frontierErrorsPolicy) {
		return func(_ *ChoreographyFrontier, task *choreographyFrontierTask, _ *frontierErrorsPolicy) {
			task.state, task.tipOID = frontierTerminal, tip
			task.terminal = ChoreographyEvent{Kind: k, TaskOID: tip, Attempt: frontierErrorsFirstAttempt,
				ResultReceiptOID: frontierErrorsReceipt, Succeeded: true}
		}
	}
	return []frontierErrorsRow{
		{name: "output admission rejection outside settlement", prepare: none,
			event: kind(ChoreographyClaimAccepted, func(e *ChoreographyEvent) { e.OutputAdmissionRejected = true }),
			want:  frontierTaskPackageSettlementError},
		{name: "second initialization", prepare: none,
			event: kind(ChoreographyInitializationComplete, func(e *ChoreographyEvent) {
				e.Task, e.TaskOID = choreographyRunTaskID, frontierErrorsRootOID
			}), want: frontierInitializationMismatchError},
		{name: "second execution start", prepare: none,
			event: kind(ChoreographyExecutionStarted, func(e *ChoreographyEvent) {
				e.Task, e.TaskOID, e.Attempt, e.AdmissionDeadlineUTC = choreographyRunTaskID, frontierErrorsRootOID, 0, "deadline"
			}), want: frontierExecutionStartMismatchError},
		{name: "task event before initialization",
			prepare: func(f *ChoreographyFrontier, _ *choreographyFrontierTask, _ *frontierErrorsPolicy) {
				f.initialized = false
			},
			event: kind(ChoreographyClaimAccepted, keep), want: frontierBeforeInitializationError},
		{name: "membership without member", prepare: none,
			event: kind(ChoreographyMemberJoined, func(e *ChoreographyEvent) {
				e.Task, e.Node = choreographyMembershipTaskID, frontierErrorsNode
			}), want: frontierMembershipMismatchError},
		{name: "own capacity change to zero", prepare: none,
			event: kind(ChoreographyMemberCapacityChanged, func(e *ChoreographyEvent) {
				e.Task, e.Node = choreographyMembershipTaskID, frontierErrorsNode
				e.Member = &ChoreographyRuntimeNode{Name: frontierErrorsNode}
			}), want: frontierInvalidMembershipError},
		{name: "seal before stop", prepare: none,
			event: kind(ChoreographyRunSealed, func(e *ChoreographyEvent) { e.Task, e.Attempt = choreographyRunTaskID, 0 }),
			want:  frontierInvalidRunSealError},
		{name: "invalidation without old prepared input", prepare: none,
			event: kind(ChoreographyInputInvalidation, func(e *ChoreographyEvent) {
				e.Task, e.TaskOID, e.NewPreparedOID = choreographyRunTaskID, frontierErrorsRootOID, "new"
				e.AffectedTasks = []string{frontierErrorsTask}
			}), want: frontierInvalidInputInvalidationError},
		{name: "invalidation names a task twice", prepare: none,
			event: kind(ChoreographyInputInvalidation, func(e *ChoreographyEvent) {
				e.Task, e.TaskOID, e.OldPreparedOID, e.NewPreparedOID = choreographyRunTaskID, frontierErrorsRootOID, "old", "new"
				e.AffectedTasks = []string{frontierErrorsTask, frontierErrorsTask}
			}), want: frontierInputInvalidationTaskError},
		{name: "stopping event names a node", prepare: none,
			event: kind(ChoreographyRunStopping, func(e *ChoreographyEvent) {
				e.Task, e.Attempt, e.Node = choreographyRunTaskID, 0, frontierErrorsNode
			}), want: frontierInvalidRunStoppingError},
		{name: "event of an unknown task", prepare: none,
			event: kind(ChoreographyClaimAccepted, func(e *ChoreographyEvent) { e.Task = "missing:build" }),
			want:  frontierUnreadyTaskEventError},
		{name: "package outcome on a claim", prepare: none,
			event: kind(ChoreographyClaimAccepted, func(e *ChoreographyEvent) {
				e.Package, e.PackageOutcome = frontierErrorsPackage, frontierErrorsSucceeded
			}), want: frontierUnboundPackageOutcomeError},
		{name: "outcome policy refuses the outcome",
			prepare: func(_ *ChoreographyFrontier, task *choreographyFrontierTask, p *frontierErrorsPolicy) {
				p.applyErr, task.state = frontierErrorsApplyFailure, frontierBusy
			},
			event: kind(ChoreographyTerminal, func(e *ChoreographyEvent) {
				e.Package, e.PackageOutcome = frontierErrorsPackage, frontierErrorsSucceeded
			}), wantIs: frontierErrorsApplyFailure},
		{name: "event names another package", prepare: none,
			event: kind(ChoreographyClaimAccepted, func(e *ChoreographyEvent) { e.Package = frontierErrorsChildPackage }),
			want:  frontierWrongEventPackageError},
		{name: "frame ready on a busy task",
			prepare: func(_ *ChoreographyFrontier, task *choreographyFrontierTask, _ *frontierErrorsPolicy) {
				task.state = frontierBusy
			},
			event: kind(ChoreographyFrameReady, func(e *ChoreographyEvent) { e.TaskOID = frontierErrorsReservation }),
			want:  frontierFrameReadyTipError},
		{name: "offer without node", prepare: none,
			event: kind(ChoreographyAssignmentOffered, keep), want: frontierOfferTipError},
		{name: "queue fence without offer", prepare: none,
			event: kind(ChoreographyQueueFenced, keep), want: frontierQueueFenceError},
		{name: "refusal without proposal", prepare: none,
			event: kind(ChoreographyClaimRefused, keep), want: frontierInvalidClaimRefusalError},
		{name: "claim of a terminal task",
			prepare: func(_ *ChoreographyFrontier, task *choreographyFrontierTask, _ *frontierErrorsPolicy) {
				task.state = frontierTerminal
			},
			event: kind(ChoreographyClaimAccepted, func(e *ChoreographyEvent) {
				e.Node, e.AssignmentOID = frontierErrorsNode, frontierErrorsOffer
			}), want: frontierClaimStateConflictError},
		{name: "claim of another task root", prepare: none,
			event: kind(ChoreographyClaimAccepted, func(e *ChoreographyEvent) {
				e.Node, e.AssignmentOID, e.PriorTaskOID = frontierErrorsNode, frontierErrorsOffer, "other-root"
			}), want: frontierWrongClaimRootError},
		{name: "claim from another node than offered",
			prepare: func(_ *ChoreographyFrontier, task *choreographyFrontierTask, _ *frontierErrorsPolicy) {
				task.state, task.tipOID, task.offeredOID, task.offeredNode = frontierOffered, frontierErrorsOffer, frontierErrorsOffer, frontierErrorsNode
			},
			event: kind(ChoreographyClaimAccepted, func(e *ChoreographyEvent) {
				e.Node, e.AssignmentOID, e.PriorTaskOID = frontierErrorsOtherNode, frontierErrorsOffer, frontierErrorsOffer
			}), want: frontierWrongOfferedClaimError},
		{name: "pickup claim of an executor-owned task",
			prepare: func(_ *ChoreographyFrontier, task *choreographyFrontierTask, _ *frontierErrorsPolicy) {
				task.spec.ExecutorOwned = true
			},
			event: kind(ChoreographyClaimAccepted, func(e *ChoreographyEvent) {
				e.Node, e.AssignmentOID, e.PickupID = frontierErrorsNode, frontierErrorsOffer, frontierErrorsPickup
			}), want: frontierPickupIdentityError},
		{name: "pickup result without pickup", prepare: none,
			event: pickupKind(ChoreographyResultAccepted, keep), want: frontierPickupIdentityError},
		{name: "result without claim", prepare: none,
			event: kind(ChoreographyResultAccepted, keep), want: frontierResultWithoutClaimError},
		{name: "cancel without claim", prepare: none,
			event: kind(ChoreographyCancelIssued, keep), want: frontierCancelWithoutClaimError},
		{name: "contact loss without pickup", prepare: none,
			event: pickupKind(ChoreographyPickupContactLost, keep), want: frontierPickupIdentityError},
		{name: "pickup settlement without pickup", prepare: none,
			event: pickupKind(ChoreographyPickupSettled, keep), want: frontierPickupIdentityError},
		{name: "pickup retry that claims success",
			prepare: func(_ *ChoreographyFrontier, task *choreographyFrontierTask, _ *frontierErrorsPolicy) {
				frontierErrorsPickupOf(task)
				task.tipOID = frontierErrorsReservation
			},
			event: pickupKind(ChoreographyRetryReady, func(e *ChoreographyEvent) { e.Succeeded = true }),
			want:  frontierPickupIdentityError},
		{name: "retry without claim", prepare: none,
			event: kind(ChoreographyRetryReady, keep), want: frontierRetryWithoutClaimError},
		{name: "unclaimed retry from another node",
			prepare: func(_ *ChoreographyFrontier, task *choreographyFrontierTask, _ *frontierErrorsPolicy) {
				task.state, task.offeredOID, task.offeredNode = frontierOffered, frontierErrorsOffer, frontierErrorsNode
			},
			event: kind(ChoreographyRetryReady, func(e *ChoreographyEvent) {
				e.PriorTaskOID, e.Node = frontierErrorsOffer, frontierErrorsOtherNode
			}), want: frontierUnclaimedRetryFenceError},
		{name: "claimed retry without result",
			prepare: func(_ *ChoreographyFrontier, task *choreographyFrontierTask, _ *frontierErrorsPolicy) {
				task.state = frontierBusy
			},
			event: kind(ChoreographyRetryReady, keep), want: frontierClaimedRetryResultError},
		{name: "pickup terminal without pickup", prepare: none,
			event: pickupKind(ChoreographyTerminal, keep), want: frontierPickupIdentityError},
		{name: "pickup terminal whose gate policy fails",
			prepare: func(f *ChoreographyFrontier, task *choreographyFrontierTask, p *frontierErrorsPolicy) {
				failSkip(f, task, p)
				frontierErrorsPickupOf(task)
				task.tipOID = frontierErrorsReservation
			},
			event: pickupKind(ChoreographyTerminal, func(e *ChoreographyEvent) {
				e.Package, e.PackageOutcome, e.Succeeded = frontierErrorsPackage, frontierErrorsSucceeded, true
			}), wantIs: frontierErrorsSkipFailure},
		{name: "terminal without attempt", prepare: none,
			event: kind(ChoreographyTerminal, keep), want: frontierTerminalWithoutAttemptError},
		{name: "unclaimed terminal that succeeded",
			prepare: func(_ *ChoreographyFrontier, task *choreographyFrontierTask, _ *frontierErrorsPolicy) {
				task.state = frontierQueueFenced
			},
			event: kind(ChoreographyTerminal, func(e *ChoreographyEvent) { e.Succeeded = true }),
			want:  frontierUnclaimedTerminalFenceError},
		{name: "successful terminal without output",
			prepare: func(_ *ChoreographyFrontier, task *choreographyFrontierTask, _ *frontierErrorsPolicy) {
				task.state = frontierBusy
			},
			event: kind(ChoreographyTerminal, func(e *ChoreographyEvent) {
				e.Succeeded, e.Package, e.PackageOutcome = true, frontierErrorsPackage, frontierErrorsSucceeded
			}), want: frontierSuccessfulTerminalResultError},
		{name: "terminal whose gate policy fails",
			prepare: func(f *ChoreographyFrontier, task *choreographyFrontierTask, p *frontierErrorsPolicy) {
				failSkip(f, task, p)
				task.state = frontierBusy
			},
			event: kind(ChoreographyTerminal, func(e *ChoreographyEvent) {
				e.Succeeded, e.OutputOID = true, frontierErrorsOutput
				e.Package, e.PackageOutcome = frontierErrorsPackage, frontierErrorsSucceeded
			}), wantIs: frontierErrorsSkipFailure},
		{name: "package settlement before terminal", prepare: none,
			event: kind(ChoreographyTaskPackageSettled, keep), want: frontierTaskPackageSettlementError},
		{name: "package settlement whose gate policy fails",
			prepare: func(f *ChoreographyFrontier, task *choreographyFrontierTask, p *frontierErrorsPolicy) {
				terminalOf(ChoreographyTerminal, frontierErrorsTerminalOID)(f, task, p)
				failSkip(f, task, p)
			},
			event: kind(ChoreographyTaskPackageSettled, func(e *ChoreographyEvent) {
				e.TaskOID, e.PriorTaskOID = frontierErrorsTerminalOID, frontierErrorsTerminalOID
				e.Package, e.PackageOutcome = frontierErrorsPackage, frontierErrorsSucceeded
			}), wantIs: frontierErrorsSkipFailure},
		{name: "blocked while busy",
			prepare: func(_ *ChoreographyFrontier, task *choreographyFrontierTask, _ *frontierErrorsPolicy) {
				task.state = frontierBusy
			},
			event: kind(ChoreographyBlocked, func(e *ChoreographyEvent) { e.BlockedBy = "dep" }),
			want:  frontierBlockedWithoutCauseError},
		{name: "blocked whose gate policy fails", prepare: failSkip,
			event:  kind(ChoreographyBlocked, func(e *ChoreographyEvent) { e.BlockedBy = "dep" }),
			wantIs: frontierErrorsSkipFailure},
		{name: "no-claim expiry while busy",
			prepare: func(_ *ChoreographyFrontier, task *choreographyFrontierTask, _ *frontierErrorsPolicy) {
				task.state = frontierBusy
			},
			event: kind(ChoreographyNoClaimExpired, func(e *ChoreographyEvent) { e.BlockedBy = "placement" }),
			want:  frontierNoClaimWithoutCauseError},
		{name: "packageless no-claim expiry whose gate policy fails",
			prepare: func(f *ChoreographyFrontier, task *choreographyFrontierTask, p *frontierErrorsPolicy) {
				failSkip(f, task, p)
				task.spec.Package = frontierNoPackage
			},
			event:  kind(ChoreographyNoClaimExpired, func(e *ChoreographyEvent) { e.BlockedBy = "placement" }),
			wantIs: frontierErrorsSkipFailure},
		{name: "no-claim settlement before expiry", prepare: none,
			event: kind(ChoreographyNoClaimPackageSettled, keep), want: frontierNoClaimSettlementError},
		{name: "no-claim settlement whose gate policy fails",
			prepare: func(f *ChoreographyFrontier, task *choreographyFrontierTask, p *frontierErrorsPolicy) {
				terminalOf(ChoreographyNoClaimExpired, frontierErrorsTerminalOID)(f, task, p)
				failSkip(f, task, p)
			},
			event: kind(ChoreographyNoClaimPackageSettled, func(e *ChoreographyEvent) {
				e.TaskOID, e.PriorTaskOID = frontierErrorsTerminalOID, frontierErrorsTerminalOID
				e.Package, e.PackageOutcome = frontierErrorsPackage, frontierPackageOutcomeFailed
			}), wantIs: frontierErrorsSkipFailure},
		{name: "inert cancel before stop", prepare: none,
			event: kind(ChoreographyInertCancelled, func(e *ChoreographyEvent) { e.BlockedBy = choreographyInertCancelCause }),
			want:  frontierInertCancelStateError},
		{name: "packageless inert cancel whose gate policy fails",
			prepare: func(f *ChoreographyFrontier, task *choreographyFrontierTask, p *frontierErrorsPolicy) {
				failSkip(f, task, p)
				f.stopped, task.spec.Package = true, frontierNoPackage
			},
			event:  kind(ChoreographyInertCancelled, func(e *ChoreographyEvent) { e.BlockedBy = choreographyInertCancelCause }),
			wantIs: frontierErrorsSkipFailure},
		{name: "inert settlement before cancel", prepare: none,
			event: kind(ChoreographyInertCancelSettled, keep), want: frontierInertCancelSettlementError},
		{name: "inert settlement whose gate policy fails",
			prepare: func(f *ChoreographyFrontier, task *choreographyFrontierTask, p *frontierErrorsPolicy) {
				terminalOf(ChoreographyInertCancelled, frontierErrorsTerminalOID)(f, task, p)
				failSkip(f, task, p)
			},
			event: kind(ChoreographyInertCancelSettled, func(e *ChoreographyEvent) {
				e.TaskOID, e.PriorTaskOID = frontierErrorsTerminalOID, frontierErrorsTerminalOID
				e.Package, e.PackageOutcome = frontierErrorsPackage, choreographyInertCancelOutcomeFailed
			}), wantIs: frontierErrorsSkipFailure},
		{name: "unknown kind", prepare: none,
			event: kind(ChoreographyEventKind("frontier-errors-unknown"), keep), want: frontierUnknownEventKindError},
	}
}

// TestFrontierErrorsQuarantinesEveryRejectedEvent applies one invalid event
// per row: the page is refused with its own reason, the cursor does not move,
// and every later page is refused as quarantined.
func TestFrontierErrorsQuarantinesEveryRejectedEvent(t *testing.T) {
	for _, row := range frontierErrorsRejections() {
		t.Run(row.name, func(t *testing.T) {
			frontier, policy := frontierErrorsFrontier(t)
			row.prepare(frontier, frontier.tasks[frontierErrorsTask], policy)
			page := ChoreographyEventPage{Cursor: ChoreographyEventCursor{OID: frontierErrorsLedgerOID, Sequence: frontierErrorsSequence},
				Events: []ChoreographyEvent{row.event()}}
			err := frontier.ApplyEventPage(page)
			if row.wantIs != nil {
				require.ErrorIs(t, err, row.wantIs)
			} else {
				require.EqualError(t, err, row.want)
			}
			require.True(t, frontier.failed)
			require.Equal(t, ChoreographyEventCursor{}, frontier.Cursor())
			require.EqualError(t, frontier.ApplyEventPage(page), frontierQuarantinedError)
		})
	}
}

func TestFrontierErrorsRefusesPagesWithoutPolicyOrContiguity(t *testing.T) {
	frontier, err := NewCompiledChoreographyFrontier(CompiledChoreographyFrontierOptions{
		Binding: frontierErrorsBinding(), GraphRootOID: frontierErrorsRootOID,
		Node:  ChoreographyRuntimeNode{Name: frontierErrorsNode, Capacity: frontierErrorsCapacity},
		Tasks: frontierErrorsSpecs()})
	require.NoError(t, err)
	page := ChoreographyEventPage{Cursor: ChoreographyEventCursor{OID: frontierErrorsLedgerOID}}
	require.EqualError(t, frontier.ApplyEventPage(page), frontierMissingPackagePolicyError)
	require.True(t, frontier.failed)
	_, _, err = frontier.SelectReady()
	require.EqualError(t, err, frontierQuarantinedError)

	contiguous, _ := frontierErrorsFrontier(t)
	require.EqualError(t, contiguous.ApplyEventPage(ChoreographyEventPage{}), frontierNoncontiguousPageError)
	require.True(t, contiguous.failed)
}

func TestFrontierErrorsRefusesInvalidConstruction(t *testing.T) {
	binding := frontierErrorsBinding()
	node := ChoreographyRuntimeNode{Name: frontierErrorsNode, Capacity: frontierErrorsCapacity}
	rows := []struct {
		name    string
		options ChoreographyFrontierOptions
		want    string
	}{
		{name: "no node", options: ChoreographyFrontierOptions{Binding: binding}, want: frontierIncompleteIdentityError},
		{name: "policy of another node", options: ChoreographyFrontierOptions{Binding: binding, Node: frontierErrorsNode,
			NodePolicy: []ChoreographyRuntimeNode{{Name: frontierErrorsOtherNode, Capacity: 1}}}, want: frontierInvalidNodePolicyError},
		{name: "duplicate task", options: ChoreographyFrontierOptions{Binding: binding, Node: frontierErrorsNode,
			Tasks: []ChoreographyTaskSpec{{Task: frontierErrorsTask}, {Task: frontierErrorsTask}}}, want: frontierInvalidTaskIdentityError},
		{name: "unknown predecessor", options: ChoreographyFrontierOptions{Binding: binding, Node: frontierErrorsNode,
			Tasks: []ChoreographyTaskSpec{{Task: frontierErrorsTask, Predecessors: []string{"missing"}}}},
			want: "execution: invalid interpreted predecessor of " + frontierErrorsTask},
		{name: "cycle", options: ChoreographyFrontierOptions{Binding: binding, Node: frontierErrorsNode,
			Tasks: []ChoreographyTaskSpec{{Task: "a", Predecessors: []string{"b"}}, {Task: "b", Predecessors: []string{"a"}}}},
			want: frontierCycleError},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			frontier, err := NewChoreographyFrontier(row.options)
			require.EqualError(t, err, row.want)
			require.Nil(t, frontier)
		})
	}
	_, err := NewCompiledChoreographyFrontier(CompiledChoreographyFrontierOptions{Binding: binding, Node: node})
	require.EqualError(t, err, frontierMissingSignedRootError)
	_, err = NewCompiledChoreographyFrontier(CompiledChoreographyFrontierOptions{Binding: binding,
		GraphRootOID: frontierErrorsRootOID, Node: ChoreographyRuntimeNode{Name: frontierErrorsNode}})
	require.EqualError(t, err, frontierInvalidNodePolicyError)
}

func TestFrontierErrorsRefusesLateOrFailingPolicy(t *testing.T) {
	frontier, policy := frontierErrorsFrontier(t)
	require.EqualError(t, frontier.AttachOutcomePolicy(policy), frontierLateOutcomePolicyError)

	gateRoot, err := NewCompiledChoreographyFrontier(CompiledChoreographyFrontierOptions{
		Binding: frontierErrorsBinding(), GraphRootOID: frontierErrorsRootOID,
		Node: ChoreographyRuntimeNode{Name: frontierErrorsNode, Capacity: frontierErrorsCapacity},
		Tasks: []ChoreographyTaskSpec{{Task: frontierErrorsGate, Package: frontierErrorsGatePackage, Virtual: true},
			{Task: frontierErrorsChild, Package: frontierErrorsChildPackage, Kind: KindBuild,
				EligibleNodes: []string{frontierErrorsNode}, Predecessors: []string{frontierErrorsGate}}}})
	require.NoError(t, err)
	failing := &frontierErrorsPolicy{skipErr: frontierErrorsSkipFailure, applied: map[string]string{}}
	require.ErrorIs(t, gateRoot.AttachOutcomePolicy(failing), frontierErrorsSkipFailure)
	require.True(t, gateRoot.failed)
	require.Equal(t, 1, gateRoot.tasks[frontierErrorsChild].remaining, "a failed gate releases no child")
}

func TestFrontierErrorsRefusesSelectionsWithoutExactState(t *testing.T) {
	frontier, policy := frontierErrorsFrontier(t)
	_, _, _, err := frontier.ReadyClaimInputs(frontierErrorsTask)
	require.EqualError(t, err, frontierReadyInputStateError)
	require.EqualError(t, frontier.ReturnUnproposed(frontierErrorsTask), frontierUnproposedStateError)
	require.EqualError(t, frontier.RequeueFenced(frontierErrorsTask), frontierRefusedRequeueError)
	require.Equal(t, frontierAbsentPreparedInputOID, frontier.PreparedInputOID("missing"))
	_, available := frontier.CompletedOutput(frontierErrorsTask)
	require.False(t, available)
	_, found := frontier.PeekBlocked()
	require.False(t, found)

	child := frontier.tasks[frontierErrorsChild]
	child.remaining, child.state, child.tipOID = 0, frontierPending, "app-reservation"
	_, _, _, err = frontier.ReadyClaimInputs(frontierErrorsChild)
	require.EqualError(t, err, frontierUnsettledPredecessorError)
	frontier.tasks[frontierErrorsTask].state = frontierTerminal
	_, _, _, err = frontier.ReadyClaimInputs(frontierErrorsChild)
	require.EqualError(t, err, frontierUnsignedPredecessorError)

	interpreted, err := NewChoreographyFrontier(ChoreographyFrontierOptions{Binding: frontierErrorsBinding(),
		Node: frontierErrorsNode, Tasks: []ChoreographyTaskSpec{{Task: frontierErrorsTask}}})
	require.NoError(t, err)
	_, _, _, err = interpreted.ReadyClaimInputs(frontierErrorsTask)
	require.EqualError(t, err, frontierReadyMissingRootError)

	policy.skipErr = frontierErrorsSkipFailure
	_, selected, err := frontier.SelectReady()
	require.NoError(t, err, "the only ready task is terminal now")
	require.False(t, selected)
	skipping, skippingPolicy := frontierErrorsFrontier(t)
	skippingPolicy.skipErr = frontierErrorsSkipFailure
	_, selected, err = skipping.SelectReady()
	require.ErrorIs(t, err, frontierErrorsSkipFailure)
	require.False(t, selected)
	require.True(t, skipping.failed)
	require.Equal(t, frontierReady, skipping.tasks[frontierErrorsTask].state)
}

func TestFrontierErrorsUpdatesDeferredTasksOnlyForItsOwnNode(t *testing.T) {
	frontier, _ := frontierErrorsFrontier(t)
	require.EqualError(t, frontier.UpdateNodePolicy(ChoreographyRuntimeNode{Name: frontierErrorsOtherNode, Capacity: 1}),
		frontierInvalidMembershipError)
	var missing *ChoreographyFrontier
	require.EqualError(t, missing.UpdateNodePolicy(ChoreographyRuntimeNode{Name: frontierErrorsNode, Capacity: 1}),
		frontierInvalidMembershipError)

	frontier.tasks[frontierErrorsTask].spec.Weight = frontierErrorsCapacity + 1
	frontier.deferred = []string{frontierErrorsTask, frontierErrorsChild, "missing"}
	require.NoError(t, frontier.UpdateNodePolicy(ChoreographyRuntimeNode{Name: frontierErrorsNode, Capacity: frontierErrorsCapacity}))
	require.Equal(t, []string{frontierErrorsTask}, frontier.deferred, "only the ready task too heavy for the node stays deferred")
	require.NoError(t, frontier.UpdateNodePolicy(ChoreographyRuntimeNode{Name: frontierErrorsNode, Capacity: frontierErrorsCapacity + 1}))
	require.Empty(t, frontier.deferred)
	require.Contains(t, frontier.ready, frontierErrorsTask)
}

func TestFrontierErrorsFencesOnlyConflictingTransitions(t *testing.T) {
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: frontierErrorsBinding(), Task: frontierErrorsTask,
		Attempt: frontierErrorsFirstAttempt, Node: frontierErrorsNode, ExpectedOID: frontierErrorsReservation, ProposalID: "proposal"}
	event := func(kind ChoreographyEventKind) ChoreographyEvent {
		return ChoreographyEvent{Kind: kind, Task: frontierErrorsTask, Attempt: frontierErrorsFirstAttempt,
			Node: frontierErrorsNode, TaskOID: frontierErrorsNextTip, PriorTaskOID: frontierErrorsReservation}
	}
	require.False(t, IsClaimProposalFencedByEvent(proposal, event(ChoreographyClaimRefused)),
		"a refusal of another proposal digest does not fence this proposal")
	require.True(t, IsClaimProposalFencedByEvent(proposal, event(ChoreographyQueueFenced)))
	require.True(t, IsClaimProposalFencedByEvent(proposal, event(ChoreographyRetryReady)))
	require.False(t, IsClaimProposalFencedByEvent(proposal, event(ChoreographyFrameReady)))
}
