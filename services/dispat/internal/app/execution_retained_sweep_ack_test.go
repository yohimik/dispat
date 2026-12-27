//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

func TestRetainedSweepTrustsOnlyExactAckWhenTheOldReturnListenerCannotStart(t *testing.T) {
	f := newRetainedSweepResultFixture(t, execution.StatusSucceeded)
	ctx := t.Context()
	prior, err := execution.NewGitChoreographyPersist(f.persistence)
	require.NoError(t, err)
	page, err := prior.ReadEvents(ctx, execution.ChoreographyEventCursor{}, retainedRunEventPageSizeCount)
	require.NoError(t, err)
	var claim execution.ChoreographyEvent
	for _, event := range page.Events {
		if event.Kind == execution.ChoreographyClaimAccepted {
			claim = event
			break
		}
	}
	require.NotEmpty(t, claim.TaskOID)
	branch := f.result.Branch

	// Recreate the isolated endpoint at the crash cut immediately after
	// the signed Claim and before a result or cancellation was written.
	fixtureGit(t, f.base.remote, "update-ref", "refs/heads/"+branch, claim.TaskOID, f.result.OID)
	fixtureGit(t, f.base.remote, "update-ref", "refs/heads/"+f.persistence.Ledger.Branch, claim.LedgerOID, page.Head.OID)
	cold, err := execution.NewGitChoreographyPersist(f.persistence)
	require.NoError(t, err)
	f.broker.Persist = cold
	broker, err := execution.RecoverFirstNodeBroker(ctx, f.broker)
	require.NoError(t, err)
	stopped, err := broker.StopClaims(ctx)
	require.NoError(t, err)

	identity := f.base.initial
	identity.Listen = "not a valid listen address"
	options := retainedSweepSettlementOptions{
		Identity: identity, Signer: f.base.signer, Limits: f.base.limits, Binding: f.persistence.Binding,
		Mailbox: f.base.mailbox, Broker: broker, Persist: cold,
	}
	app := f.base.cold()
	require.ErrorContains(t, app.settleRetainedSweepAttempts(ctx, options), "return address is invalid")
	require.Equal(t, claim.TaskOID, recordGit(t, f.base.remote, "rev-parse", branch))
	require.Equal(t, stopped.OID, recordGit(t, f.base.remote, "rev-parse", f.persistence.Ledger.Branch))
	withoutConfig := f.base.cold()
	copy := *withoutConfig.cfg
	copy.Execution = nil
	withoutConfig.cfg = &copy
	require.EqualError(t, withoutConfig.settleRetainedSweepAttempts(ctx, options), returnHandlerTransferTimeoutMissingError)
	require.Equal(t, stopped.OID, recordGit(t, f.base.remote, "rev-parse", f.persistence.Ledger.Branch))

	cancelOID, err := broker.CancelClaim(ctx, execution.ChoreographyCancellation{
		ChoreographyRunBinding: f.persistence.Binding, Task: claim.Task, Branch: branch, Attempt: claim.Attempt,
		Node: claim.Node, ClaimOID: claim.TaskOID, AssignmentOID: claim.AssignmentOID,
	})
	require.NoError(t, err)
	ack, err := broker.AcceptAck(ctx, execution.ChoreographyAckProposal{
		ChoreographyRunBinding: f.persistence.Binding, Task: claim.Task, Branch: branch, Attempt: claim.Attempt,
		Node: claim.Node, AssignmentOID: claim.AssignmentOID, CancelOID: cancelOID,
		ProposalID: "retained-acknowledgement", Phase: execution.PhaseAuthorizationWait,
	})
	require.NoError(t, err)
	require.True(t, ack.Accepted)
	require.NoError(t, app.settleRetainedSweepAttempts(ctx, options))
	finished, err := cold.ReadEvents(ctx, ack.Cursor, retainedRunEventPageSizeCount)
	require.NoError(t, err)
	require.Len(t, finished.Events, 1)
	term := finished.Events[0]
	require.Equal(t, execution.ChoreographyTerminal, term.Kind)
	require.Equal(t, ack.OID, term.ResultReceiptOID)
	require.False(t, term.Succeeded)
	require.Equal(t, choreographyFailedOutcomeName, term.PackageOutcome)
	require.NoError(t, app.settleRetainedSweepAttempts(ctx, options))
	require.Equal(t, finished.Head.OID, recordGit(t, f.base.remote, "rev-parse", f.persistence.Ledger.Branch))
}
