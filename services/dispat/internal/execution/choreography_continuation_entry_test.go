// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

// continuationEntryOtherNode is a member that did not run the build.
const continuationEntryOtherNode = "node-b"

// continuationEntryUnknownTask is a task the fixture's run does not have.
const continuationEntryUnknownTask = "absent:build"

// nodeAResultOf names node-a's first-attempt Result of the task, the Result
// the fixtures accept, as a continuation's registration names it.
func nodeAResultOf(task string) choreographyContinuationResult {
	return choreographyContinuationResult{task: task, node: "node-a", attempt: 1}
}

// heldContinuation is node-a's continuation for the consumer as the node
// sends it with the build's Result: its input identity unbound.
func (f settlementTransactionFixture) heldContinuation(t *testing.T) ChoreographyClaimProposal {
	t.Helper()
	proposal := f.continuationProposal(t)
	proposal.boundInputsDigest, proposal.resolvedBindings = "", nil
	return proposal
}

// finishedTaskContinuation is node-a's continuation, valid in every other
// respect, that names the build whose Result it accompanies.
func (f settlementTransactionFixture) finishedTaskContinuation(t *testing.T) ChoreographyClaimProposal {
	t.Helper()
	proposal := ChoreographyClaimProposal{ChoreographyRunBinding: f.binding, Task: f.build.Task,
		Attempt: 1, Node: "node-a", Branch: f.build.Branch, ExpectedOID: f.build.ReservationOID,
		PickupID: NewChoreographyPickupID(), ProposalID: "finished-continuation", Continuation: true}
	completeChoreographyFixtureClaim(t, f.persist, &proposal)
	proposal.Bindings, proposal.BindingsDigest, proposal.resolvedBindings = ChoreographyTaskBindings{}, "", nil
	require.NoError(t, proposal.validate())
	return proposal
}

// heldPayload opens the build's held Result payload from its start.
func (f settlementTransactionFixture) heldPayload(t *testing.T) *os.File {
	t.Helper()
	payload, err := os.Open(f.heldPack.Name())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, payload.Close()) })
	return payload
}

// submitHeldResult submits the build's Result with a continuation through the
// first node's entry, as its return handler does; every call reads the same
// payload from its start, as a resubmission does.
func (f settlementTransactionFixture) submitHeldResult(t *testing.T,
	continuation ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationAnswer) {
	t.Helper()
	receipt, answer, err := f.broker.AcceptResultWithContinuation(t.Context(), f.heldResult, f.heldPayload(t),
		continuation)
	require.NoError(t, err, "a continuation never costs its Result")
	require.True(t, receipt.Accepted, "%+v", receipt)
	return receipt, answer
}

func (f settlementTransactionFixture) eventCount() int {
	f.persist.mu.Lock()
	defer f.persist.mu.Unlock()
	return len(f.persist.events)
}

// requireContinuationRefused asserts an answer the node settles its
// continuation by: a refusal receipt of exactly that proposal.
func requireContinuationRefused(t *testing.T, continuation ChoreographyClaimProposal,
	answer ChoreographyContinuationAnswer) {
	t.Helper()
	require.False(t, answer.IsUnsettled)
	require.False(t, answer.IsUndecided)
	query, err := FormatClaimReceiptQuery(continuation)
	require.NoError(t, err)
	require.True(t, answer.Receipt.Refused, "%+v", answer.Receipt)
	require.True(t, isContinuationReceiptOf(answer.Receipt, continuation, query), "%+v", answer.Receipt)
}

// TestContinuationEntryAcceptsTheResultAndDeclinesAnInvalidContinuation: a
// continuation that is not a valid continuation of its Result (another
// node's, one naming the finished task itself, one that binds its inputs,
// one naming a task the run does not have) never costs the Result: the first node accepts the Result as if no
// continuation came and writes no claim. The finished task's own
// continuation is refused durably, and a resubmission gets the same refusal
// with nothing written again; the others bind nothing and are answered as by
// a first node that does not decide continuations.
func TestContinuationEntryAcceptsTheResultAndDeclinesAnInvalidContinuation(t *testing.T) {
	for _, row := range []struct {
		name         string
		continuation func(settlementTransactionFixture, *testing.T) ChoreographyClaimProposal
		isRefused    bool
	}{
		{name: "another node", continuation: func(f settlementTransactionFixture, t *testing.T) ChoreographyClaimProposal {
			proposal := f.heldContinuation(t)
			proposal.Node = continuationEntryOtherNode
			return proposal
		}},
		{name: "the finished task", isRefused: true,
			continuation: settlementTransactionFixture.finishedTaskContinuation},
		{name: "binds its inputs", continuation: func(f settlementTransactionFixture, t *testing.T) ChoreographyClaimProposal {
			proposal := f.heldContinuation(t)
			proposal.InputsDigest = continuationReaderForgedInputsDigest
			return proposal
		}},
		{name: "a task the run does not have", continuation: func(f settlementTransactionFixture, t *testing.T) ChoreographyClaimProposal {
			proposal := f.heldContinuation(t)
			proposal.Task = continuationEntryUnknownTask
			proposal.LeaseIntentID = nodeSlotLeaseID(NodeSlotIntent{Run: proposal.Run, Task: proposal.Task,
				Attempt: proposal.Attempt, PickupID: proposal.PickupID})
			require.NoError(t, proposal.validate())
			return proposal
		}},
	} {
		t.Run(row.name, func(t *testing.T) {
			f := newSettlementTransactionFixtureWith(t, []ChoreographyTaskSpec{{Task: "core:build", Package: "core"},
				{Task: "consumer:build", Package: "consumer", Predecessors: []string{"core:build"},
					NeedsPreparedInput: true}}, settlementResultHeld)
			continuation := row.continuation(f, t)
			claims := len(f.eventsOf(ChoreographyClaimAccepted, continuation.Task))
			receipt, answer := f.submitHeldResult(t, continuation)
			f.broker.mu.Lock()
			build := f.broker.tasks[f.build.Task]
			isTerminal, isPending := build.terminal, build.pendingPackageSettlement
			f.broker.mu.Unlock()
			assert.True(t, isTerminal, "the Result is accepted and decided as without a continuation")
			assert.True(t, isPending)
			assert.Len(t, f.eventsOf(ChoreographyClaimAccepted, continuation.Task), claims, "no claim is written")
			assert.Len(t, f.eventsOf(ChoreographyResultAccepted, f.build.Task), 1)
			if !row.isRefused {
				assert.True(t, answer.IsUndecided, "%+v", answer)
				assert.Empty(t, f.eventsOf(ChoreographyClaimRefused, continuation.Task), "nothing binds it")
				return
			}
			requireContinuationRefused(t, continuation, answer)
			// The Result's acceptance and terminal, written before the
			// refusal, name the finished task after the continuation's
			// bound position: the refusal is signed stale, derived from the
			// ledger, and no refusal event is written.
			assert.Equal(t, ChoreographyRefusalStale, answer.Receipt.RefusalReason)
			assert.Empty(t, f.eventsOf(ChoreographyClaimRefused, continuation.Task), "the refusal is derived")
			written := f.eventCount()
			again, repeated := f.submitHeldResult(t, continuation)
			assert.Equal(t, receipt, again, "the resubmission gets the same Result receipt")
			assert.Equal(t, answer, repeated, "and the same refusal")
			assert.Equal(t, written, f.eventCount(), "nothing is written twice")
		})
	}
}

// settlementEntryTasks is the build and its consumer of the settlement
// fixture, the build's Result held for the entry.
func newSettlementEntryFixture(t *testing.T, buildPackage string) settlementTransactionFixture {
	t.Helper()
	return newSettlementTransactionFixtureWith(t, []ChoreographyTaskSpec{{Task: "core:build", Package: buildPackage},
		{Task: "consumer:build", Package: "consumer", Predecessors: []string{"core:build"},
			NeedsPreparedInput: true}}, settlementResultHeld)
}

// TestContinuationEntryRefusesWhereNoPackageSettlementFollows: the build's
// terminal decides everything about it (the task has no package), so no
// package settlement transaction follows to carry a claim. The first node
// accepts the Result and refuses the continuation through the ledger; no
// claim is written, and the refusal answers the node.
func TestContinuationEntryRefusesWhereNoPackageSettlementFollows(t *testing.T) {
	f := newSettlementEntryFixture(t, "")
	continuation := f.heldContinuation(t)
	_, answer := f.submitHeldResult(t, continuation)
	f.broker.mu.Lock()
	build := f.broker.tasks[f.build.Task]
	isTerminal, isPending := build.terminal, build.pendingPackageSettlement
	f.broker.mu.Unlock()
	require.True(t, isTerminal)
	require.False(t, isPending, "no package settlement follows this terminal")
	requireContinuationRefused(t, continuation, answer)
	assert.Equal(t, ChoreographyRefusalNotReady, answer.Receipt.RefusalReason)
	assert.Len(t, f.eventsOf(ChoreographyClaimRefused, f.consumer.Task), 1, "the refusal is written")
	assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task))
	assert.Empty(t, f.eventsOf(ChoreographyTaskPackageSettled, f.build.Task))
}

// TestContinuationEntryRefusesASecondContinuationForTheSameResult: while one
// continuation of the Result waits for its package settlement transaction,
// a different one submitted with the same Result is refused as busy at once,
// through the ledger; the transaction carries only the first one's claim.
func TestContinuationEntryRefusesASecondContinuationForTheSameResult(t *testing.T) {
	f := newSettlementEntryFixture(t, "core")
	first := f.heldContinuation(t)
	query, err := FormatClaimReceiptQuery(first)
	require.NoError(t, err)
	// The first submission's registration, as the entry makes it; its
	// Result is accepted below by the second submission.
	entry := f.broker.registerContinuation(t.Context(), nodeAResultOf(f.build.Task), first, query.ProposalDigest)
	second := first
	second.PickupID, second.ProposalID = NewChoreographyPickupID(), "second-continuation"
	completeChoreographyFixtureClaim(t, f.persist, &second)
	second.Bindings, second.BindingsDigest, second.resolvedBindings = ChoreographyTaskBindings{}, "", nil
	second.ExpectedLedgerOID = first.ExpectedLedgerOID
	_, answer := f.submitHeldResult(t, second)
	requireContinuationRefused(t, second, answer)
	assert.Equal(t, ChoreographyRefusalBusy, answer.Receipt.RefusalReason)

	f.noteBuildTerminal()
	f.awaitPreparation(t)
	require.NoError(t, f.settle(t))
	granted := f.answer(t, entry)
	require.True(t, granted.Accepted, "%+v", granted)
	claims := f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task)
	require.Len(t, claims, 1, "the transaction carries one claim")
	assert.Equal(t, first.ProposalID, claims[0].ProposalID)
}

// TestContinuationEntryAnswersAResubmissionFromTheLedger: a node whose
// answer was lost submits the same Result and continuation again. The first
// node looks the continuation's receipt up first and answers the same Result
// receipt and the same claim or refusal receipt, writing nothing again.
func TestContinuationEntryAnswersAResubmissionFromTheLedger(t *testing.T) {
	for _, row := range []struct {
		name      string
		isGranted bool
	}{{name: "granted", isGranted: true}, {name: "refused at the hold's end"}} {
		t.Run(row.name, func(t *testing.T) {
			f := newSettlementEntryFixture(t, "core")
			continuation := f.heldContinuation(t)
			var receipt ChoreographyReceipt
			var answer ChoreographyContinuationAnswer
			if row.isGranted {
				// The first submission, by the steps the entry takes, with
				// its package settlement written before the hold ends.
				query, err := FormatClaimReceiptQuery(continuation)
				require.NoError(t, err)
				entry := f.broker.registerContinuation(t.Context(), nodeAResultOf(f.build.Task), continuation, query.ProposalDigest)
				payload, err := os.Open(f.heldPack.Name())
				require.NoError(t, err)
				receipt, err = f.broker.AcceptResult(t.Context(), f.heldResult, payload)
				require.NoError(t, err)
				require.NoError(t, payload.Close())
				f.noteBuildTerminal()
				f.awaitPreparation(t)
				require.NoError(t, f.settle(t))
				answer = ChoreographyContinuationAnswer{Receipt: f.answer(t, entry)}
				require.True(t, answer.Receipt.Accepted, "%+v", answer.Receipt)
			} else {
				receipt, answer = f.submitHeldResult(t, continuation)
				requireContinuationRefused(t, continuation, answer)
			}
			written := f.eventCount()
			again, repeated := f.submitHeldResult(t, continuation)
			assert.Equal(t, receipt, again, "the same Result receipt")
			assert.Equal(t, answer, repeated, "the same continuation receipt")
			assert.Equal(t, written, f.eventCount(), "nothing is written twice")
			assert.Len(t, f.eventsOf(ChoreographyResultAccepted, f.build.Task), 1)
			assert.Len(t, f.eventsOf(ChoreographyTerminal, f.build.Task), 1)
		})
	}
}

// strangerContinuation is a continuation for the consumer that came with a
// Result the first node refuses (another member's, or a fenced earlier
// attempt's): valid for that Result, never for the build's accepted one.
func (f settlementTransactionFixture) strangerContinuation(t *testing.T) (ChoreographyResultProposal,
	ChoreographyClaimProposal, string) {
	t.Helper()
	result := f.heldResult
	result.Node, result.ProposalID = continuationEntryOtherNode, "stranger-result"
	proposal := f.heldContinuation(t)
	proposal.Node, proposal.ProposalID, proposal.PickupID = continuationEntryOtherNode, "stranger-continuation",
		NewChoreographyPickupID()
	proposal.LeaseIntentID = nodeSlotLeaseID(NodeSlotIntent{Run: proposal.Run, Task: proposal.Task,
		Attempt: proposal.Attempt, PickupID: proposal.PickupID})
	require.NoError(t, proposal.validate())
	query, err := FormatClaimReceiptQuery(proposal)
	require.NoError(t, err)
	return result, proposal, query.ProposalDigest
}

// isContinuationDecided answers whether the first node decided an entry.
func isContinuationDecided(entry *choreographyPendingContinuation) bool {
	select {
	case <-entry.done:
		return true
	default:
		return false
	}
}

// TestContinuationEntryIsNotHeldUpByARefusedResultsContinuation: a Result
// the first node will refuse registers its continuation before the Result is
// judged, as the entry does. The build's own continuation, registered in that
// window, is not refused because of it, and the stranger's continuation is
// dropped with its refused Result: the build's package settlement carries the
// build's continuation and writes nothing for the stranger's.
func TestContinuationEntryIsNotHeldUpByARefusedResultsContinuation(t *testing.T) {
	f := newSettlementEntryFixture(t, "core")
	stranger, strangerContinuation, strangerDigest := f.strangerContinuation(t)
	f.broker.registerContinuation(t.Context(), continuationResultOf(stranger), strangerContinuation, strangerDigest)
	continuation := f.heldContinuation(t)
	query, err := FormatClaimReceiptQuery(continuation)
	require.NoError(t, err)
	entry := f.broker.registerContinuation(t.Context(), nodeAResultOf(f.build.Task), continuation, query.ProposalDigest)
	require.False(t, isContinuationDecided(entry), "the build's continuation is not refused for the stranger's")
	_, err = f.broker.AcceptResult(t.Context(), f.heldResult, f.heldPayload(t))
	require.NoError(t, err)
	_, _, err = f.broker.AcceptResultWithContinuation(t.Context(), stranger, f.heldPayload(t), strangerContinuation)
	require.Error(t, err, "the stranger's Result is refused")

	f.noteBuildTerminal()
	f.awaitPreparation(t)
	require.NoError(t, f.settle(t))
	granted := f.answer(t, entry)
	require.True(t, granted.Accepted, "%+v", granted)
	claims := f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task)
	require.Len(t, claims, 1)
	assert.Equal(t, continuation.ProposalID, claims[0].ProposalID)
	assert.Empty(t, f.eventsOf(ChoreographyClaimRefused, f.consumer.Task), "nothing is written for the stranger's")
}

// TestContinuationEntryJudgesOnlyTheContinuationOfTheAcceptedResult: while a
// refused Result's continuation is still registered, the build's accepted
// Result (sent without one) is settled. Its package settlement transaction
// does not judge the stranger's continuation: it carries no claim and writes
// no refusal for it.
func TestContinuationEntryJudgesOnlyTheContinuationOfTheAcceptedResult(t *testing.T) {
	f := newSettlementEntryFixture(t, "core")
	stranger, strangerContinuation, strangerDigest := f.strangerContinuation(t)
	strangerEntry := f.broker.registerContinuation(t.Context(), continuationResultOf(stranger), strangerContinuation, strangerDigest)
	_, err := f.broker.AcceptResult(t.Context(), f.heldResult, f.heldPayload(t))
	require.NoError(t, err)
	f.noteBuildTerminal()
	f.awaitPreparation(t)
	require.NoError(t, f.settle(t))
	assert.False(t, isContinuationDecided(strangerEntry), "the build's settlement does not judge it")
	assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task))
	assert.Empty(t, f.eventsOf(ChoreographyClaimRefused, f.consumer.Task))
	assert.Len(t, f.eventsOf(ChoreographyTaskPackageSettled, f.build.Task), 1)
}

// TestFailedResultOfAGrantedContinuationIsAccepted: a node that finds the
// granted continuation's identity wrong runs nothing and reports the
// attempt as failed before its inputs, with the inputs digest of the
// assignment the claim wrote. The real first node accepts that Result as
// the answer to the continuation's claim, so the task's retry rule decides
// the attempt; it is not refused for its inputs digest, which would leave
// the node submitting until its report budget ends with the lease held.
func TestFailedResultOfAGrantedContinuationIsAccepted(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	entry := f.continuationEntry(t)
	require.NoError(t, f.settle(t))
	granted := f.answer(t, entry)
	require.True(t, granted.Accepted, "%+v", granted)
	claims := f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task)
	require.Len(t, claims, 1)
	claim := entry.proposal
	claim.InputsDigest = claims[0].InputsDigest
	result, pack := prepareChoreographyFixturePickupResult(t, f.fixture, choreographyFixturePickupResult{
		Claim: claim, Accepted: granted,
		Result: Result{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: f.consumer.Kind,
			Run: f.binding.Run, Generation: f.binding.Generation, PlanDigest: f.binding.PlanDigest,
			Task: f.consumer.Task, Attempt: claim.Attempt, Node: claim.Node, Branch: f.consumer.Branch},
			Assignment: granted.OID, Status: StatusFailed, FailedPart: release.PartInputs},
		ProposalID: "unstarted-continuation-result"})
	receipt, err := f.broker.AcceptResult(t.Context(), result, pack)
	require.NoError(t, err, "the failed Result answers the continuation's claim")
	require.True(t, receipt.Accepted, "%+v", receipt)
	assert.Len(t, f.eventsOf(ChoreographyResultAccepted, f.consumer.Task), 1)
}
