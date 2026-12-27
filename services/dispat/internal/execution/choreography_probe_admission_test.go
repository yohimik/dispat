// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const probeAdmissionTestNode = "node-a"

func landProbeAdmissionClaim(t *testing.T, fixture *probeLockFixture, claim Claim) string {
	t.Helper()
	reply := fixture.replies[probeAdmissionTestNode]
	document, err := json.Marshal(claim)
	require.NoError(t, err)
	oid, err := fixture.mailboxes[reply.Node].mailbox.Advance(t.Context(), reply.Branch,
		reply.AssignmentOID, MessageClaim, document, nil)
	require.NoError(t, err)
	return oid
}

func TestProbeReplyResumesLandedClaimAfterResultPushRefusal(t *testing.T) {
	fixture := newProbeLockFixture(t, probeAdmissionTestNode)
	reply := fixture.replies[probeAdmissionTestNode]
	coordinator := fixture.coordinator
	mailbox := fixture.mailboxes[reply.Node]
	claimOID := landProbeAdmissionClaim(t, fixture, Claim{
		Header: coordinator.probeHeader(reply), Assignment: reply.AssignmentOID})
	coordinator.recordOwnedRef(t.Context(), ownedRefStep{node: reply.Node, branch: reply.Branch,
		oid: claimOID, parent: reply.AssignmentOID})
	wake, stopWaiting := coordinator.watchProbeReply(reply.Node, reply.Branch)
	defer stopWaiting()

	mailbox.mailbox.remote = &faultyTransport{LocalGitx: mailbox.git, answer: gitx.ErrRemoteRefused}
	receipt, err := coordinator.AcceptProbeReply(t.Context(), reply)
	mailbox.mailbox.remote = mailbox.git
	require.ErrorIs(t, err, gitx.ErrRemoteRefused)
	require.Empty(t, receipt)
	require.Equal(t, claimOID, remoteChoreographyOID(t, mailbox, reply.Branch))
	require.Equal(t, claimOID, coordinator.owned[reply.Node][0].ExpectedOld)
	select {
	case <-wake:
		t.Fatal("an undelivered probe result woke its waiter")
	default:
	}

	receipt, err = coordinator.AcceptProbeReply(t.Context(), reply)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)
	require.Equal(t, MessageResult, receipt.Kind)
	head, err := mailbox.mailbox.Reread(t.Context(), reply.Branch)
	require.NoError(t, err)
	require.Equal(t, receipt.OID, head.OID)
	result, err := mailbox.mailbox.Inspect(t.Context(), head)
	require.NoError(t, err)
	require.Equal(t, claimOID, result.PreviousOID, "a retry completes the same landed claim")
	require.Equal(t, receipt.OID, coordinator.owned[reply.Node][0].ExpectedOld)
	select {
	case <-wake:
	default:
		t.Fatal("the persisted probe result did not wake its waiter")
	}
}

func TestProbeReplyRejectsStaleOrConflictingAdmission(t *testing.T) {
	const (
		foreignNode   = "other-node"
		foreignPin    = "rotated-pin"
		ownershipLoss = "the release lock was replaced"
		capacityDelta = 1
	)
	for _, test := range []struct {
		name     string
		prepare  func(*testing.T, *probeLockFixture, *ChoreographyProbeReply) string
		wantText string
	}{
		{name: "release ownership lost", wantText: ownershipLoss,
			prepare: func(_ *testing.T, fixture *probeLockFixture, reply *ChoreographyProbeReply) string {
				fixture.coordinator.UseOwnership(NewOwnershipGate(reply.Run, func(context.Context) error {
					return errors.New(ownershipLoss)
				}, zerolog.Nop()))
				return reply.AssignmentOID
			}},
		{name: "offered assignment pins another return certificate", wantText: choreographyProbeAssignmentMismatchError,
			prepare: func(_ *testing.T, fixture *probeLockFixture, reply *ChoreographyProbeReply) string {
				fixture.coordinator.ReturnCertSHA256 = foreignPin
				return reply.AssignmentOID
			}},
		{name: "landed claim has another assignment parent", wantText: choreographyProbeClaimMismatchError,
			prepare: func(t *testing.T, fixture *probeLockFixture, reply *ChoreographyProbeReply) string {
				claimOID := landProbeAdmissionClaim(t, fixture, Claim{
					Header: fixture.coordinator.probeHeader(*reply), Assignment: reply.AssignmentOID})
				reply.AssignmentOID = claimOID
				return claimOID
			}},
		{name: "landed claim document names another node", wantText: choreographyProbeClaimDocumentMismatchError,
			prepare: func(t *testing.T, fixture *probeLockFixture, reply *ChoreographyProbeReply) string {
				claim := Claim{Header: fixture.coordinator.probeHeader(*reply), Assignment: reply.AssignmentOID}
				claim.Node = foreignNode
				return landProbeAdmissionClaim(t, fixture, claim)
			}},
		{name: "persisted result has a different report", wantText: choreographyProbeResultMismatchError,
			prepare: func(t *testing.T, fixture *probeLockFixture, reply *ChoreographyProbeReply) string {
				receipt, err := fixture.coordinator.AcceptProbeReply(t.Context(), *reply)
				require.NoError(t, err)
				reply.Report.Capacity += capacityDelta
				return receipt.OID
			}},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newProbeLockFixture(t, probeAdmissionTestNode)
			reply := fixture.replies[probeAdmissionTestNode]
			tip := test.prepare(t, fixture, &reply)
			wake, stopWaiting := fixture.coordinator.watchProbeReply(reply.Node, reply.Branch)
			defer stopWaiting()

			receipt, err := fixture.coordinator.AcceptProbeReply(t.Context(), reply)
			require.ErrorContains(t, err, test.wantText)
			require.Empty(t, receipt)
			require.Equal(t, tip, remoteChoreographyOID(t, fixture.mailboxes[reply.Node], reply.Branch))
			select {
			case <-wake:
				t.Fatal("a refused probe reply woke its waiter")
			default:
			}
		})
	}
}
