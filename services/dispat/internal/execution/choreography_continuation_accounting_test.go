// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestContinuationSettlementReplayChargesAcceptedWorkOnlyOnce(t *testing.T) {
	f := brokerErrorsNew(t)
	proposal := f.claim(t, brokerErrorsCompile)
	proposal.Continuation = true
	brokerErrorsSealClaim(t, &proposal)
	admitted := proposal
	admitted.boundInputsDigest = "inputs-after-settlement"
	entry := &choreographyPendingContinuation{proposal: proposal, admitted: &admitted, done: make(chan struct{})}
	f.persist.lookupEcho = true
	beforeBudget, beforeNode := f.broker.used[ChoreographyBudgetBuild], f.broker.nodeUsed[proposal.Node]

	f.broker.answerFoundContinuationLocked(t.Context(), entry)
	require.True(t, entry.decided)
	require.True(t, entry.receipt.Accepted)
	select {
	case <-entry.done:
	default:
		t.Fatal("the recovered claim did not finish its continuation")
	}
	task := f.task(proposal.Task)
	require.Equal(t, "inputs-after-settlement", task.inputsDigest)
	require.Equal(t, entry.receipt.OID, task.claim)
	require.Equal(t, entry.receipt.OID, task.pickups[proposal.PickupID].claimOID)
	require.Equal(t, beforeBudget+task.spec.Weight, f.broker.used[task.spec.Budget])
	require.Equal(t, beforeNode+task.spec.Weight, f.broker.nodeUsed[proposal.Node])

	f.broker.answerFoundContinuationLocked(t.Context(), entry)
	require.Equal(t, beforeBudget+task.spec.Weight, f.broker.used[task.spec.Budget])
	require.Equal(t, beforeNode+task.spec.Weight, f.broker.nodeUsed[proposal.Node])
	require.Empty(t, f.persist.refusals)

	declined := f.claim(t, brokerErrorsPack)
	declined.Continuation = true
	brokerErrorsSealClaim(t, &declined)
	f.persist.lookupEcho = false
	f.persist.lookup = &ChoreographyReceipt{Refused: true, Task: declined.Task, RefusalReason: ChoreographyRefusalNotReady}
	pending := &choreographyPendingContinuation{proposal: declined, done: make(chan struct{})}
	f.broker.answerFoundContinuationLocked(t.Context(), pending)
	require.True(t, pending.decided)
	require.Equal(t, *f.persist.lookup, pending.receipt)
	require.Empty(t, f.task(declined.Task).claim)
	require.Empty(t, f.persist.refusals, "a known refusal never writes another one")
}
