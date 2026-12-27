// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	inertReplayOtherCause    = "another stop reason"
	inertReplayOtherIdentity = "other run"
	inertReplayUnknownField  = "unexpected"
	inertReplayLedgerStep    = 1
	inertReplaySecondAttempt = 2
	inertReplayEventLimit    = 8
)

func TestColdLedgerRequiresInertCancellationToMatchTheStopAndTask(t *testing.T) {
	f := newChoreographyLedgerErrorsForge(t)
	persist := f.persist
	spec := persist.tasks[choreographyLedgerErrorsKnownTask]
	request := ChoreographyInertCancellation{ChoreographyRunBinding: persist.opts.Binding,
		GraphRootOID: persist.opts.GraphRootOID, Task: spec.Task, Branch: spec.Branch,
		Attempt: choreographyInertCancelMinimumAttempt, ExpectedOID: spec.ReservationOID,
		Cause: choreographyInertCancelCause}
	event := ChoreographyEvent{Kind: ChoreographyInertCancelled, Task: spec.Task,
		Attempt: request.Attempt, PriorTaskOID: spec.ReservationOID,
		GraphRootOID: request.GraphRootOID, BlockedBy: request.Cause}
	signed := f.message(f.fixture.signer, choreographyInertCancelKind, request, spec.ReservationOID)
	event.TaskOID = signed

	err := f.replay(f.head.OID, f.head.Sequence+inertReplayLedgerStep, event)
	require.ErrorContains(t, err, choreographyInertCancelStateError)
	stop, err := persist.StopClaims(t.Context())
	require.NoError(t, err)
	f.head = stop

	otherSigner, err := NewSigner(choreographyLedgerErrorsOtherSecret)
	require.NoError(t, err)
	wrongBinding := request
	wrongBinding.Run = inertReplayOtherIdentity
	rows := []struct {
		name      string
		signer    *Signer
		kind      MessageKind
		body      any
		parent    string
		blockedBy string
		want      string
	}{
		{name: "event names another stop", signer: f.fixture.signer, kind: choreographyInertCancelKind,
			body: request, parent: spec.ReservationOID, blockedBy: inertReplayOtherCause, want: choreographyInertCancelStateError},
		{name: "document is on another reservation", signer: f.fixture.signer, kind: choreographyInertCancelKind,
			body: request, parent: persist.opts.BootstrapOID, blockedBy: event.BlockedBy, want: choreographyInertCancelStateError},
		{name: "document is a different message kind", signer: f.fixture.signer, kind: MessageCancel,
			body: request, parent: spec.ReservationOID, blockedBy: event.BlockedBy, want: choreographyInertCancelStateError},
		{name: "document bears another run signature", signer: otherSigner, kind: choreographyInertCancelKind,
			body: request, parent: spec.ReservationOID, blockedBy: event.BlockedBy, want: "the message was rejected (signature)"},
		{name: "document has an unsupported field", signer: f.fixture.signer, kind: choreographyInertCancelKind,
			body: map[string]string{inertReplayUnknownField: inertReplayOtherCause}, parent: spec.ReservationOID,
			blockedBy: event.BlockedBy, want: "unknown field"},
		{name: "document belongs to another run", signer: f.fixture.signer, kind: choreographyInertCancelKind,
			body: wrongBinding, parent: spec.ReservationOID, blockedBy: event.BlockedBy, want: choreographyInertCancelStateError},
	}
	for _, row := range rows {
		t.Run(row.name, func(t *testing.T) {
			f.t = t
			candidate := event
			candidate.TaskOID = f.message(row.signer, row.kind, row.body, row.parent)
			candidate.BlockedBy = row.blockedBy
			err := f.replay(stop.OID, stop.Sequence+inertReplayLedgerStep, candidate)
			require.ErrorContains(t, err, row.want)
			require.Equal(t, spec.ReservationOID, remoteChoreographyOID(t, f.fixture, spec.Branch))
		})
	}
	oid, err := persist.PersistInertCancellation(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, oid, remoteChoreographyOID(t, f.fixture, spec.Branch))
	page, err := persist.ReadEvents(t.Context(), stop, inertReplayEventLimit)
	require.NoError(t, err)
	landed := requireNativeRecoverySingleEvent(t, page)
	require.Equal(t, ChoreographyInertCancelled, landed.Kind)
	require.Equal(t, oid, landed.TaskOID)
	require.Equal(t, request.ExpectedOID, landed.PriorTaskOID)
}

type inertReplayTaskTipFault struct {
	transportx
	branch string
	err    error
}

func (f inertReplayTaskTipFault) ListRemoteHeads(ctx context.Context, endpoint, pattern string) ([]gitx.RemoteHead, error) {
	if pattern == "refs/heads/"+f.branch {
		return nil, f.err
	}
	return f.transportx.ListRemoteHeads(ctx, endpoint, pattern)
}

func TestColdLedgerRequiresInertSettlementToNameTheCanonicalCancellation(t *testing.T) {
	mailbox, persist, _, spec := newChoreographyLedgerFixture(t,
		ChoreographyTaskSpec{Task: nativeTicketRecoveryTask, Package: nativeTicketRecoveryPackage})
	options := choreographyFixtureBrokerOptions(persist)
	options.OutcomePolicy = preparedBrokerPolicy{}
	broker, err := RecoverFirstNodeBroker(t.Context(), options)
	require.NoError(t, err)
	stop, err := broker.StopClaims(t.Context())
	require.NoError(t, err)
	require.NoError(t, broker.CancelInertTask(t.Context(), spec.Task))
	page, err := persist.ReadEvents(t.Context(), stop, inertReplayEventLimit)
	require.NoError(t, err)
	cancelled := requireNativeRecoverySingleEvent(t, page)
	forge := &choreographyLedgerErrorsForge{t: t, fixture: mailbox, persist: persist, head: page.Cursor}

	settled := ChoreographyEvent{Kind: ChoreographyInertCancelSettled, Task: spec.Task,
		Attempt: cancelled.Attempt, TaskOID: cancelled.TaskOID, PriorTaskOID: cancelled.TaskOID,
		GraphRootOID: cancelled.GraphRootOID, Package: spec.Package,
		BlockedBy: choreographyInertCancelCause, PackageOutcome: choreographyInertCancelOutcomeFailed}
	wrongAttempt := settled
	wrongAttempt.Attempt = inertReplaySecondAttempt
	noncausal := settled
	noncausal.PackageOutcome = choreographyInertCancelOutcomeAbsent
	unrelatedOutcome := settled
	unrelatedOutcome.PackageOutcome = string(StatusSucceeded)
	wrongCause := settled
	wrongCause.BlockedBy = inertReplayOtherCause
	for _, event := range []ChoreographyEvent{wrongAttempt, noncausal, unrelatedOutcome, wrongCause} {
		err := forge.replay(page.Cursor.OID, page.Cursor.Sequence+inertReplayLedgerStep, event)
		require.ErrorContains(t, err, choreographyInertCancelStateError)
		require.True(t, broker.IsInertCancelled(spec.Task))
	}

	require.NoError(t, mailbox.git.PushAdvance(t.Context(), mailbox.endpoint,
		spec.ReservationOID, spec.Branch, cancelled.TaskOID))
	err = forge.replay(page.Cursor.OID, page.Cursor.Sequence+inertReplayLedgerStep, settled)
	require.NoError(t, mailbox.git.PushAdvance(t.Context(), mailbox.endpoint,
		cancelled.TaskOID, spec.Branch, spec.ReservationOID))
	require.ErrorContains(t, err, choreographyInertCancelStateError)
	require.True(t, broker.IsInertCancelled(spec.Task))

	original := mailbox.mailbox.remote
	tipErr := errors.New("retained inert task ref is temporarily unreadable")
	mailbox.mailbox.remote = inertReplayTaskTipFault{transportx: original, branch: spec.Branch, err: tipErr}
	err = forge.replay(page.Cursor.OID, page.Cursor.Sequence+inertReplayLedgerStep, settled)
	mailbox.mailbox.remote = original
	require.ErrorIs(t, err, tipErr)
	require.True(t, broker.IsInertCancelled(spec.Task))

	require.NoError(t, broker.SettleInertCancellation(t.Context(), spec.Task, settled.PackageOutcome))
	require.False(t, broker.IsInertCancelled(spec.Task))
	ending, err := persist.ReadEvents(t.Context(), page.Cursor, inertReplayEventLimit)
	require.NoError(t, err)
	landed := requireNativeRecoverySingleEvent(t, ending)
	require.Equal(t, ChoreographyInertCancelSettled, landed.Kind)
	require.Equal(t, settled.TaskOID, landed.TaskOID)
	require.Equal(t, settled.PackageOutcome, landed.PackageOutcome)
	require.Equal(t, cancelled.TaskOID, remoteChoreographyOID(t, mailbox, spec.Branch))
}
