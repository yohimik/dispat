// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	choreographyPickupSettlementErrorsPickup = "pickup-identity"
	choreographyPickupSettlementErrorsClaim  = "claim-oid"
	choreographyPickupSettlementErrorsResult = "result-oid"
	choreographyPickupSettlementErrorsNode   = "node-a"
	choreographyPickupSettlementErrorsOther  = "other-tip"
	choreographyPickupSettlementErrorsAfter  = 1
)

func TestChoreographyPickupSettlementErrorsRefuseAnotherTip(t *testing.T) {
	fixture, persist, binding, spec := newChoreographyLedgerFixture(t)
	head, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	valid := ChoreographyPickupSettlement{ChoreographyDecision: ChoreographyDecision{ChoreographyRunBinding: binding,
		Task: spec.Task, Branch: spec.Branch, Attempt: 1, Node: choreographyPickupSettlementErrorsNode,
		ResultOID: choreographyPickupSettlementErrorsResult}, PickupID: choreographyPickupSettlementErrorsPickup,
		ClaimOID: choreographyPickupSettlementErrorsClaim, TaskOID: spec.ReservationOID,
		Budget: spec.Budget, Weight: spec.Weight}
	otherTip := valid
	otherTip.TaskOID = choreographyPickupSettlementErrorsOther
	otherBudget := valid
	otherBudget.Budget = choreographyPickupSettlementErrorsOther
	tests := []struct {
		name       string
		settlement ChoreographyPickupSettlement
		failing    string
		after      int
		want       error
		message    string
	}{
		{name: "incomplete settlement", message: choreographyPickupSettlementInvalidError},
		{name: "another budget", settlement: otherBudget, message: choreographyPickupSettlementInvalidError},
		{name: "task ref elsewhere", settlement: otherTip, message: choreographyPickupSettlementInvalidError},
		{name: "unreadable task ref", settlement: valid, failing: choreographyGitErrorsListing,
			want: choreographyGitErrorsRemoteCause},
		{name: "unreadable ledger", settlement: valid, failing: choreographyGitErrorsListing,
			after: choreographyPickupSettlementErrorsAfter, want: choreographyGitErrorsRemoteCause},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if test.failing != "" {
				choreographyGitErrorsInstall(t, persist, test.failing, test.after)
			}
			cursor, err := persist.PersistPickupSettlement(t.Context(), test.settlement)
			if test.want != nil {
				require.ErrorIs(t, err, test.want)
			} else {
				require.ErrorContains(t, err, test.message)
			}
			require.Zero(t, cursor)
		})
	}
	require.Equal(t, head.OID, remoteChoreographyOID(t, fixture, persist.opts.Ledger.Branch))
	after, err := persist.LedgerHead(t.Context())
	require.NoError(t, err)
	require.Equal(t, head, after)
}
