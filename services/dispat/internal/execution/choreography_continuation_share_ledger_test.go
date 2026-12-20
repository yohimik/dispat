// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Tasks and nodes of the share ledger fixture. node-0 sorts before node-a,
// so node-a's share is the head only where node-0 is left out.
const (
	shareLedgerOtherNode  = "node-0"
	shareLedgerLongTask   = "long:run"
	shareLedgerPriorTask  = "prior:run"
	shareLedgerMiddleTask = "r1:run"
	shareLedgerLastTask   = "r2:run"
	shareLedgerNodeACap   = 2
	shareLedgerOtherCap   = 1
	// shareLedgerConsumerIndex is the consumer's place in the fixture's
	// tasks: the build and the consumer keep the fixture's input identity.
	shareLedgerConsumerIndex = 1
)

// newShareLedgerFixture is the settlement fixture run by node-a, of two
// slots, and node-0, of one, where every task may run on both. The claims
// named in order are admitted before node-a's claim of the build. The
// build's settlement readies no task a node can claim, so node-a's
// continuation is admitted only for its share of the gate check, r1 and r2.
func newShareLedgerFixture(t *testing.T, order ...shareLedgerClaim) settlementTransactionFixture {
	t.Helper()
	executors := []string{shareLedgerOtherNode, "node-a"}
	spec := func(name string, predecessors ...string) ChoreographyTaskSpec {
		return ChoreographyTaskSpec{Task: name, Package: strings.Split(name, ":")[0], Predecessors: predecessors,
			Placement: PlacementAnyNode, EligibleNodes: executors}
	}
	consumer := spec("consumer:build", "core:build", shareFixtureGateTask)
	consumer.NeedsPreparedInput = true
	tasks := []ChoreographyTaskSpec{spec("core:build"), consumer, spec(shareFixtureGateTask),
		spec(shareLedgerLongTask), spec(shareLedgerPriorTask), spec(shareLedgerMiddleTask), spec(shareLedgerLastTask)}
	return newSettlementTransactionFixtureFrom(t, settlementFixtureSettings{tasks: tasks,
		adjustOptions: func(opts *FirstNodeBrokerOptions) {
			other := opts.Members[0]
			other.Name, other.First, other.Capacity = shareLedgerOtherNode, false, shareLedgerOtherCap
			opts.Members[0].Capacity = shareLedgerNodeACap
			opts.Members = append(opts.Members, other)
			opts.NodeCapacity = map[string]int{"node-a": shareLedgerNodeACap, shareLedgerOtherNode: shareLedgerOtherCap}
			opts.Budgets = map[string]int{ChoreographyBudgetBuild: len(tasks)}
			// As in a compiled run, the first node derives the input
			// identity of the tasks the test claims, so a continuation's
			// bound identity replays.
			opts.Tasks = slices.Clone(opts.Tasks)
			for index := range opts.Tasks {
				if index > shareLedgerConsumerIndex {
					opts.Tasks[index].InputsDigest = ""
				}
			}
		},
		beforeBuildClaim: func(broker *FirstNodeBroker, persist *GitChoreographyPersist) {
			for _, claim := range order {
				admitShareLedgerClaim(t, broker, persist, claim)
			}
		}})
}

// shareLedgerClaim is an ordinary claim the share ledger fixture admits.
// One whose answer is lost is written to the ledger first and admitted
// when its node sends it again, by its receipt.
type shareLedgerClaim struct {
	task, node   string
	isAnswerLost bool
}

// admitShareLedgerClaim admits the node's ordinary claim of the task.
func admitShareLedgerClaim(t *testing.T, broker *FirstNodeBroker, persist *GitChoreographyPersist, claim shareLedgerClaim) {
	t.Helper()
	task, node := claim.task, claim.node
	spec := persist.tasks[task]
	inputs, err := ChoreographyReadyInputsDigest(persist.opts.Binding, task, nil)
	require.NoError(t, err)
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: persist.opts.Binding, Task: task, Attempt: 1,
		Node: node, Branch: spec.Branch, ExpectedOID: spec.ReservationOID, InputsDigest: inputs,
		PickupID: NewChoreographyPickupID(), ProposalID: "share-" + task}
	completeChoreographyFixtureClaim(t, persist, &proposal)
	if claim.isAnswerLost {
		written, err := persist.PersistClaim(t.Context(), proposal)
		require.NoError(t, err)
		require.True(t, written.Accepted, "%+v", written)
	}
	receipt, err := broker.AcceptClaim(t.Context(), proposal)
	require.NoError(t, err)
	require.True(t, receipt.Accepted, "%+v", receipt)
}

// shareOf is the task the broker's share check admits for node-a counted
// from the claim node-a held before the finished task's.
func shareOf(broker *FirstNodeBroker, finished string) string {
	broker.mu.Lock()
	defer broker.mu.Unlock()
	since := broker.tasks[finished].sharePreviousClaim
	for _, task := range []string{shareFixtureGateTask, shareLedgerMiddleTask, shareLedgerLastTask} {
		if broker.isContinuationTaskSharedLocked(choreographyContinuationShareQuery{
			proposal: ChoreographyClaimProposal{Node: "node-a", Task: task}, since: since}) {
			return task
		}
	}
	return ""
}

// TestContinuationShareNumbersTheClaimsOfTheLedger: the claims numbered by
// AcceptClaim, by its answer from a receipt, by a continuation's settlement
// and by a replay decide the share. node-0 holds the long task. Where node-0 claimed it before node-a's
// claim before the build, node-0 is held up and node-a's continuation is
// admitted for the head; where node-0 claimed it after, node-0 counts and the
// continuation is admitted for the middle. After the continuation, the share
// counted from the claim before the build's and from the one before the
// continuation's is the same at the first node and at a first node that
// replays the ledger.
func TestContinuationShareNumbersTheClaimsOfTheLedger(t *testing.T) {
	for _, row := range []struct {
		name                     string
		order                    []shareLedgerClaim
		continuation             string
		afterBuild, afterSuccess string
	}{
		{name: "held up", order: []shareLedgerClaim{{task: shareLedgerLongTask, node: shareLedgerOtherNode},
			{task: shareLedgerPriorTask, node: "node-a"}},
			continuation: shareFixtureGateTask, afterBuild: shareLedgerMiddleTask, afterSuccess: shareLedgerMiddleTask},
		{name: "recent", order: []shareLedgerClaim{{task: shareLedgerPriorTask, node: "node-a"},
			{task: shareLedgerLongTask, node: shareLedgerOtherNode}},
			continuation: shareLedgerMiddleTask, afterBuild: shareLedgerLastTask, afterSuccess: shareFixtureGateTask},
		{name: "recent, admitted by its receipt", order: []shareLedgerClaim{{task: shareLedgerPriorTask, node: "node-a"},
			{task: shareLedgerLongTask, node: shareLedgerOtherNode, isAnswerLost: true}},
			continuation: shareLedgerMiddleTask, afterBuild: shareLedgerLastTask, afterSuccess: shareFixtureGateTask},
	} {
		t.Run(row.name, func(t *testing.T) {
			f := newShareLedgerFixture(t, row.order...)
			entry := f.continuationEntryFor(t, row.continuation)
			require.NoError(t, f.settle(t))
			receipt := f.answer(t, entry)
			require.True(t, receipt.Accepted, "%+v", receipt)
			require.Len(t, f.eventsOf(ChoreographyClaimAccepted, row.continuation), 1)
			assert.Equal(t, row.afterBuild, shareOf(f.broker, f.build.Task), "counted from the claim before the build's")
			assert.Equal(t, row.afterSuccess, shareOf(f.broker, row.continuation), "counted from the build's claim")

			restarted, err := NewGitChoreographyPersist(f.persist.opts)
			require.NoError(t, err)
			f.opts.Persist = restarted
			replayed, err := RecoverFirstNodeBroker(t.Context(), f.opts)
			require.NoError(t, err)
			assert.Equal(t, row.afterBuild, shareOf(replayed, f.build.Task), "replayed: from the claim before the build's")
			assert.Equal(t, row.afterSuccess, shareOf(replayed, row.continuation), "replayed: from the build's claim")
		})
	}
}
