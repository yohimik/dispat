// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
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
	return f.broker.registerContinuation(t.Context(), f.build.Task, proposal, query.ProposalDigest)
}

func (f settlementTransactionFixture) answer(t *testing.T, entry *choreographyPendingContinuation) ChoreographyReceipt {
	t.Helper()
	answer := f.broker.awaitContinuation(t.Context(), f.build.Task, entry)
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
	earlier := f.broker.noteClaimArrivalLocked(f.consumer.Task)
	f.broker.mu.Unlock()
	defer f.broker.forgetClaimArrival(f.consumer.Task, earlier)
	entry := f.continuationEntry(t)
	require.NoError(t, f.settle(t))
	receipt := f.answer(t, entry)
	assert.True(t, receipt.Refused)
	assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task))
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

	again := f.broker.registerContinuation(t.Context(), f.build.Task, entry.proposal, entry.digest)
	require.NoError(t, f.settle(t))
	f.answer(t, again)
	assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task), "no later T2 carries the claim")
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
		tasks: map[string]*indexedChoreographyTask{
			"a": {spec: spec("a"), remaining: 1}, "b": {spec: spec("b"), remaining: 1},
			"c": {spec: spec("c"), remaining: 1}}}
	proposal := func(node, task string) ChoreographyClaimProposal {
		return ChoreographyClaimProposal{Node: node, Task: task}
	}
	assert.True(t, broker.isContinuationTaskSharedLocked(proposal("node-b", "a"), []string{"a"}, nil))
	assert.False(t, broker.isContinuationTaskSharedLocked(proposal("node-b", "b"), []string{"a"}, nil))
	readied := []string{"a", "b", "c"}
	shared := map[string]string{}
	for _, node := range executors {
		for _, task := range readied {
			if broker.isContinuationTaskSharedLocked(proposal(node, task), readied, nil) {
				assert.Empty(t, shared[node], "one task per node")
				shared[node] = task
			}
		}
	}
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
	original := f.fixture.mailbox.remote
	f.fixture.mailbox.remote = &choreographyAtomicUnknownTransport{transportx: original, always: true}
	require.ErrorIs(t, f.settle(t), errChoreographyAtomicUnresolved)
	answer := f.broker.awaitContinuation(t.Context(), f.build.Task, entry)
	require.True(t, answer.IsUnsettled, "%+v", answer)

	f.fixture.mailbox.remote = original
	require.NoError(t, f.settle(t))
	receipt := f.answer(t, entry)
	require.True(t, receipt.Accepted, "%+v", receipt)
	assert.Len(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task), 1)
	assert.Empty(t, f.eventsOf(ChoreographyClaimRefused, f.consumer.Task))
}
