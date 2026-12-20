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
// its mutex after it registered the proposal's arrival, until release.
func (f settlementTransactionFixture) holdClaimResolution(t *testing.T,
	tasks []string) (<-chan string, func()) {
	t.Helper()
	arrived, held := make(chan string, len(tasks)), make(chan struct{})
	f.broker.mu.Lock()
	resolve := f.broker.resolveBindings
	f.broker.resolveBindings = func(ctx context.Context, task, node string) (ChoreographyTaskBindings, error) {
		if slices.Contains(tasks, task) {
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
			// Refused as busy; T2 has made its bound position stale, so the
			// durable refusal may be signed as stale (vector 61).
			assert.Contains(t, []string{ChoreographyRefusalBusy, ChoreographyRefusalStale}, receipt.RefusalReason)
			assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task))
		})
	}
}
