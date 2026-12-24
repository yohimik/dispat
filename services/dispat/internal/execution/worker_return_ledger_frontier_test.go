// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// ledgerFrontierRun is the node's run of the settlement fixture with its
// frontier built from the signed ledger itself, up to event sequence cut
// (the whole ledger where cut is zero), as a node whose feed page ended
// there.
func ledgerFrontierRun(t *testing.T, f settlementTransactionFixture, proposal ChoreographyClaimProposal,
	cut uint64) (*Worker, *workerCompiledRun, *workerCompiledClaim) {
	t.Helper()
	worker, run, pending := continuationLedgerRun(t, f, proposal)
	frontier, err := NewChoreographyFrontier(ChoreographyFrontierOptions{Binding: f.binding, Node: proposal.Node,
		Tasks: f.persist.opts.Tasks})
	require.NoError(t, err)
	var policies []ChoreographyPackagePolicy
	for _, spec := range f.persist.opts.Tasks {
		if spec.Package != "" {
			policies = append(policies, ChoreographyPackagePolicy{Package: spec.Package, Mode: KindRun,
				OnError: packagePolicyContinueOnError})
		}
	}
	outcomes, err := NewChoreographyPackageOutcomeEvaluator(policies)
	require.NoError(t, err)
	require.NoError(t, frontier.AttachOutcomePolicy(outcomes))
	frontier.graphRootOID = f.persist.opts.GraphRootOID
	head, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err)
	if cut == 0 {
		cut = head.Sequence
	}
	page, err := f.persist.ReadEvents(t.Context(), ChoreographyEventCursor{}, int(cut))
	require.NoError(t, err)
	require.NoError(t, frontier.ApplyEventPage(page))
	run.frontier = frontier
	return worker, run, pending
}

func settleFromLedger(t *testing.T, worker *Worker, run *workerCompiledRun,
	pending *workerCompiledClaim) (workerContinuationOutcome, bool) {
	t.Helper()
	query, err := FormatClaimReceiptQuery(pending.proposal)
	require.NoError(t, err)
	outcome, isResolved, err := worker.settleContinuationByLedger(t.Context(), run, pending, query)
	require.NoError(t, err)
	return outcome, isResolved
}

// TestUnansweredContinuationIsGrantedByItsClaimOverASettledPackage: the
// node's feed shows the finished task's package settled, and the ledger
// holds the claim that names that settlement. The claim decides: granted,
// never released. It holds as well for a node whose feed page ended inside
// the package settlement transaction, after the settlement or after the
// preparation and before the claim, because the claim is looked up at a head
// at least as new: the preparation, a dependency that follows the bound
// position, never settles it as refused from such a page.
func TestUnansweredContinuationIsGrantedByItsClaimOverASettledPackage(t *testing.T) {
	for _, row := range []struct {
		name string
		// cutAfter is the transaction's event the node's page ends with;
		// negative reads the whole ledger.
		cutAfter int
	}{{name: "whole transaction read", cutAfter: -1}, {name: "page cut after the settlement"},
		{name: "page cut after the preparation", cutAfter: 1}} {
		t.Run(row.name, func(t *testing.T) {
			f := newSettlementTransactionFixture(t)
			proposal := f.continuationProposal(t)
			f.writeNamedClaimTransaction(t, proposal)
			events := f.lastEvents(3)
			require.Equal(t, ChoreographyTaskPackageSettled, events[0].Kind)
			require.Equal(t, ChoreographyFrameReady, events[1].Kind)
			cut := uint64(0)
			if row.cutAfter >= 0 {
				cut = events[row.cutAfter].Sequence
			}
			worker, run, pending := ledgerFrontierRun(t, f, proposal, cut)
			require.True(t, run.frontier.IsTaskPackageSettled(f.build.Task), "the feed shows the package settled")
			outcome, isResolved := settleFromLedger(t, worker, run, pending)
			require.True(t, isResolved)
			assert.True(t, outcome.reply.IsAnswered, "granted by its claim, not released")
			assert.True(t, outcome.reply.Receipt.Accepted)
			assert.False(t, outcome.reply.Receipt.Refused)
		})
	}
}

// TestAContinuationTheFirstNodeHoldsNoReceiptForIsGrantedByTheLedgerOnce: the
// first node answers that it holds no receipt, and the ledger holds the claim.
// The node logs the grant once, as one the first node answered, never that
// the first node did not answer.
func TestAContinuationTheFirstNodeHoldsNoReceiptForIsGrantedByTheLedgerOnce(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	proposal := f.continuationProposal(t)
	f.writeNamedClaimTransaction(t, proposal)
	worker, run, pending := ledgerFrontierRun(t, f, proposal, 0)
	logged := &lockedBuffer{}
	worker.Log = zerolog.New(logged).Level(zerolog.InfoLevel)
	run.channel = &workerReturnChannel{binding: f.binding, client: &fakeWorkerReturn{
		lookup: func(ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
			return ChoreographyReceipt{}, false, nil
		}}}
	query, err := FormatClaimReceiptQuery(pending.proposal)
	require.NoError(t, err)
	outcome, isResolved, err := worker.resolveUnknownContinuation(t.Context(), run, pending, query)
	require.NoError(t, err)
	require.True(t, isResolved)
	require.True(t, outcome.reply.IsAnswered, "granted by its claim")
	assert.Len(t, logged.lines(t, continuationClaimedByLedgerMessage), 1)
	assert.Empty(t, logged.lines(t, workerLedgerContinuationMessage), "the first node answered")
}

// TestUnansweredContinuationIsRefusedWhereTheLedgerShowsItCannotBeAdmitted:
// the package settlement transaction was written without the claim, and
// its preparation of the continuation's task follows the continuation's
// bound position. Read at the ledger's head, that dependency shows that the
// claim can no longer be admitted: the node settles the continuation as
// refused, stale, a refusal derived from the ledger with no event written.
func TestUnansweredContinuationIsRefusedWhereTheLedgerShowsItCannotBeAdmitted(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	proposal := f.continuationProposal(t)
	require.NoError(t, f.settle(t))
	events := f.lastEvents(2)
	require.Equal(t, ChoreographyTaskPackageSettled, events[0].Kind)
	require.Equal(t, ChoreographyFrameReady, events[1].Kind)
	worker, run, pending := ledgerFrontierRun(t, f, proposal, 0)
	outcome, isResolved := settleFromLedger(t, worker, run, pending)
	require.True(t, isResolved)
	require.True(t, outcome.reply.IsAnswered, "refused, not released")
	assert.True(t, outcome.reply.Receipt.Refused)
	assert.Equal(t, ChoreographyRefusalStale, outcome.reply.Receipt.RefusalReason)
	assert.Empty(t, f.eventsOf(ChoreographyClaimRefused, f.consumer.Task), "the refusal is derived")
	assert.Empty(t, f.eventsOf(ChoreographyClaimAccepted, f.consumer.Task))
}

// TestUnansweredContinuationIsReleasedWhereTheTerminalShowsNoSettlementFollows:
// the finished task has no package, so its terminal event itself shows that
// no package settlement transaction follows. A node that reads that terminal
// from the signed ledger releases its continuation; one whose feed stopped
// before the terminal keeps it.
func TestUnansweredContinuationIsReleasedWhereTheTerminalShowsNoSettlementFollows(t *testing.T) {
	// The consumer needs no prepared input, so nothing after the terminal
	// moves its claim binding: only the terminal can settle the question.
	f := newSettlementTransactionFixtureWith(t, []ChoreographyTaskSpec{{Task: "core:build"},
		{Task: "consumer:build", Package: "consumer", Predecessors: []string{"core:build"}}}, settlementResultHeld)
	continuation := f.heldContinuation(t)
	payload := f.heldPayload(t)
	_, err := f.broker.AcceptResult(t.Context(), f.heldResult, payload)
	require.NoError(t, err)
	terminals := f.eventsOf(ChoreographyTerminal, f.build.Task)
	require.Len(t, terminals, 1)

	worker, run, pending := ledgerFrontierRun(t, f, continuation, terminals[0].Sequence-1)
	require.False(t, run.frontier.IsTaskPackageSettled(f.build.Task))
	_, isResolved := settleFromLedger(t, worker, run, pending)
	assert.False(t, isResolved, "before the terminal the intent stays held")

	worker, run, pending = ledgerFrontierRun(t, f, continuation, terminals[0].Sequence)
	require.True(t, run.frontier.IsTaskPackageSettled(f.build.Task), "the terminal shows that none follows")
	outcome, isResolved := settleFromLedger(t, worker, run, pending)
	require.True(t, isResolved)
	assert.False(t, outcome.reply.IsAnswered, "released")
	assert.Equal(t, terminals[0].LedgerOID, outcome.evidenceOID)
}

// notFoundLookup is a first node that answers every receipt query with an
// unsigned "not found".
func notFoundLookup(run *workerCompiledRun) {
	run.channel = &workerReturnChannel{client: &fakeWorkerReturn{
		lookup: func(ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
			return ChoreographyReceipt{}, false, nil
		}}}
}

// TestAnUnsignedNotFoundDoesNotReleaseAContinuationTheLedgerClaimed: once
// the feed shows the finished task's package settled, a receipt query that
// answers "not found" makes the node read the signed ledger. Where the
// package settlement transaction carried the claim, the claim grants the
// continuation; where the ledger shows that no settlement carries it, it is
// released, with the terminal as the evidence.
func TestAnUnsignedNotFoundDoesNotReleaseAContinuationTheLedgerClaimed(t *testing.T) {
	t.Run("the transaction carried the claim", func(t *testing.T) {
		f := newSettlementTransactionFixture(t)
		proposal := f.continuationProposal(t)
		f.writeNamedClaimTransaction(t, proposal)
		worker, run, pending := ledgerFrontierRun(t, f, proposal, 0)
		require.True(t, run.frontier.IsTaskPackageSettled(f.build.Task))
		notFoundLookup(run)
		query, err := FormatClaimReceiptQuery(proposal)
		require.NoError(t, err)
		outcome, isResolved, err := worker.resolveUnknownContinuation(t.Context(), run, pending, query)
		require.NoError(t, err)
		require.True(t, isResolved)
		assert.True(t, outcome.reply.IsAnswered, "granted by its claim, not released")
		assert.True(t, outcome.reply.Receipt.Accepted)
	})
	t.Run("no settlement carries it", func(t *testing.T) {
		f := newSettlementTransactionFixtureWith(t, []ChoreographyTaskSpec{{Task: "core:build"},
			{Task: "consumer:build", Package: "consumer", Predecessors: []string{"core:build"}}}, settlementResultHeld)
		continuation := f.heldContinuation(t)
		_, err := f.broker.AcceptResult(t.Context(), f.heldResult, f.heldPayload(t))
		require.NoError(t, err)
		terminals := f.eventsOf(ChoreographyTerminal, f.build.Task)
		require.Len(t, terminals, 1)
		worker, run, pending := ledgerFrontierRun(t, f, continuation, terminals[0].Sequence)
		notFoundLookup(run)
		query, err := FormatClaimReceiptQuery(continuation)
		require.NoError(t, err)
		outcome, isResolved, err := worker.resolveUnknownContinuation(t.Context(), run, pending, query)
		require.NoError(t, err)
		require.True(t, isResolved)
		assert.False(t, outcome.reply.IsAnswered, "released")
		assert.Equal(t, terminals[0].LedgerOID, outcome.evidenceOID)
	})
}
