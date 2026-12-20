// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// arrivalCompetingTasks are two tasks of other packages, ready from the run's
// start, that node-a proposes ordinarily while the build runs.
var arrivalCompetingTasks = []string{"lint:check", "docs:check"}

// newArrivalFixture is the settlement fixture with the competing tasks.
func newArrivalFixture(t *testing.T) settlementTransactionFixture {
	t.Helper()
	return newSettlementTransactionFixtureOf(t, []ChoreographyTaskSpec{{Task: "core:build", Package: "core"},
		{Task: "consumer:build", Package: "consumer", Predecessors: []string{"core:build"},
			NeedsPreparedInput: true},
		{Task: arrivalCompetingTasks[0], Package: "lint"}, {Task: arrivalCompetingTasks[1], Package: "docs"}})
}

// holdClaimResolution holds the first node's binding resolution of an
// ordinary proposal for one of the tasks, the step AcceptClaim takes outside
// its mutex after it registered the proposal's arrival, until release. The
// package settlement transaction's own resolution is not held.
func (f settlementTransactionFixture) holdClaimResolution(t *testing.T,
	tasks []string) (<-chan string, func()) {
	t.Helper()
	arrived, held := make(chan string, len(tasks)), make(chan struct{})
	f.broker.mu.Lock()
	resolve := f.broker.resolveBindings
	f.broker.resolveBindings = func(ctx context.Context, task, node string) (ChoreographyTaskBindings, error) {
		if _, isSettlement := findChoreographyPendingSettlement(ctx); !isSettlement && slices.Contains(tasks, task) {
			arrived <- task
			<-held
		}
		return resolve(ctx, task, node)
	}
	f.broker.mu.Unlock()
	isReleased := false
	release := func() {
		if !isReleased {
			isReleased = true
			close(held)
		}
	}
	t.Cleanup(release)
	return arrived, release
}

// ordinaryProposal is node-a's ordinary proposal for one of the fixture's
// tasks, bound to the ledger's current head.
func (f settlementTransactionFixture) ordinaryProposal(t *testing.T, task string) ChoreographyClaimProposal {
	t.Helper()
	spec := f.persist.tasks[task]
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: f.binding, Task: task, Attempt: 1,
		Node: "node-a", Branch: spec.Branch, ExpectedOID: spec.ReservationOID, InputsDigest: spec.InputsDigest,
		PickupID: NewChoreographyPickupID(), ProposalID: "ordinary-" + task}
	completeChoreographyFixtureClaim(t, f.persist, &proposal)
	return proposal
}

type arrivalClaimOutcome struct {
	task    string
	receipt ChoreographyReceipt
	err     error
}

// proposeWhileHeld sends node-a's ordinary proposals for the competing tasks
// through AcceptClaim and returns once each one's arrival is registered and
// its decision held.
func (f settlementTransactionFixture) proposeWhileHeld(t *testing.T, arrived <-chan string) <-chan arrivalClaimOutcome {
	t.Helper()
	outcomes := make(chan arrivalClaimOutcome, len(arrivalCompetingTasks))
	for _, task := range arrivalCompetingTasks {
		proposal := f.ordinaryProposal(t, task)
		go func() {
			receipt, err := f.broker.AcceptClaim(context.Background(), proposal)
			outcomes <- arrivalClaimOutcome{task: task, receipt: receipt, err: err}
		}()
	}
	for range arrivalCompetingTasks {
		<-arrived
	}
	return outcomes
}

// TestContinuationIsDecidedAfterTheProposalsThatReachedTheFirstNodeFirst:
// two ordinary proposals of node-a for other tasks (weight 1 each) reach the
// first node through AcceptClaim before the build's Result and are still
// undecided at the package settlement transaction's tip. Where the node's
// capacity or the run budget holds both of them but not the continuation as
// well, they together make the continuation busy: it is refused and T2
// carries no claim, and both proposals are decided on the capacity they
// reached first: both are admitted. Where there is room for
// all three, the continuation is admitted and so are both proposals.
func TestContinuationIsDecidedAfterTheProposalsThatReachedTheFirstNodeFirst(t *testing.T) {
	const competingWeight = 2
	for _, row := range []struct {
		name                 string
		nodeRoom, budgetRoom int
		isAdmitted           bool
	}{
		{name: "node capacity", nodeRoom: competingWeight, budgetRoom: competingWeight + 1},
		{name: "run budget", nodeRoom: competingWeight + 1, budgetRoom: competingWeight},
		{name: "room for both", nodeRoom: competingWeight + 1, budgetRoom: competingWeight + 1, isAdmitted: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			f := newArrivalFixture(t)
			f.broker.mu.Lock()
			consumer := f.broker.tasks[f.consumer.Task].spec
			f.broker.nodeCaps["node-a"] = f.broker.nodeUsed["node-a"] + row.nodeRoom*consumer.Weight
			f.broker.budgets[consumer.Budget] = f.broker.used[consumer.Budget] + row.budgetRoom*consumer.Weight
			f.broker.mu.Unlock()
			arrived, release := f.holdClaimResolution(t, arrivalCompetingTasks)
			outcomes := f.proposeWhileHeld(t, arrived)
			entry := f.continuationEntry(t)
			require.NoError(t, f.settle(t))
			receipt := f.answer(t, entry)
			release()
			for range arrivalCompetingTasks {
				outcome := <-outcomes
				require.NoError(t, outcome.err, outcome.task)
				assert.True(t, outcome.receipt.Accepted, "%s: %+v", outcome.task, outcome.receipt)
			}
			f.broker.mu.Lock()
			used, capacity := f.broker.nodeUsed["node-a"], f.broker.nodeCaps["node-a"]
			runUsed, budget := f.broker.used[consumer.Budget], f.broker.budgets[consumer.Budget]
			f.broker.mu.Unlock()
			assert.LessOrEqual(t, used, capacity)
			assert.LessOrEqual(t, runUsed, budget)
			if row.isAdmitted {
				assert.True(t, receipt.Accepted, "%+v", receipt)
				return
			}
			assert.True(t, receipt.Refused, "%+v", receipt)
			// Refused as busy after T2, whose preparation of the consumer
			// follows the continuation's bound position: the refusal is
			// signed as stale and derived, no event written (vector 61).
			assert.Equal(t, ChoreographyRefusalStale, receipt.RefusalReason)
			assert.Empty(t, f.eventsOf(ChoreographyClaimRefused, f.consumer.Task))
			assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task))
		})
	}
}

// Tasks of the share fixture: the build's settlement makes the next build
// ready, the one task it readies that a node can claim; the gate check is
// free from the run's start and, with the consumer that waits on it, the
// longest chain, so the first node's share assigns it to node-a.
const (
	shareFixtureNextTask = "next:build"
	shareFixtureGateTask = "gate:check"
)

// newShareFixture is the settlement fixture whose consumer also waits on the
// gate check, so the settlement prepares nothing.
func newShareFixture(t *testing.T) settlementTransactionFixture {
	t.Helper()
	f := newSettlementTransactionFixtureOf(t, []ChoreographyTaskSpec{{Task: "core:build", Package: "core"},
		{Task: "consumer:build", Package: "consumer", Predecessors: []string{"core:build", shareFixtureGateTask},
			NeedsPreparedInput: true},
		{Task: shareFixtureNextTask, Package: "next", Predecessors: []string{"core:build"}},
		{Task: shareFixtureGateTask, Package: "gate"}})
	f.broker.mu.Lock()
	defer f.broker.mu.Unlock()
	f.broker.nodeCaps["node-a"] = f.broker.nodeUsed["node-a"] + len(f.persist.opts.Tasks)
	f.broker.budgets[f.consumer.Budget] = f.broker.used[f.consumer.Budget] + len(f.persist.opts.Tasks)
	resolve := f.broker.resolveBindings
	f.broker.resolveBindings = func(ctx context.Context, task, node string) (ChoreographyTaskBindings, error) {
		if task == shareFixtureNextTask {
			return ChoreographyTaskBindings{PredecessorResultOIDs: f.predecessors.Load().([]string)}, nil
		}
		return resolve(ctx, task, node)
	}
	return f
}

// continuationEntryFor is node-a's continuation for the task as it arrives
// with the build's Result: bound before the Result's acceptance, its input
// identity unbound.
func (f settlementTransactionFixture) continuationEntryFor(t *testing.T, task string) *choreographyPendingContinuation {
	t.Helper()
	return f.continuationEntryOf(t, f.build.Task, f.claim.Cursor.OID, task)
}

// continuationEntryOf is node-a's continuation for the task, sent with the
// finished task's Result and bound to the ledger position given.
func (f settlementTransactionFixture) continuationEntryOf(t *testing.T, finished, boundLedgerOID,
	task string) *choreographyPendingContinuation {
	t.Helper()
	spec := f.persist.tasks[task]
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: f.binding, Task: task, Attempt: 1,
		Node: "node-a", Branch: spec.Branch, ExpectedOID: spec.ReservationOID,
		PickupID: NewChoreographyPickupID(), ProposalID: "continuation-" + task, Continuation: true}
	completeChoreographyFixtureClaim(t, f.persist, &proposal)
	proposal.Bindings, proposal.BindingsDigest, proposal.resolvedBindings = ChoreographyTaskBindings{}, "", nil
	proposal.ExpectedLedgerOID = boundLedgerOID
	require.NoError(t, proposal.validate())
	query, err := FormatClaimReceiptQuery(proposal)
	require.NoError(t, err)
	return f.broker.registerContinuation(t.Context(), nodeAResultOf(finished), proposal, query.ProposalDigest)
}

// TestContinuationIsAdmittedForTheReadiedTaskOrTheNodesShare: through a real
// package settlement transaction that makes one task ready a node can claim,
// the continuation is admitted for that task although the first node's
// share assigns node-a another, and for node-a's share, a task free before
// the settlement; for any other task it is refused and no claim is written.
func TestContinuationIsAdmittedForTheReadiedTaskOrTheNodesShare(t *testing.T) {
	for _, row := range []struct {
		task       string
		isAdmitted bool
	}{
		{task: shareFixtureNextTask, isAdmitted: true},
		{task: shareFixtureGateTask, isAdmitted: true},
		{task: "consumer:build"},
	} {
		t.Run(row.task, func(t *testing.T) {
			f := newShareFixture(t)
			entry := f.continuationEntryFor(t, row.task)
			require.NoError(t, f.settle(t))
			receipt := f.answer(t, entry)
			claims := f.eventsOf(ChoreographyClaimAccepted, row.task)
			if !row.isAdmitted {
				assert.True(t, receipt.Refused, "%+v", receipt)
				assert.Empty(t, claims)
				return
			}
			require.True(t, receipt.Accepted, "%+v", receipt)
			require.Len(t, claims, 1)
			settlements := f.eventsOf(ChoreographyTaskPackageSettled, f.build.Task)
			require.Len(t, settlements, 1)
			assert.Equal(t, settlements[0].LedgerOID, claims[0].SettlementLedgerOID)
		})
	}
}

// TestContinuationForATaskAnEarlierProposalTakesIsRefused: node-a's
// continuation names the gate check, its share and free before the
// settlement, but an ordinary proposal for the gate check reached the first
// node before the Result. Decided before T2, it holds the task; still
// undecided at T2's tip, it is decided first and is admitted. Either way the
// continuation is refused and T2 carries no claim, so the ordinary
// proposal's claim is the task's only one.
func TestContinuationForATaskAnEarlierProposalTakesIsRefused(t *testing.T) {
	for _, row := range []struct {
		name        string
		isUndecided bool
	}{{name: "decided before the settlement"}, {name: "undecided at its tip", isUndecided: true}} {
		t.Run(row.name, func(t *testing.T) {
			f := newShareFixture(t)
			outcomes := make(chan arrivalClaimOutcome, 1)
			proposal := f.ordinaryProposal(t, shareFixtureGateTask)
			release := func() {}
			if row.isUndecided {
				var arrived <-chan string
				arrived, release = f.holdClaimResolution(t, []string{shareFixtureGateTask})
				go func() {
					receipt, err := f.broker.AcceptClaim(context.Background(), proposal)
					outcomes <- arrivalClaimOutcome{receipt: receipt, err: err}
				}()
				<-arrived
			} else {
				receipt, err := f.broker.AcceptClaim(t.Context(), proposal)
				outcomes <- arrivalClaimOutcome{receipt: receipt, err: err}
			}
			entry := f.continuationEntryFor(t, shareFixtureGateTask)
			require.NoError(t, f.settle(t))
			receipt := f.answer(t, entry)
			release()
			outcome := <-outcomes
			require.NoError(t, outcome.err)
			assert.True(t, outcome.receipt.Accepted, "%+v", outcome.receipt)
			assert.True(t, receipt.Refused, "%+v", receipt)
			claims := f.eventsOf(ChoreographyClaimAccepted, shareFixtureGateTask)
			require.Len(t, claims, 1)
			assert.Equal(t, proposal.ProposalID, claims[0].ProposalID)
			assert.Empty(t, claims[0].SettlementLedgerOID)
		})
	}
}

// TestOrdinaryProposalForTheContinuationsTaskAroundTheSettlement: while
// node-a's continuation for the next build waits for its package settlement
// transaction, an ordinary proposal for the next build decided before that
// transaction finds it not ready; one bound before it and decided after it
// is stale, its dependency being the settlement. Neither takes the task:
// the continuation is admitted.
func TestOrdinaryProposalForTheContinuationsTaskAroundTheSettlement(t *testing.T) {
	for _, row := range []struct {
		name          string
		isDecidedLate bool
		reason        string
	}{
		{name: "decided before", reason: ChoreographyRefusalNotReady},
		{name: "decided after", isDecidedLate: true, reason: ChoreographyRefusalStale},
	} {
		t.Run(row.name, func(t *testing.T) {
			f := newShareFixture(t)
			entry := f.continuationEntryFor(t, shareFixtureNextTask)
			proposal := f.ordinaryProposal(t, shareFixtureNextTask)
			outcomes := make(chan arrivalClaimOutcome, 1)
			release := func() {}
			if row.isDecidedLate {
				var arrived <-chan string
				arrived, release = f.holdClaimResolution(t, []string{shareFixtureNextTask})
				go func() {
					receipt, err := f.broker.AcceptClaim(context.Background(), proposal)
					outcomes <- arrivalClaimOutcome{receipt: receipt, err: err}
				}()
				<-arrived
			} else {
				receipt, err := f.broker.AcceptClaim(t.Context(), proposal)
				outcomes <- arrivalClaimOutcome{receipt: receipt, err: err}
			}
			require.NoError(t, f.settle(t))
			receipt := f.answer(t, entry)
			release()
			outcome := <-outcomes
			require.NoError(t, outcome.err)
			assert.True(t, outcome.receipt.Refused, "%+v", outcome.receipt)
			assert.Equal(t, row.reason, outcome.receipt.RefusalReason)
			assert.True(t, receipt.Accepted, "%+v", receipt)
			claims := f.eventsOf(ChoreographyClaimAccepted, shareFixtureNextTask)
			require.Len(t, claims, 1)
			assert.NotEmpty(t, claims[0].SettlementLedgerOID)
		})
	}
}

// claimsNaming lists the claims, of any task, that name the settlement
// transaction whose first event is given.
func (f settlementTransactionFixture) claimsNaming(settlementLedgerOID string) []ChoreographyEvent {
	f.persist.mu.Lock()
	defer f.persist.mu.Unlock()
	var named []ChoreographyEvent
	for _, event := range f.persist.events {
		if event.Kind == ChoreographyClaimAccepted && event.SettlementLedgerOID == settlementLedgerOID {
			named = append(named, event)
		}
	}
	return named
}

// Tasks of the two-Result fixture: a second build of node-a and its user.
const (
	twoResultsSecondBuild = "lib:build"
	twoResultsSecondUser  = "libuser:build"
)

// TestTwoResultsInFlightEachSettleWithTheirOwnContinuation: node-a runs two
// builds at once; each Result carries a continuation for the task its own
// package settlement readies. Each settlement transaction carries at most
// one claim, its own continuation's, naming that transaction's first event;
// the node's capacity is never exceeded: with two slots both continuations
// are admitted, with one slot only the first settled.
func TestTwoResultsInFlightEachSettleWithTheirOwnContinuation(t *testing.T) {
	for _, row := range []struct {
		name     string
		capacity int
	}{{name: "two slots", capacity: 2}, {name: "one slot", capacity: 1}} {
		t.Run(row.name, func(t *testing.T) {
			f := newSettlementTransactionFixtureOf(t, []ChoreographyTaskSpec{{Task: "core:build", Package: "core"},
				{Task: "consumer:build", Package: "consumer", Predecessors: []string{"core:build"},
					NeedsPreparedInput: true},
				{Task: twoResultsSecondBuild, Package: "lib"},
				{Task: twoResultsSecondUser, Package: "libuser", Predecessors: []string{twoResultsSecondBuild}}})
			f.broker.mu.Lock()
			f.broker.nodeCaps["node-a"] = row.capacity
			f.broker.budgets[f.consumer.Budget] = len(f.persist.opts.Tasks)
			resolve := f.broker.resolveBindings
			f.broker.resolveBindings = func(ctx context.Context, task, node string) (ChoreographyTaskBindings, error) {
				if task != twoResultsSecondUser {
					return resolve(ctx, task, node)
				}
				f.broker.mu.Lock()
				defer f.broker.mu.Unlock()
				parent := f.broker.tasks[twoResultsSecondBuild]
				return ChoreographyTaskBindings{PredecessorResultOIDs: []string{
					choreographyPredecessorIdentity(parent.resultOutputOID, parent.tip)}}, nil
			}
			f.broker.mu.Unlock()
			first := f.continuationEntryFor(t, f.consumer.Task)

			secondClaim := f.ordinaryProposal(t, twoResultsSecondBuild)
			claimed, err := f.broker.AcceptClaim(t.Context(), secondClaim)
			require.NoError(t, err)
			require.True(t, claimed.Accepted, "%+v", claimed)
			t.Cleanup(f.broker.RegisterResultValidator(twoResultsSecondBuild, func(Result) error { return nil }))
			acceptPackageFixtureResult(t, f.fixture, f.broker, f.binding, f.persist.tasks[twoResultsSecondBuild],
				claimed, secondClaim, "second-result", StatusSucceeded)
			second := f.continuationEntryOf(t, twoResultsSecondBuild, claimed.Cursor.OID, twoResultsSecondUser)

			require.NoError(t, f.settle(t))
			require.NoError(t, f.broker.SettleTaskPackage(t.Context(), ChoreographyTaskPackageSettlement{
				TaskID: twoResultsSecondBuild, PackageOutcome: resultSettlementBuiltOutcome}))
			firstReceipt, secondReceipt := f.answer(t, first), f.answer(t, second)
			f.broker.mu.Lock()
			used := f.broker.nodeUsed["node-a"]
			f.broker.mu.Unlock()
			assert.LessOrEqual(t, used, row.capacity)

			require.True(t, firstReceipt.Accepted, "%+v", firstReceipt)
			for _, pair := range []struct{ finished, task string }{
				{finished: f.build.Task, task: f.consumer.Task}, {finished: twoResultsSecondBuild, task: twoResultsSecondUser}} {
				settlements := f.eventsOf(ChoreographyTaskPackageSettled, pair.finished)
				require.Len(t, settlements, 1)
				named := f.claimsNaming(settlements[0].LedgerOID)
				assert.LessOrEqual(t, len(named), 1, "one claim at most names a settlement transaction")
				for _, claim := range named {
					assert.Equal(t, pair.task, claim.Task, "the claim names its own Result's settlement")
				}
			}
			if row.capacity == 1 {
				assert.True(t, secondReceipt.Refused, "%+v", secondReceipt)
				assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, twoResultsSecondUser))
				return
			}
			assert.True(t, secondReceipt.Accepted, "%+v", secondReceipt)
			assert.Len(t, f.eventsOf(ChoreographyClaimAccepted, twoResultsSecondUser), 1)
		})
	}
}
