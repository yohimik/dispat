// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	choreographyTaskLedgerTipsErrorsPrior  = "prior-tip"
	choreographyTaskLedgerTipsErrorsNext   = "next-tip"
	choreographyTaskLedgerTipsErrorsPickup = "pickup"
	choreographyTaskLedgerTipsErrorsKind   = "no-such-kind"
)

func TestChoreographyTaskLedgerTipsErrorsRefuseAnotherTip(t *testing.T) {
	prior, next := choreographyTaskLedgerTipsErrorsPrior, choreographyTaskLedgerTipsErrorsNext
	tests := []struct {
		name  string
		event ChoreographyEvent
	}{
		{name: "offer from another tip", event: ChoreographyEvent{Kind: ChoreographyAssignmentOffered,
			PriorTaskOID: next, TaskOID: next}},
		{name: "pickup ack that moves the tip", event: ChoreographyEvent{Kind: ChoreographyAckAccepted,
			PickupID: choreographyTaskLedgerTipsErrorsPickup, ResultReceiptOID: next, PriorTaskOID: prior, TaskOID: next}},
		{name: "ack that keeps the tip", event: ChoreographyEvent{Kind: ChoreographyAckAccepted,
			PriorTaskOID: prior, TaskOID: prior}},
		{name: "pickup result that moves the tip", event: ChoreographyEvent{Kind: ChoreographyResultAccepted,
			PickupID: choreographyTaskLedgerTipsErrorsPickup, PriorTaskOID: prior, TaskOID: next}},
		{name: "result that keeps the tip", event: ChoreographyEvent{Kind: ChoreographyResultAccepted,
			PriorTaskOID: prior, TaskOID: prior}},
		{name: "frame ready on another tip", event: ChoreographyEvent{Kind: ChoreographyFrameReady, TaskOID: next}},
		{name: "unknown kind", event: ChoreographyEvent{Kind: choreographyTaskLedgerTipsErrorsKind, TaskOID: prior}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tip, err := choreographySignedTaskTipTransition(prior, test.event)
			require.ErrorContains(t, err, choreographyTaskLedgerEventError)
			require.Empty(t, tip)
		})
	}
	tip, err := choreographySignedTaskTipTransition(prior, ChoreographyEvent{Kind: ChoreographyAckAccepted,
		PickupID: choreographyTaskLedgerTipsErrorsPickup, ResultReceiptOID: next, PriorTaskOID: prior, TaskOID: prior})
	require.NoError(t, err)
	require.Equal(t, prior, tip, "a pickup ack settles without moving the task ref")
}
