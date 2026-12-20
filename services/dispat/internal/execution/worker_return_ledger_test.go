// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"io"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

// workerLedgerTestBudget bounds a submission whose first node is gone, far
// below a report budget, so a submission that never reads the ledger fails.
const workerLedgerTestBudget = 5 * time.Second

// TestUnansweredResultIsSettledByItsSignedAcceptanceAndDecision: a Result
// the first node did not answer is settled from the ledger exactly as its
// answer would have settled it, once the ledger holds its acceptance and the
// attempt's decision naming it; an acceptance without the decision, another
// proposal's digest or a node without the run's Git mailbox leave it to be
// submitted again.
func TestUnansweredResultIsSettledByItsSignedAcceptanceAndDecision(t *testing.T) {
	for _, scenario := range []string{"accepted and decided", "accepted not decided",
		"no Git mailbox", "not a choreographed attempt"} {
		t.Run(scenario, func(t *testing.T) {
			fixture := newWorkerRetainedFinalityFixture(t, scenario != "accepted not decided")
			result := fixture.result
			switch scenario {
			case "no Git mailbox":
				fixture.worker.Mailbox = nil
			case "not a choreographed attempt":
				fixture.task.assignment.GraphRootOID = workerReturnNoIdentity
			}
			ledger := fixture.worker.newResultLedger(fixture.task, fixture.channel)
			settlement, err := ledger.settleResult(t.Context(), result)
			require.NoError(t, err)
			if scenario != "accepted and decided" {
				require.Equal(t, workerAttemptUndecided, settlement.decision)
				return
			}
			require.Equal(t, workerAttemptDecidedByResult, settlement.decision)
			receipt := settlement.receipt
			require.Equal(t, fixture.receipt, receipt, "the ledger answers what the first node answered")
			again, err := ledger.settleResult(t.Context(), result)
			require.NoError(t, err)
			require.Equal(t, workerAttemptDecidedByResult, again.decision, "a later read of the same feed answers the same")
			require.Equal(t, receipt, again.receipt)
			// The fixture's first node is gone: the serving context has ended
			// and only the retained Git feed answers the finality probe.
			finalityCtx, stop := context.WithCancel(t.Context())
			stop()
			fixture.task.finalityCtx = finalityCtx
			require.NoError(t, fixture.worker.awaitNodeSlotDecision(t.Context(), fixture.task, fixture.channel, receipt))
			held, err := fixture.worker.NodeSlots.Held(t.Context())
			require.NoError(t, err)
			require.Empty(t, held, "the attempt's finality in the ledger releases its lease")
		})
	}
}

// workerLedgerEventsBeforeDecision puts the decision past the first page
// the node reads after the acceptance.
const workerLedgerEventsBeforeDecision = workerReturnEventPageSize + 8

// TestUnansweredResultIsSettledByADecisionPagesAfterItsAcceptance: in a busy
// run the decision of the attempt can follow the acceptance by more events
// than one page holds; the node still finds it and settles the Result, and a
// decision that names another receipt than the accepted one is refused.
func TestUnansweredResultIsSettledByADecisionPagesAfterItsAcceptance(t *testing.T) {
	fixture := newWorkerRetainedFinalityFixtureOf(t, workerRetainedFinalitySettings{isSettled: true,
		eventsBeforeDecision: workerLedgerEventsBeforeDecision})
	ledger := fixture.worker.newResultLedger(fixture.task, fixture.channel)
	settlement, err := ledger.settleResult(t.Context(), fixture.result)
	require.NoError(t, err)
	require.Equal(t, workerAttemptDecidedByResult, settlement.decision,
		"the decision %d events after the acceptance settles the Result", workerLedgerEventsBeforeDecision)
	require.Equal(t, fixture.receipt, settlement.receipt)

	other := settlement.receipt
	other.OID = fixture.task.claimed
	_, err = ledger.isAttemptDecided(t.Context(), other.Cursor, other)
	require.ErrorIs(t, err, errResultDecisionContradicted, "the attempt's decision names another receipt")
	require.ErrorContains(t, err, "remove its node-state folder", "the error says what the operator does")
}

// TestUnansweredResultAcceptedSinglyWaitsForTheRecoveredFirstNode: the first
// node wrote the Result's acceptance alone and stopped before the decision.
// The node does not settle the Result from the ledger, and its lease stays
// held. A first node recovered from the ledger decides the attempt once; the
// node then settles the Result with the very receipt the acceptance names.
func TestUnansweredResultAcceptedSinglyWaitsForTheRecoveredFirstNode(t *testing.T) {
	fixture := newWorkerRetainedFinalityFixture(t, false)
	ledger := fixture.worker.newResultLedger(fixture.task, fixture.channel)
	settlement, err := ledger.settleResult(t.Context(), fixture.result)
	require.NoError(t, err)
	require.Equal(t, workerAttemptUndecided, settlement.decision, "an acceptance alone settles nothing")
	held, err := fixture.worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	require.Len(t, held, 1, "the lease stays held")

	restarted, err := NewGitChoreographyPersist(fixture.persist.opts)
	require.NoError(t, err)
	options := fixture.options
	options.Persist = restarted
	recovered, err := RecoverFirstNodeBroker(t.Context(), options)
	require.NoError(t, err)
	require.NoError(t, recovered.DecideAttempt(t.Context(), ChoreographyDecision{
		ChoreographyRunBinding: fixture.claim.ChoreographyRunBinding, Task: fixture.claim.Task,
		Branch: fixture.claim.Branch, Attempt: fixture.claim.Attempt, Node: fixture.claim.Node,
		ResultOID: fixture.receipt.OID, Succeeded: true}))
	settlement, err = ledger.settleResult(t.Context(), fixture.result)
	require.NoError(t, err)
	require.Equal(t, workerAttemptDecidedByResult, settlement.decision)
	require.Equal(t, fixture.receipt, settlement.receipt)
	decisions := 0
	restarted.mu.Lock()
	for _, event := range restarted.events {
		if event.Task == fixture.claim.Task && (event.Kind == ChoreographyTerminal || event.Kind == ChoreographyRetryReady) {
			decisions++
		}
	}
	restarted.mu.Unlock()
	require.Equal(t, 1, decisions, "exactly one decision")
}

// continuationLedgerRun is a node's run of the settlement fixture whose
// pending continuation the first node did not answer.
func continuationLedgerRun(t *testing.T, f settlementTransactionFixture,
	proposal ChoreographyClaimProposal) (*Worker, *workerCompiledRun, *workerCompiledClaim) {
	t.Helper()
	frontier, err := NewChoreographyFrontier(ChoreographyFrontierOptions{Binding: f.binding, Node: proposal.Node,
		Tasks: []ChoreographyTaskSpec{f.build, f.consumer}})
	require.NoError(t, err)
	frontier.cursor = ChoreographyEventCursor{OID: continuationTestSettleOID, Sequence: 1}
	run := &workerCompiledRun{binding: f.binding, bootstrapOID: f.persist.opts.BootstrapOID, frontier: frontier}
	worker := &Worker{Node: proposal.Node, Mailbox: f.persist.opts.Mailbox, Log: zerolog.Nop(),
		Report: NodeReport{Limits: TransferLimits{MaxManifestBytes: returnReplyLimit, MaxPackBytes: returnReplyLimit}}}
	pending := &workerCompiledClaim{proposal: proposal,
		continuation: &workerContinuationState{finished: f.build.Task}}
	return worker, run, pending
}

// TestUnansweredContinuationIsSettledFromTheSignedLedger: without the first
// node, a continuation is granted or refused only by the event that binds
// it, and released once the ledger shows its finished task's package
// settled or the run sealed, after which no transaction can carry it; while
// neither shows, its intent stays held.
func TestUnansweredContinuationIsSettledFromTheSignedLedger(t *testing.T) {
	for _, scenario := range []string{"claim", "refusal", "run open", "run sealed", "package settled"} {
		t.Run(scenario, func(t *testing.T) {
			f := newSettlementTransactionFixture(t)
			proposal := f.continuationProposal(t)
			switch scenario {
			case "claim":
				f.writeNamedClaimTransaction(t, proposal)
			case "refusal":
				_, err := f.persist.PersistRefusal(t.Context(), proposal, ChoreographyRefusalBusy)
				require.NoError(t, err)
			}
			worker, run, pending := continuationLedgerRun(t, f, proposal)
			switch scenario {
			case "run sealed":
				run.frontier.sealed = true
			case "package settled":
				finished := run.frontier.tasks[f.build.Task]
				finished.state, finished.packageSettled = frontierTerminal, true
			}
			query, err := FormatClaimReceiptQuery(proposal)
			require.NoError(t, err)
			outcome, isResolved, err := worker.settleContinuationByLedger(t.Context(), run, pending, query)
			require.NoError(t, err)
			switch scenario {
			case "claim":
				require.True(t, isResolved)
				require.True(t, outcome.reply.IsAnswered)
				require.True(t, outcome.reply.Receipt.Accepted)
			case "refusal":
				require.True(t, isResolved)
				require.True(t, outcome.reply.Receipt.Refused)
				require.Equal(t, ChoreographyRefusalBusy, outcome.reply.Receipt.RefusalReason)
			case "run open":
				require.False(t, isResolved, "the package settlement transaction may still carry it")
			default:
				require.True(t, isResolved)
				require.False(t, outcome.reply.IsAnswered)
				require.Equal(t, continuationTestSettleOID, outcome.evidenceOID)
			}
		})
	}
}

// TestResultWithoutAnAnswerIsSettledFromTheLedger: the first node is gone
// after it accepted and decided a Result, so neither the submission nor the
// receipt lookup answers. The node takes the Result's receipt from the
// ledger instead of submitting until its report budget ends, with or
// without a continuation; the continuation's own outcome stays unknown, for
// its receipt alone to settle.
func TestResultWithoutAnAnswerIsSettledFromTheLedger(t *testing.T) {
	for _, scenario := range []string{"alone", "with a continuation"} {
		t.Run(scenario, func(t *testing.T) {
			fixture := newWorkerRetainedFinalityFixture(t, true)
			gone := &fakeWorkerReturn{
				result: func(ChoreographyResultProposal, io.ReadSeeker) (ChoreographyReceipt, error) {
					return ChoreographyReceipt{}, errWorkerRetainedFinalityHTTP
				},
				lookup: func(ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
					return ChoreographyReceipt{}, false, errWorkerRetainedFinalityHTTP
				},
			}
			submitted := 0
			firstNode := &fakeContinuationReturn{fakeWorkerReturn: gone, answers: []func(ChoreographyClaimProposal) (
				ChoreographyReceipt, ChoreographyContinuationReply, error){
				func(ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationReply, error) {
					submitted++
					return ChoreographyReceipt{}, ChoreographyContinuationReply{}, errWorkerRetainedFinalityHTTP
				}}}
			fixture.channel.client = firstNode
			ctx, stop := context.WithTimeout(t.Context(), workerLedgerTestBudget)
			defer stop()
			if scenario == "alone" {
				receipt, err := fixture.worker.submitResult(ctx, fixture.task, fixture.channel, fixture.result, nil)
				require.NoError(t, err)
				require.Equal(t, fixture.receipt, receipt)
				return
			}
			outcomes := make(chan workerContinuationOutcome, 1)
			receipt, err := fixture.worker.submitResultWithContinuation(ctx, fixture.task, fixture.channel,
				fixture.result, nil, &workerContinuationOffer{outcome: outcomes})
			require.NoError(t, err)
			require.Equal(t, fixture.receipt, receipt)
			require.Equal(t, 1, submitted)
			require.True(t, (<-outcomes).isUnknown, "only the continuation's receipt settles it")
		})
	}
}

// TestSealedRunRetiresAfterItsUnansweredContinuationIsReleased: the first
// node is gone and the run is sealed, so no transaction can admit the
// continuation it never answered. The retirement that reads the retained
// feed releases the continuation's intent and slot, and the run retires
// instead of being held open by a proposal nobody can decide.
func TestSealedRunRetiresAfterItsUnansweredContinuationIsReleased(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	proposal := f.continuationProposal(t)
	worker, run, pending := continuationLedgerRun(t, f, proposal)
	run.frontier.sealed = true
	run.channel = &workerReturnChannel{binding: f.binding, client: &fakeWorkerReturn{
		lookup: func(ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
			return ChoreographyReceipt{}, false, errWorkerRetainedFinalityHTTP
		}}}
	worker.slots = make(chan struct{}, 1)
	worker.slots <- struct{}{}
	pending.continuation.outcome = make(chan workerContinuationOutcome, 1)
	pending.continuation.outcome <- workerContinuationOutcome{isUnknown: true}
	run.pending = map[string]*workerCompiledClaim{proposal.Task: pending}
	worker.compiledRuns = map[string]*workerCompiledRun{f.binding.Run: run}
	worker.returnChannels = map[string]*workerReturnChannel{f.binding.Run: run.channel}
	retired, err := worker.retireSealedCompiledRun(t.Context(), run)
	require.NoError(t, err)
	require.Empty(t, run.pending)
	require.True(t, retired)
	require.Empty(t, worker.slots, "the continuation's slot is given back")
}
