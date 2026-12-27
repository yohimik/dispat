// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestColdAssignmentRequiresItsSignedBootstrapAndReservation(t *testing.T) {
	f, persist, binding, spec := newChoreographyLedgerFixture(t)
	ctx := t.Context()
	canonical := persist.opts.BootstrapOID
	header := Header{Protocol: ChoreographyProtocolVersion, Kind: spec.Kind, Run: binding.Run,
		PlanDigest: binding.PlanDigest, Task: spec.Task, Attempt: 1, Generation: binding.Generation,
		Branch: spec.Branch, IssuedAt: "2026-01-01T00:00:00Z"}
	exactReservation := Reservation{Header: header, BootstrapOID: canonical, MaxAttempts: spec.EffectiveMaxAttempts()}
	header.Node = "node-a"
	exactAssignment := Assignment{Header: header, BootstrapOID: canonical, GraphRootOID: persist.opts.GraphRootOID,
		GraphDigest: binding.GraphDigest, Weight: spec.Weight}
	foreign, err := NewSigner("another reservation signer")
	require.NoError(t, err)

	for _, test := range []struct {
		name        string
		reservation func(*Reservation)
		assignment  func(*Assignment)
		parents     []string
		signer      *Signer
		badDocument bool
		want        RejectReason
	}{
		{name: "reservation detached from bootstrap", parents: []string{}, want: ReasonChain},
		{name: "reservation names a different bootstrap", reservation: func(r *Reservation) {
			r.BootstrapOID = persist.opts.GraphRootOID
		}, want: ReasonChain},
		{name: "reservation signed by another coordinator", signer: foreign, want: ReasonSignature},
		{name: "reservation signed with an invalid document", badDocument: true, want: ReasonUnreadable},
		{name: "assignment names a different bootstrap", assignment: func(a *Assignment) {
			a.BootstrapOID = persist.opts.GraphRootOID
		}, want: ReasonChain},
		{name: "assignment exceeds the signed attempt limit", reservation: func(r *Reservation) {
			r.MaxAttempts = 1
		}, assignment: func(a *Assignment) { a.Attempt = 2 }, want: ReasonChain},
		{name: "exact signed reservation and bootstrap", want: ReasonAccepted},
	} {
		t.Run(test.name, func(t *testing.T) {
			reservation, assignment := exactReservation, exactAssignment
			if test.reservation != nil {
				test.reservation(&reservation)
			}
			if test.assignment != nil {
				test.assignment(&assignment)
			}
			document, err := json.Marshal(reservation)
			require.NoError(t, err)
			if test.badDocument {
				document = []byte(`["reservation"]`)
			}
			parents := test.parents
			if parents == nil {
				parents = []string{canonical}
			}
			signer := f.signer
			if test.signer != nil {
				signer = test.signer
			}
			reservationOID, err := formatMessageCommit(ctx, f.git, signer, MessageReservation, document, parents, nil)
			require.NoError(t, err)
			assignmentOID, err := f.mailbox.PrepareAssignmentOnReservation(ctx, &assignment, reservationOID)
			require.NoError(t, err)
			fixtureBranch := "carried-reservation-test-" + FormatRunID()
			_, err = f.mailbox.Offer(ctx, fixtureBranch, assignmentOID)
			require.NoError(t, err)
			cold := f.second(t).mailbox
			tip, err := cold.Reread(ctx, fixtureBranch)
			require.NoError(t, err)
			view, err := cold.OpenCarriedAssignment(ctx, tip.OID, 1<<20)
			if test.want == ReasonAccepted {
				require.NoError(t, err)
				require.Equal(t, exactAssignment, view.Assignment)
				return
			}
			require.Equal(t, test.want, RejectionReason(err), "%v", err)
			require.Nil(t, view)
		})
	}
}
