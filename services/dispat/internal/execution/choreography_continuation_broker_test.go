// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// continuationEntry is node-a's continuation for the consumer as it arrives
// with the build's Result: bound to the ledger position before the Result's
// acceptance, its input identity unbound.
func (f settlementTransactionFixture) continuationEntry(t *testing.T) *choreographyPendingContinuation {
	t.Helper()
	proposal := f.continuationProposal(t)
	proposal.boundInputsDigest, proposal.resolvedBindings = "", nil
	require.NotEmpty(t, f.claim.Cursor.OID)
	proposal.ExpectedLedgerOID = f.claim.Cursor.OID
	query, err := FormatClaimReceiptQuery(proposal)
	require.NoError(t, err)
	return f.broker.registerContinuation(t.Context(), nodeAResultOf(f.build.Task), proposal, query.ProposalDigest)
}

func (f settlementTransactionFixture) answer(t *testing.T, entry *choreographyPendingContinuation) ChoreographyReceipt {
	t.Helper()
	answer := f.broker.awaitContinuation(t.Context(), entry)
	require.False(t, answer.IsUnsettled)
	return answer.Receipt
}

func (f settlementTransactionFixture) eventsOf(kind ChoreographyEventKind, task string) []ChoreographyEvent {
	f.persist.mu.Lock()
	defer f.persist.mu.Unlock()
	var events []ChoreographyEvent
	for _, event := range f.persist.events {
		if event.Kind == kind && event.Task == task {
			events = append(events, event)
		}
	}
	return events
}

// TestContinuationIsAdmittedAtThePackageSettlementTransactionsTip: the
// continuation, bound before the Result's acceptance and terminal, is
// admitted as the last event of the package settlement transaction and
// names its first event; the Result's events are no dependency of it; it
// takes the slot the terminal released (node capacity 1); the claim binds
// the inputs digest the first node derives, which a cold reader re-derives.
func TestContinuationIsAdmittedAtThePackageSettlementTransactionsTip(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	entry := f.continuationEntry(t)
	require.NoError(t, f.settle(t))
	receipt := f.answer(t, entry)
	require.True(t, receipt.Accepted, "%+v", receipt)
	events := f.lastEvents(3)
	require.Equal(t, ChoreographyTaskPackageSettled, events[0].Kind)
	require.Equal(t, ChoreographyFrameReady, events[1].Kind)
	require.Equal(t, ChoreographyClaimAccepted, events[2].Kind)
	assert.Equal(t, events[0].LedgerOID, events[2].SettlementLedgerOID)
	f.broker.mu.Lock()
	expected, err := f.broker.readyInputsDigest(f.broker.tasks[f.consumer.Task])
	claimOwner, used := f.broker.tasks[f.consumer.Task].owner, f.broker.nodeUsed["node-a"]
	answered := f.broker.tasks[f.consumer.Task].inputsDigest
	f.broker.mu.Unlock()
	require.NoError(t, err)
	assert.Equal(t, expected, events[2].InputsDigest)
	assert.Equal(t, expected, answered, "the Result that answers the claim is checked against the bound digest")
	assert.Equal(t, "node-a", claimOwner)
	assert.Equal(t, f.consumer.Weight, used, "the claim charges the slot the terminal released")

	restarted, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	f.opts.Persist = restarted
	recovered, err := RecoverFirstNodeBroker(t.Context(), f.opts)
	require.NoError(t, err, "a cold reader accepts the claim that names its transaction")
	assert.NotEmpty(t, recovered.tasks[f.consumer.Task].claim)
}

// TestContinuationYieldsToAnEarlierProposal: an ordinary proposal for the
// same task that took the broker mutex before the Result is decided first;
// the continuation is refused and T2 carries no claim.
func TestContinuationYieldsToAnEarlierProposal(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	f.broker.mu.Lock()
	earlier := f.broker.noteClaimArrivalLocked(ChoreographyClaimProposal{Task: f.consumer.Task, Node: "node-b"})
	f.broker.mu.Unlock()
	defer f.broker.forgetClaimArrival(earlier)
	entry := f.continuationEntry(t)
	require.NoError(t, f.settle(t))
	receipt := f.answer(t, entry)
	assert.True(t, receipt.Refused)
	assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task))
}

// TestContinuationYieldsToAnEarlierProposalForTheSameCapacity: an ordinary
// proposal of another task that reached the first node before the Result and
// is still undecided at T2's tip is decided first: where the node's capacity
// or the run budget holds only one of them, the continuation is refused as
// busy and leaves the room to it. Where both fit, the continuation is
// admitted.
func TestContinuationYieldsToAnEarlierProposalForTheSameCapacity(t *testing.T) {
	for _, row := range []struct {
		name       string
		node       string
		isRunFull  bool
		isNodeFull bool
		isAdmitted bool
	}{
		{name: "node capacity", node: "node-a", isNodeFull: true},
		{name: "run budget", node: "node-b", isRunFull: true},
		{name: "room for both", node: "node-a", isAdmitted: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			f := newSettlementTransactionFixture(t)
			f.broker.mu.Lock()
			consumer := f.broker.tasks[f.consumer.Task].spec
			f.broker.nodeCaps["node-a"] = f.broker.nodeUsed["node-a"] + 2*consumer.Weight
			f.broker.budgets[consumer.Budget] = f.broker.used[consumer.Budget] + 2*consumer.Weight
			if row.isNodeFull {
				f.broker.nodeCaps["node-a"] -= consumer.Weight
			}
			if row.isRunFull {
				f.broker.budgets[consumer.Budget] -= consumer.Weight
			}
			// An ordinary proposal of the build task, of the same weight
			// and budget, in flight when the Result arrives.
			earlier := f.broker.noteClaimArrivalLocked(ChoreographyClaimProposal{Task: f.build.Task, Node: row.node})
			f.broker.mu.Unlock()
			defer f.broker.forgetClaimArrival(earlier)
			entry := f.continuationEntry(t)
			require.NoError(t, f.settle(t))
			receipt := f.answer(t, entry)
			assert.Equal(t, row.isAdmitted, receipt.Accepted, "%+v", receipt)
			if row.isAdmitted {
				return
			}
			assert.True(t, receipt.Refused)
			assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task))
		})
	}
}

// TestContinuationOfATaskWithAVirtualPredecessorIsRefused: the build's
// settlement releases the consumer's last edge, but the consumer also waits
// on a virtual task, which has no terminal a reader could derive the inputs
// digest from. The binding resolution names a result for every predecessor,
// so only that rule refuses: the continuation naming the consumer is refused
// and no claim of the consumer is written.
func TestContinuationOfATaskWithAVirtualPredecessorIsRefused(t *testing.T) {
	f := newSettlementTransactionFixtureOf(t, []ChoreographyTaskSpec{{Task: "core:build", Package: "core"},
		{Task: "consumer:build", Package: "consumer",
			Predecessors: []string{"core:build", "gate"}, NeedsPreparedInput: true},
		{Task: "gate", Virtual: true}})
	f.broker.mu.Lock()
	gate := f.broker.tasks["gate"]
	require.True(t, gate.terminal)
	f.predecessors.Store(append(slices.Clone(f.predecessors.Load().([]string)),
		choreographyPredecessorIdentity(gate.resultOutputOID, gate.tip)))
	f.broker.mu.Unlock()
	entry := f.continuationEntry(t)
	require.NoError(t, f.settle(t))
	f.broker.mu.Lock()
	require.Zero(t, f.broker.tasks[f.consumer.Task].remaining, "the settlement makes the consumer ready")
	f.broker.mu.Unlock()
	receipt := f.answer(t, entry)
	assert.True(t, receipt.Refused, "%+v", receipt)
	assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task))
	for _, event := range f.persist.events {
		assert.Empty(t, event.SettlementLedgerOID, "no claim names a settlement transaction")
	}
}

// TestContinuationIsRefusedForATaskNoOrdinaryProposalOfTheNodeCouldClaim: the
// first node refuses a continuation of a task whose input identity is the
// pinned snapshot set (its proposal must bind the node's own derivation,
// which a continuation leaves unbound), one decided before execution started,
// and one of a task offered to another node, and writes no claim for any.
func TestContinuationIsRefusedForATaskNoOrdinaryProposalOfTheNodeCouldClaim(t *testing.T) {
	for _, row := range []struct {
		name   string
		change func(*FirstNodeBroker, *indexedChoreographyTask)
	}{
		{name: "pinned input identity", change: func(_ *FirstNodeBroker, target *indexedChoreographyTask) {
			target.spec.InputIdentity = ChoreographyInputIdentityPinned
		}},
		{name: "before execution starts", change: func(broker *FirstNodeBroker, _ *indexedChoreographyTask) {
			broker.executionStarted = false
		}},
		{name: "offered to another node", change: func(_ *FirstNodeBroker, target *indexedChoreographyTask) {
			target.offeredNode = "node-b"
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			f := newSettlementTransactionFixture(t)
			entry := f.continuationEntry(t)
			f.broker.mu.Lock()
			row.change(f.broker, f.broker.tasks[f.consumer.Task])
			f.broker.mu.Unlock()
			require.NoError(t, f.settle(t))
			receipt := f.answer(t, entry)
			assert.True(t, receipt.Refused, "%+v", receipt)
			assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task))
		})
	}
}

// TestContinuationCapacityIsReadAtTheSecondTransaction: a claim decided
// between the two transactions takes the slot the terminal freed; the
// continuation is then refused as over capacity.
func TestContinuationCapacityIsReadAtTheSecondTransaction(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	entry := f.continuationEntry(t)
	f.broker.mu.Lock()
	f.broker.nodeUsed["node-a"] = f.broker.nodeCaps["node-a"]
	f.broker.mu.Unlock()
	require.NoError(t, f.settle(t))
	receipt := f.answer(t, entry)
	// Judged over capacity at T2's tip; the refusal is then fenced by T2's
	// preparation, a dependency of the task, so its signed reason is stale.
	require.True(t, receipt.Refused, "%+v", receipt)
	assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task))
}

// TestContinuationBoundOffTheLedgerIsStale: the stale test applies to a
// continuation as to any proposal.
func TestContinuationBoundOffTheLedgerIsStale(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	entry := f.continuationEntry(t)
	f.broker.mu.Lock()
	entry.proposal.ExpectedLedgerOID = f.persist.opts.BootstrapOID
	f.broker.mu.Unlock()
	require.NoError(t, f.settle(t))
	receipt := f.answer(t, entry)
	assert.True(t, receipt.Refused)
	assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task))
}

// TestContinuationHoldExpiryRefusalIsNeverGrantedLater: when the hold ends
// before T2, a ledger refusal event binds the continuation before the
// answer; the same continuation submitted again is answered by it, and the
// T2 that follows carries no claim.
func TestContinuationHoldExpiryRefusalIsNeverGrantedLater(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	entry := f.continuationEntry(t)
	receipt := f.answer(t, entry)
	require.True(t, receipt.Refused, "%+v", receipt)
	refusals := f.eventsOf(ChoreographyClaimRefused, f.consumer.Task)
	require.Len(t, refusals, 1, "the refusal is durable before the answer")
	assert.Equal(t, entry.digest, refusals[0].ProposalDigest)

	again := f.broker.registerContinuation(t.Context(), nodeAResultOf(f.build.Task), entry.proposal, entry.digest)
	require.NoError(t, f.settle(t))
	f.answer(t, again)
	assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task), "no later T2 carries the claim")
}

// TestContinuationRefusalOutlivesANodeThatDisconnectedDuringTheHold: the
// node's request ends while the first node holds its answer. The refusal
// is still made durable, so the package settlement transaction that follows
// does not admit a continuation whose node never got an answer.
func TestContinuationRefusalOutlivesANodeThatDisconnectedDuringTheHold(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	entry := f.continuationEntry(t)
	disconnected, disconnect := context.WithCancel(t.Context())
	disconnect()
	answer := f.broker.awaitContinuation(disconnected, entry)
	require.False(t, answer.IsUnsettled, "the refusal is durable although the request ended")
	require.True(t, answer.Receipt.Refused, "%+v", answer.Receipt)
	refusals := f.eventsOf(ChoreographyClaimRefused, f.consumer.Task)
	require.Len(t, refusals, 1)
	assert.Equal(t, entry.digest, refusals[0].ProposalDigest)
	require.NoError(t, f.settle(t))
	assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task),
		"the settlement does not admit the continuation of a node that got no answer")
}

// TestContinuationAndOrdinaryProposalCannotPassForEachOther: an ordinary
// proposal must bind its input identity, a continuation must not, and a
// continuation document is never decided as an ordinary proposal.
func TestContinuationAndOrdinaryProposalCannotPassForEachOther(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	continuation := f.continuationProposal(t)
	unbound := continuation
	unbound.Continuation = false
	assert.Error(t, unbound.validate(), "an ordinary proposal with unbound identity")
	bound := continuation
	bound.InputsDigest = continuation.boundInputsDigest
	assert.Error(t, bound.validate(), "a continuation that binds its own identity")
	_, err := f.broker.AcceptClaim(t.Context(), continuation)
	assert.Error(t, err, "a continuation replayed as an ordinary proposal")
	assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task))
	assert.Empty(t, f.eventsOf(ChoreographyClaimRefused, f.consumer.Task))
}

// TestNamedClaimInputIdentityIsDerivedByTheReader: a reader accepts a claim
// that names its transaction only with the inputs digest it derives from the
// predecessors' terminals, and only when its document is a continuation.
func TestNamedClaimInputIdentityIsDerivedByTheReader(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	entry := f.continuationEntry(t)
	require.NoError(t, f.settle(t))
	require.True(t, f.answer(t, entry).Accepted)
	event := f.lastEvents(1)[0]
	claim := entry.proposal
	f.persist.mu.Lock()
	defer f.persist.mu.Unlock()
	assert.True(t, f.persist.isReplayedClaimInputIdentityValidLocked(claim, event))
	forged := event
	forged.InputsDigest = f.consumer.InputsDigest + "0"
	assert.False(t, f.persist.isReplayedClaimInputIdentityValidLocked(claim, forged), "a forged bound identity")
	unnamed := event
	unnamed.SettlementLedgerOID = ""
	assert.False(t, f.persist.isReplayedClaimInputIdentityValidLocked(claim, unnamed), "a continuation that names no transaction")
	ordinary := claim
	ordinary.Continuation = false
	assert.False(t, f.persist.isReplayedClaimInputIdentityValidLocked(ordinary, event), "an ordinary document under a named claim")
}

// TestContinuationShareRule: where the settlement makes one task ready the
// continuation may name only it; where it makes several ready, only the task
// the first node's share assigns to the node.
func TestContinuationShareRule(t *testing.T) {
	executors := []string{"node-b", "node-c"}
	spec := func(name string) ChoreographyTaskSpec {
		return ChoreographyTaskSpec{Task: name, Weight: 1, EligibleNodes: executors}
	}
	broker := &FirstNodeBroker{members: map[string]ChoreographyRuntimeNode{
		"node-b": {Name: "node-b", Capacity: 1}, "node-c": {Name: "node-c", Capacity: 1}},
		nodeCaps: map[string]int{"node-b": 1, "node-c": 1}, nodeUsed: map[string]int{},
		tasks: map[string]*indexedChoreographyTask{
			"a": {spec: spec("a"), remaining: 1}, "b": {spec: spec("b"), remaining: 1},
			"c": {spec: spec("c"), remaining: 1}}}
	proposal := func(node, task string) ChoreographyClaimProposal {
		return ChoreographyClaimProposal{Node: node, Task: task}
	}
	assert.True(t, broker.isContinuationTaskSharedLocked(choreographyContinuationShareQuery{proposal: proposal("node-b", "a"), readied: []string{"a"}}))
	assert.False(t, broker.isContinuationTaskSharedLocked(choreographyContinuationShareQuery{proposal: proposal("node-b", "b"), readied: []string{"a"}}))
	readied := []string{"a", "b", "c"}
	shared := map[string]string{}
	for _, node := range executors {
		for _, task := range readied {
			if broker.isContinuationTaskSharedLocked(choreographyContinuationShareQuery{proposal: proposal(node, task), readied: readied}) {
				assert.Empty(t, shared[node], "one task per node")
				shared[node] = task
			}
		}
	}
	require.Len(t, shared, 2)
	assert.NotEqual(t, shared["node-b"], shared["node-c"], "an idle node's share is never taken")
}

// TestContinuationShareLeavesOutANodeHeldUpByALongTask: the first node
// takes the share at the tip as a node's frontier does. While node-b holds as
// much as its capacity and was admitted no claim since node-c's claim before
// the finished task's, node-c's share is the head; with a slot left on
// node-b, or a claim of node-b after that one, it is the middle. A draining
// node never counts, a node with no signed membership always does, and the
// node continuing counts itself although the tip still charges it.
func TestContinuationShareLeavesOutANodeHeldUpByALongTask(t *testing.T) {
	executors := []string{"node-b", "node-c"}
	spec := func(name string) ChoreographyTaskSpec {
		return ChoreographyTaskSpec{Task: name, Weight: 1, EligibleNodes: executors}
	}
	newBroker := func(capacityOfB, usedOfB, lastClaimOfB int) *FirstNodeBroker {
		return &FirstNodeBroker{members: map[string]ChoreographyRuntimeNode{
			"node-b": {Name: "node-b", Capacity: capacityOfB}, "node-c": {Name: "node-c", Capacity: 1}},
			nodeCaps: map[string]int{"node-b": capacityOfB, "node-c": 1},
			nodeUsed: map[string]int{"node-b": usedOfB, "node-c": 1}, draining: map[string]bool{},
			shareLastClaim: map[string]uint64{"node-b": uint64(lastClaimOfB), "node-c": 3},
			tasks: map[string]*indexedChoreographyTask{"a": {spec: spec("a")}, "b": {spec: spec("b")},
				"c": {spec: spec("c")}}}
	}
	const since = 2
	share := func(broker *FirstNodeBroker) string {
		for _, task := range []string{"a", "b", "c"} {
			if broker.isContinuationTaskSharedLocked(choreographyContinuationShareQuery{
				proposal: ChoreographyClaimProposal{Node: "node-c", Task: task}, since: since}) {
				return task
			}
		}
		return ""
	}
	assert.Equal(t, "b", share(newBroker(1, 0, 1)), "node-b has room: node-c takes the middle")
	assert.Equal(t, "a", share(newBroker(1, 1, 1)), "node-b is held up: node-c takes the head")
	assert.Equal(t, "b", share(newBroker(2, 1, 1)), "node-b has a slot left")
	assert.Equal(t, "b", share(newBroker(1, 1, 3)), "node-b was admitted a claim after node-c's previous one")
	draining := newBroker(1, 0, 3)
	draining.draining["node-b"] = true
	assert.Equal(t, "a", share(draining), "a draining node takes no share")
	unknown := newBroker(1, 1, 1)
	delete(unknown.members, "node-b")
	assert.Equal(t, "b", share(unknown), "a node with no signed membership counts")

	// The claims as the first node admits them, in ledger order: the
	// finished task r counts from node-c's claim before it.
	admitted := func(order ...[2]string) string {
		broker := newBroker(1, 1, 0)
		broker.shareLastClaim = nil
		for _, claim := range order {
			broker.tasks[claim[0]] = &indexedChoreographyTask{spec: spec(claim[0]), claim: claim[0]}
			broker.noteShareClaimLocked(broker.tasks[claim[0]], claim[1])
		}
		for _, task := range []string{"a", "b", "c"} {
			if broker.isContinuationTaskSharedLocked(choreographyContinuationShareQuery{
				proposal: ChoreographyClaimProposal{Node: "node-c", Task: task},
				since:    broker.tasks["r"].sharePreviousClaim}) {
				return task
			}
		}
		return ""
	}
	assert.Equal(t, "a", admitted([2]string{"q", "node-b"}, [2]string{"p", "node-c"}, [2]string{"r", "node-c"}),
		"node-b's claim precedes node-c's claim before r")
	assert.Equal(t, "b", admitted([2]string{"p", "node-c"}, [2]string{"q", "node-b"}, [2]string{"r", "node-c"}),
		"node-b's claim follows node-c's claim before r")
}

// TestContinuationShareRuleCountsOnlyClaimableTasks: a release build's
// settlement readies its package's next stage, which the first node runs,
// and may ready a virtual task: neither counts as the one task made ready,
// so the node's share is admitted. Where one claimable task is made ready,
// the node may name it or its share, which a node whose feed lags names;
// any other task is refused, and no node takes another node's share.
func TestContinuationShareRuleCountsOnlyClaimableTasks(t *testing.T) {
	executors := []string{"node-b", "node-c"}
	spec := func(name string) ChoreographyTaskSpec {
		return ChoreographyTaskSpec{Task: name, Weight: 1, EligibleNodes: executors}
	}
	stage := spec("lib:publish")
	stage.ExecutorOwned, stage.EligibleNodes = true, nil
	gate := spec("gate:run")
	gate.Virtual = true
	broker := &FirstNodeBroker{members: map[string]ChoreographyRuntimeNode{
		"node-b": {Name: "node-b", Capacity: 1}, "node-c": {Name: "node-c", Capacity: 1}},
		nodeCaps: map[string]int{"node-b": 1, "node-c": 1}, nodeUsed: map[string]int{},
		tasks: map[string]*indexedChoreographyTask{
			"lib:publish": {spec: stage, remaining: 1}, "gate:run": {spec: gate, remaining: 1},
			"x": {spec: spec("x"), remaining: 1}, "y": {spec: spec("y")}, "z": {spec: spec("z")}}}
	finished := &indexedChoreographyTask{children: []string{"lib:publish", "gate:run"}}
	require.Empty(t, broker.settlementReadiedLocked(finished), "executor-owned and virtual tasks do not count")
	finished.children = append(finished.children, "x")
	readied := broker.settlementReadiedLocked(finished)
	require.Equal(t, []string{"x"}, readied)
	proposal := func(node, task string) ChoreographyClaimProposal {
		return ChoreographyClaimProposal{Node: node, Task: task}
	}
	shared := map[string]string{}
	carriedShare := false
	for _, node := range executors {
		var accepted []string
		for _, task := range []string{"x", "y", "z"} {
			if broker.isContinuationTaskSharedLocked(choreographyContinuationShareQuery{proposal: proposal(node, task), readied: readied}) {
				accepted = append(accepted, task)
			}
		}
		assert.Contains(t, accepted, "x", "the one claimable task made ready")
		assert.LessOrEqual(t, len(accepted), 2, "that task or the node's share: %v", accepted)
		carriedShare = carriedShare || len(accepted) == 2
		for _, task := range []string{"y", "z"} {
			if broker.isContinuationTaskSharedLocked(choreographyContinuationShareQuery{proposal: proposal(node, task)}) {
				assert.Empty(t, shared[node], "with nothing claimable made ready, one share per node")
				shared[node] = task
			}
		}
	}
	assert.True(t, carriedShare, "a node whose share is not the readied task may name its share")
	require.Len(t, shared, 2)
	assert.NotEqual(t, shared["node-b"], shared["node-c"], "an idle node's share is never taken")
}

// TestContinuationIsAnsweredOnlyOnceItsTransactionIsDurable: while T2's
// push has an unknown outcome the continuation is answered unsettled, never
// granted or refused; the retry pushes the same transaction, and the same
// continuation is then granted from the claim that names it.
func TestContinuationIsAnsweredOnlyOnceItsTransactionIsDurable(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	entry := f.continuationEntry(t)
	original := f.remote.load()
	f.remote.use(&choreographyAtomicUnknownTransport{transportx: original, always: true})
	require.ErrorIs(t, f.settle(t), errChoreographyAtomicUnresolved)
	answer := f.broker.awaitContinuation(t.Context(), entry)
	require.True(t, answer.IsUnsettled, "%+v", answer)

	f.remote.use(original)
	require.NoError(t, f.settle(t))
	receipt := f.answer(t, entry)
	require.True(t, receipt.Accepted, "%+v", receipt)
	assert.Len(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task), 1)
	assert.Empty(t, f.eventsOf(ChoreographyClaimRefused, f.consumer.Task))
}

// continuationRuleTestEpochOID is a membership epoch other than the one the
// first node admitted node-a under.
const continuationRuleTestEpochOID = "0000000000000000000000000000000000000001"

// TestContinuationIsRefusedByTheOrdinaryClaimRule: a continuation is admitted
// at T2's tip only as an ordinary proposal of its node would be. Where its
// node is no longer eligible for the task, is draining, proposes under
// another membership epoch, where the run budget is full at the tip with no
// competing proposal, or where the run is stopping or sealed, the first node
// refuses it and T2 carries no claim of the task. A stopping or sealed run
// also writes no preparation in T2, so the continuation lacks its input as
// well: those rows hold however the first node refuses it.
func TestContinuationIsRefusedByTheOrdinaryClaimRule(t *testing.T) {
	for _, row := range []struct {
		name   string
		change func(*FirstNodeBroker, *indexedChoreographyTask)
	}{
		{name: "node ineligible", change: func(_ *FirstNodeBroker, target *indexedChoreographyTask) {
			target.spec.Placement = PlacementWorker
		}},
		{name: "node draining", change: func(broker *FirstNodeBroker, _ *indexedChoreographyTask) {
			broker.draining["node-a"] = true
		}},
		{name: "membership epoch differs", change: func(broker *FirstNodeBroker, _ *indexedChoreographyTask) {
			broker.memberEpoch["node-a"] = continuationRuleTestEpochOID
		}},
		{name: "run budget full", change: func(broker *FirstNodeBroker, target *indexedChoreographyTask) {
			broker.used[target.spec.Budget] = broker.budgets[target.spec.Budget]
		}},
		{name: "run stopping", change: func(broker *FirstNodeBroker, _ *indexedChoreographyTask) {
			broker.stopping = true
		}},
		{name: "run sealed", change: func(broker *FirstNodeBroker, _ *indexedChoreographyTask) {
			broker.sealed = true
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			f := newSettlementTransactionFixture(t)
			entry := f.continuationEntry(t)
			f.changeWhileTheSettlementIsPrepared(func() {
				row.change(f.broker, f.broker.tasks[f.consumer.Task])
			})
			require.NoError(t, f.settle(t))
			receipt := f.answer(t, entry)
			assert.True(t, receipt.Refused, "%+v", receipt)
			assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task))
		})
	}
}

// changeWhileTheSettlementIsPrepared applies the change once, under the
// broker mutex, while the first node resolves the bindings of the package
// settlement transaction it prepares: after the transaction took the
// continuation and before T2's tip judges it. Stopping or sealing the run
// earlier leaves the transaction without the continuation altogether.
func (f settlementTransactionFixture) changeWhileTheSettlementIsPrepared(change func()) {
	f.broker.mu.Lock()
	defer f.broker.mu.Unlock()
	resolve, once := f.broker.resolveBindings, sync.Once{}
	f.broker.resolveBindings = func(ctx context.Context, task, node string) (ChoreographyTaskBindings, error) {
		once.Do(func() {
			f.broker.mu.Lock()
			defer f.broker.mu.Unlock()
			change()
		})
		return resolve(ctx, task, node)
	}
}

// TestContinuationBindsItsSettlementsPreparationWithoutASecondCapture: the
// package settlement transaction prepares the continuation's task, so the
// continuation binds that preparation's resolved bindings; the checkout is
// captured once for both.
func TestContinuationBindsItsSettlementsPreparationWithoutASecondCapture(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	entry := f.continuationEntry(t)
	require.NoError(t, f.settle(t))
	receipt := f.answer(t, entry)
	require.True(t, receipt.Accepted, "%+v", receipt)
	assert.Equal(t, int32(1), f.captures.Load(), "one capture of the checkout for the preparation and its continuation")
}

// TestContinuationIsAdmittedWhereASecondCaptureWouldNameAnotherInput: a
// second capture of the checkout can name another prepared input than the
// one the transaction carries (a changed checkout, or a carrier written in
// another second). The continuation binds the transaction's preparation and
// is admitted.
func TestContinuationIsAdmittedWhereASecondCaptureWouldNameAnotherInput(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	f.broker.mu.Lock()
	resolve, calls := f.broker.resolveBindings, &sync.Map{}
	f.broker.resolveBindings = func(ctx context.Context, task, node string) (ChoreographyTaskBindings, error) {
		resolved, err := resolve(ctx, task, node)
		if _, isRepeated := calls.LoadOrStore(task, true); isRepeated {
			resolved.PreparedInputOID = f.build.ReservationOID
		}
		return resolved, err
	}
	f.broker.mu.Unlock()
	entry := f.continuationEntry(t)
	require.NoError(t, f.settle(t))
	receipt := f.answer(t, entry)
	require.True(t, receipt.Accepted, "%+v", receipt)
	events := f.lastEvents(2)
	require.Equal(t, ChoreographyFrameReady, events[0].Kind)
	require.Equal(t, ChoreographyClaimAccepted, events[1].Kind)
	assert.Equal(t, f.carrierOID, events[0].PreparedInputOID)
}

// TestContinuationIsRefusedWhereItsTaskWasPreparedWithAnotherInput: while
// the settlement captured the consumer's inputs, its task was prepared with
// another prepared input (as the preparer would sign one), so the
// transaction drops its own preparation and the continuation, which carries
// the settlement's capture, names an input that is not the task's signed
// one. The broker refuses it as not ready and writes no claim.
func TestContinuationIsRefusedWhereItsTaskWasPreparedWithAnotherInput(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	f.stopPreparation()
	f.broker.mu.Lock()
	resolve, calls := f.broker.resolveBindings, &sync.Map{}
	f.broker.resolveBindings = func(ctx context.Context, task, node string) (ChoreographyTaskBindings, error) {
		resolved, err := resolve(ctx, task, node)
		if _, isRepeated := calls.LoadOrStore(task, true); !isRepeated && task == f.consumer.Task {
			f.broker.mu.Lock()
			consumer := f.broker.tasks[task]
			consumer.frameReady, consumer.preparedInputOID = choreographyBrokerTaskFrameReady, f.build.ReservationOID
			f.broker.mu.Unlock()
		}
		return resolved, err
	}
	f.broker.mu.Unlock()
	entry := f.continuationEntry(t)
	require.NoError(t, f.settle(t))
	receipt := f.answer(t, entry)
	require.True(t, receipt.Refused, "%+v", receipt)
	assert.Equal(t, ChoreographyRefusalNotReady, receipt.RefusalReason)
	assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task))
	assert.Empty(t, f.eventsOf(ChoreographyFrameReady, f.consumer.Task),
		"the transaction drops its preparation of a task prepared meanwhile")
}
