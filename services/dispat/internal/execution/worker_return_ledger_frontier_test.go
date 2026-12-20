// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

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
// the package settlement transaction, after the settlement and before the
// claim, because the claim is looked up at a head at least as new.
func TestUnansweredContinuationIsGrantedByItsClaimOverASettledPackage(t *testing.T) {
	for _, row := range []struct {
		name        string
		isCutInside bool
	}{{name: "whole transaction read"}, {name: "page cut inside the transaction", isCutInside: true}} {
		t.Run(row.name, func(t *testing.T) {
			f := newSettlementTransactionFixture(t)
			proposal := f.continuationProposal(t)
			f.writeNamedClaimTransaction(t, proposal)
			events := f.lastEvents(3)
			require.Equal(t, ChoreographyTaskPackageSettled, events[0].Kind)
			cut := uint64(0)
			if row.isCutInside {
				cut = events[0].Sequence
			}
			worker, run, pending := ledgerFrontierRun(t, f, proposal, cut)
			require.True(t, run.frontier.IsTaskPackageSettled(f.build.Task), "the feed shows the package settled")
			outcome, isResolved := settleFromLedger(t, worker, run, pending)
			require.True(t, isResolved)
			assert.True(t, outcome.reply.IsAnswered, "granted by its claim, not released")
			assert.True(t, outcome.reply.Receipt.Accepted)
		})
	}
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
