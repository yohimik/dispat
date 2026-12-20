// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"io"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// workerElsewhereProposalID is a second Result proposal of the fixture's
// pickup, which the ledger never accepted: the attempt was decided by the
// fixture's own Result, another receipt.
const workerElsewhereProposalID = "result-the-ledger-never-accepted"

// elsewhereResult is the fixture's pickup's Result as the ledger never saw
// it, and a first node that no longer answers, counting the submissions.
func elsewhereResult(fixture *workerRetainedFinalityFixture) (ChoreographyResultProposal, *int) {
	result := fixture.result
	result.ProposalID = workerElsewhereProposalID
	submitted := 0
	gone := &fakeWorkerReturn{
		result: func(ChoreographyResultProposal, io.ReadSeeker) (ChoreographyReceipt, error) {
			submitted++
			return ChoreographyReceipt{}, errWorkerRetainedFinalityHTTP
		},
		lookup: func(ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error) {
			return ChoreographyReceipt{}, false, errWorkerRetainedFinalityHTTP
		},
	}
	fixture.channel.client = &fakeContinuationReturn{fakeWorkerReturn: gone, answers: []func(ChoreographyClaimProposal) (
		ChoreographyReceipt, ChoreographyContinuationReply, error){
		func(ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationReply, error) {
			submitted++
			return ChoreographyReceipt{}, ChoreographyContinuationReply{}, errWorkerRetainedFinalityHTTP
		}}}
	return result, &submitted
}

// TestResultOfAnAttemptDecidedElsewhereStopsAndReleasesItsSlot: the first
// node is gone, and the signed ledger holds no acceptance of the node's
// Result but the terminal of its pickup's attempt, naming another receipt.
// The node stops after one submission instead of submitting until its report
// budget ends, releases the slot once with that terminal as the evidence,
// and warns what happened; with a continuation, the continuation is
// released by the same evidence.
func TestResultOfAnAttemptDecidedElsewhereStopsAndReleasesItsSlot(t *testing.T) {
	for _, scenario := range []string{"alone", "with a continuation"} {
		t.Run(scenario, func(t *testing.T) {
			fixture := newWorkerRetainedFinalityFixture(t, true)
			result, submitted := elsewhereResult(fixture)
			var logs bytes.Buffer
			fixture.worker.Log = zerolog.New(&logs)
			ctx, stop := context.WithTimeout(t.Context(), workerLedgerTestBudget)
			defer stop()
			var err error
			outcomes := make(chan workerContinuationOutcome, 1)
			if scenario == "alone" {
				_, err = fixture.worker.submitResult(ctx, fixture.task, fixture.channel, result, nil)
			} else {
				_, err = fixture.worker.submitResultWithContinuation(ctx, fixture.task, fixture.channel, result, nil,
					&workerContinuationOffer{outcome: outcomes})
			}
			elsewhere := (*resultDecidedElsewhereError)(nil)
			require.ErrorAs(t, err, &elsewhere)
			assert.Equal(t, 1, *submitted, "one submission, then the ledger answers")
			assert.Equal(t, ChoreographyTerminal, elsewhere.decision.Kind)
			assert.Equal(t, fixture.receipt.OID, elsewhere.decision.ResultReceiptOID, "the decision names another receipt")
			if scenario != "alone" {
				outcome := <-outcomes
				assert.False(t, outcome.isUnknown)
				assert.Equal(t, elsewhere.decision.TaskOID, outcome.evidenceOID, "no settlement can carry the continuation")
			}

			require.ErrorIs(t, fixture.worker.releaseDecidedElsewhere(t.Context(), fixture.task, elsewhere.decision),
				errResultDecidedElsewhere)
			held, err := fixture.worker.NodeSlots.Held(t.Context())
			require.NoError(t, err)
			assert.Empty(t, held, "the attempt's signed finality releases the lease")
			assert.True(t, fixture.task.slotSettled)
			assert.Contains(t, logs.String(), `"level":"warn"`)
			assert.Contains(t, logs.String(), workerReturnDecidedElsewhereMessage)
			assert.NotContains(t, logs.String(), CodeTransport)
		})
	}
}

// TestRunSealAloneDecidesNoAttemptOfThePickup: the seal is no evidence. With
// no acceptance of its Result and no terminal or retry-ready event of its own
// pickup before the run's seal, the node's Result stays unsettled; the
// pickup's own decision, which the seal follows, is what settles it.
func TestRunSealAloneDecidesNoAttemptOfThePickup(t *testing.T) {
	fixture := newWorkerRetainedFinalityFixture(t, true)
	result, _ := elsewhereResult(fixture)
	fixture.task.slotLease.Intent.PickupID = NewChoreographyPickupID()
	ledger := fixture.worker.newResultLedger(fixture.task, fixture.channel)
	settlement, err := ledger.settleResult(t.Context(), result)
	require.NoError(t, err)
	assert.Equal(t, workerAttemptUndecided, settlement.decision, "another pickup's decision and the seal settle nothing")
}
