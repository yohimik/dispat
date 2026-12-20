// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// restartedFirstNode is the fixture served by a first node recovered from
// the signed ledger alone, as after a crash: every pending continuation the
// stopped first node held in memory is gone.
func (f settlementTransactionFixture) restartedFirstNode(t *testing.T) settlementTransactionFixture {
	t.Helper()
	persist, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	opts := f.opts
	opts.Persist = persist
	broker, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	t.Cleanup(broker.RegisterResultValidator(f.build.Task, func(Result) error { return nil }))
	restarted := f
	restarted.persist, restarted.broker, restarted.opts = persist, broker, opts
	return restarted
}

// requireOneOfEach reads the ledger cold and asserts what a crash at any
// point leaves: one acceptance, one terminal, at most one package settlement
// and at most one claim of the continuation's task.
func (f settlementTransactionFixture) requireOneOfEach(t *testing.T) {
	t.Helper()
	cold := f.restartedFirstNode(t)
	assert.Len(t, cold.eventsOf(ChoreographyResultAccepted, f.build.Task), 1, "one acceptance")
	assert.Len(t, cold.eventsOf(ChoreographyTerminal, f.build.Task), 1, "one terminal")
	assert.LessOrEqual(t, len(cold.eventsOf(ChoreographyTaskPackageSettled, f.build.Task)), 1, "one settlement")
	assert.LessOrEqual(t, len(cold.eventsOf(ChoreographyClaimAccepted, f.consumer.Task)), 1, "at most one claim")
}

// TestContinuationResubmittedToARestartedFirstNode: the first node stops
// after the Result's transaction, after the package settlement transaction
// that carries the claim, or after it answered (the answer lost). The node
// submits the same Result and continuation to the first node recovered from
// the ledger: it gets the same Result receipt, and where the claim was
// written the same claim receipt; nothing is written twice.
func TestContinuationResubmittedToARestartedFirstNode(t *testing.T) {
	for _, crash := range []string{"after the first transaction", "after the second transaction",
		"after the answer"} {
		t.Run(crash, func(t *testing.T) {
			f := newSettlementEntryFixture(t, "core")
			continuation := f.heldContinuation(t)
			query, err := FormatClaimReceiptQuery(continuation)
			require.NoError(t, err)
			entry := f.broker.registerContinuation(t.Context(), nodeAResultOf(f.build.Task), continuation, query.ProposalDigest)
			receipt, err := f.broker.AcceptResult(t.Context(), f.heldResult, f.heldPayload(t))
			require.NoError(t, err)
			var granted ChoreographyReceipt
			if crash != "after the first transaction" {
				f.noteBuildTerminal()
				f.awaitPreparation(t)
				require.NoError(t, f.settle(t))
			}
			if crash == "after the answer" {
				granted = f.answer(t, entry)
				require.True(t, granted.Accepted, "%+v", granted)
			}

			restarted := f.restartedFirstNode(t)
			again, answer := restarted.submitHeldResult(t, continuation)
			assert.Equal(t, receipt, again, "the same Result receipt")
			switch crash {
			case "after the first transaction":
				// The recovered first node knows nothing of the continuation
				// and decides it anew: here no package settlement follows
				// within the hold, so it is refused through the ledger.
				requireContinuationRefused(t, continuation, answer)
			case "after the answer":
				assert.Equal(t, granted, answer.Receipt, "the same claim receipt")
			default:
				assert.True(t, answer.Receipt.Accepted, "the claim the transaction carried: %+v", answer.Receipt)
			}
			written := restarted.eventCount()
			repeated, repeatedAnswer := restarted.submitHeldResult(t, continuation)
			assert.Equal(t, receipt, repeated)
			assert.Equal(t, answer, repeatedAnswer, "a further resubmission is answered the same")
			assert.Equal(t, written, restarted.eventCount(), "nothing is written twice")
			restarted.requireOneOfEach(t)
		})
	}
}
