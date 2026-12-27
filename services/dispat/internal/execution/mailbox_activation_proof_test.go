// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

func TestMailboxActivationDistinguishesARefusedLeaseFromAnUnknownWrite(t *testing.T) {
	f := newMailboxFixture(t)
	ctx := t.Context()
	const task, dispatch = "dispat-reserved-core-1", "dispat-slot-node-0"
	reservation := &Reservation{Header: reservationHeader(task)}
	reserved, err := prepareTestReservation(ctx, f.mailbox, reservation)
	require.NoError(t, err)
	assignment := &Assignment{Header: reservation.Header}
	assignment.Node = "node-a"
	assigned, err := f.mailbox.PrepareAssignmentOnReservation(ctx, assignment, reserved)
	require.NoError(t, err)

	slot := &SlotNotice{Header: reservationHeader(dispatch)}
	slot.Node = assignment.Node
	idle, err := f.mailbox.PrepareSlotNotice(ctx, slot, "")
	require.NoError(t, err)
	slot.Sequence, slot.TaskBranch, slot.AssignmentOID = 1, task, assigned
	active, err := f.mailbox.PrepareSlotNotice(ctx, slot, idle)
	require.NoError(t, err)
	slot.Sequence = 2
	foreign, err := f.mailbox.PrepareSlotNotice(ctx, slot, idle)
	require.NoError(t, err)
	require.NoError(t, f.git.PushCreateAtomic(ctx, f.endpoint, []gitx.CreateRef{
		{Branch: task, OID: reserved}, {Branch: dispatch, OID: foreign},
	}))
	activation := Activation{TaskBranch: task, ReservationOID: reserved, AssignmentOID: assigned,
		SlotBranch: dispatch, SlotOldOID: idle, SlotNewOID: active}
	err = f.mailbox.ActivateReserved(ctx, activation)
	require.ErrorIs(t, err, gitx.ErrLeaseRejected)
	var pushError *messagePushError
	require.ErrorAs(t, err, &pushError)
	require.Equal(t, pushNotLanded, pushError.resolution)
	require.Equal(t, assigned, pushError.oid)
	require.Equal(t, reserved, remoteChoreographyOID(t, f, task))
	require.Equal(t, foreign, remoteChoreographyOID(t, f, dispatch))

	require.NoError(t, f.git.PushAtomicAdvances(ctx, f.endpoint, []gitx.BranchAdvance{
		{Branch: dispatch, ExpectedOld: foreign, OID: idle},
	}))
	transport := &choreographyAtomicUnknownTransport{transportx: f.mailbox.remote}
	f.mailbox.remote = transport
	err = f.mailbox.ActivateReserved(ctx, activation)
	require.ErrorIs(t, err, gitx.ErrPushUnknown)
	require.ErrorAs(t, err, &pushError)
	require.Equal(t, pushUnknown, pushError.resolution)
	require.Equal(t, assigned, pushError.oid)
	require.Equal(t, 1, transport.calls)
	require.Equal(t, reserved, remoteChoreographyOID(t, f, task))
	require.Equal(t, idle, remoteChoreographyOID(t, f, dispatch))

	require.NoError(t, f.mailbox.ActivateReserved(ctx, activation))
	require.Equal(t, assigned, remoteChoreographyOID(t, f, task))
	require.Equal(t, active, remoteChoreographyOID(t, f, dispatch))
}
