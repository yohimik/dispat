//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

func TestRetainedSweepClosesTheListenerWhenCancelCannotBeSigned(t *testing.T) {
	f := newRetainedSweepResultFixture(t, execution.StatusSucceeded)
	ctx, done := context.WithTimeout(t.Context(), 10*time.Second)
	defer done()
	original, err := execution.NewGitChoreographyPersist(f.persistence)
	require.NoError(t, err)
	page, err := original.ReadEvents(ctx, execution.ChoreographyEventCursor{}, retainedRunEventPageSizeCount)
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
	fixtureGit(t, f.base.remote, "update-ref", "refs/heads/"+branch, claim.TaskOID, f.result.OID)
	fixtureGit(t, f.base.remote, "update-ref", "refs/heads/"+f.persistence.Ledger.Branch, claim.LedgerOID, page.Head.OID)

	refused := errors.New("retained coordinator lost its exact authority")
	var verifyErr error
	var afterWrite func()
	f.persistence.VerifyFirst = func(context.Context) error { return verifyErr }
	f.persistence.OnRefAdvance = func(_ context.Context, ref execution.ChoreographyRefAdvance) {
		if ref.Branch == branch && afterWrite != nil {
			afterWrite()
		}
	}
	cold, err := execution.NewGitChoreographyPersist(f.persistence)
	require.NoError(t, err)
	f.broker.Persist = cold
	broker, err := execution.RecoverFirstNodeBroker(ctx, f.broker)
	require.NoError(t, err)
	stopped, err := broker.StopClaims(ctx)
	require.NoError(t, err)
	listener := holdBootstrapCoveragePort(t)
	listen := listener.Addr().String()
	identity := f.base.initial
	identity.Endpoint, identity.Listen = "https://"+listen, listen
	identity.Generation = f.persistence.Binding.Generation
	certificate, pin, err := newRunReturnCertificate(identity.Endpoint)
	require.NoError(t, err)
	identity.CertPin = pin
	identity.CertificatePEM, identity.PrivateKeyPEM, err = encodeFirstRunCertificate(certificate)
	require.NoError(t, err)
	options := retainedSweepSettlementOptions{
		Identity: identity, Signer: f.base.signer, Limits: f.base.limits, Binding: f.persistence.Binding,
		Mailbox: f.base.mailbox, Broker: broker, Persist: cold,
	}
	app := f.base.cold()
	t.Cleanup(app.git.CloseLocalRemotes)
	require.ErrorContains(t, app.settleRetainedSweepAttempts(ctx, options), "retained return listener cannot bind")
	require.Equal(t, claim.TaskOID, recordGit(t, f.base.remote, "rev-parse", branch))
	require.NoError(t, listener.Close())

	verifyErr = refused
	require.ErrorIs(t, app.settleRetainedSweepAttempts(ctx, options), refused)
	require.Equal(t, stopped.OID, recordGit(t, f.base.remote, "rev-parse", f.persistence.Ledger.Branch))
	require.Equal(t, claim.TaskOID, recordGit(t, f.base.remote, "rev-parse", branch))

	reopened, err := net.Listen("tcp", listen)
	require.NoError(t, err, "refused cancellation must close the reopened listener")
	require.NoError(t, reopened.Close())
	verifyErr = nil

	cancelCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	afterWrite = cancel
	require.ErrorIs(t, app.settleRetainedSweepAttempts(cancelCtx, options), context.Canceled)
	afterWrite = nil
	cancelPage, err := cold.ReadEvents(ctx, stopped, 2)
	require.NoError(t, err)
	require.Len(t, cancelPage.Events, 1)
	cancelEvent := cancelPage.Events[0]
	require.Equal(t, execution.ChoreographyCancelIssued, cancelEvent.Kind)
	require.Equal(t, claim.TaskOID, cancelEvent.ClaimOID)
	require.Equal(t, cancelEvent.TaskOID, recordGit(t, f.base.remote, "rev-parse", branch))

	ack, err := broker.AcceptAck(ctx, execution.ChoreographyAckProposal{
		ChoreographyRunBinding: f.persistence.Binding, Task: claim.Task, Branch: branch, Attempt: claim.Attempt,
		Node: claim.Node, AssignmentOID: claim.AssignmentOID, CancelOID: cancelEvent.TaskOID,
		ProposalID: "ack-after-cancel-interruption", Phase: execution.PhaseAuthorizationWait,
	})
	require.NoError(t, err)
	require.True(t, ack.Accepted)
	require.NoError(t, app.settleRetainedSweepAttempts(ctx, options))
	finished, err := cold.ReadEvents(ctx, ack.Cursor, 2)
	require.NoError(t, err)
	require.Len(t, finished.Events, 1)
	require.Equal(t, execution.ChoreographyTerminal, finished.Events[0].Kind)
	require.Equal(t, ack.OID, finished.Events[0].ResultReceiptOID)
}
