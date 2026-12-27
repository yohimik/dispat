// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

func TestProbeAdmissionNeedsAnExactAuthenticChainBeforePublishingAReceipt(t *testing.T) {
	f := newProbeLockFixture(t, probeAdmissionTestNode)
	c := f.coordinator
	reply := f.replies[probeAdmissionTestNode]
	mail := f.mailboxes[reply.Node]
	ctx := t.Context()
	foreign, err := NewSigner("different probe signer")
	require.NoError(t, err)
	claimDoc, err := json.Marshal(Claim{Header: c.probeHeader(reply), Assignment: reply.AssignmentOID})
	require.NoError(t, err)
	resultDoc, err := json.Marshal(c.probeResult(reply))
	require.NoError(t, err)
	claim, err := mail.mailbox.commitMessage(ctx, MessageClaim, claimDoc, []string{reply.AssignmentOID}, nil)
	require.NoError(t, err)

	for _, test := range []struct {
		name, want string
		kind       MessageKind
		signer     *Signer
		document   []byte
		parent     string
		rejection  RejectReason
	}{
		{name: "result bypasses claim", want: choreographyProbeResultWithoutClaimError,
			kind: MessageResult, signer: mail.signer, document: resultDoc, parent: reply.AssignmentOID},
		{name: "claim belongs to another signer", kind: MessageClaim, signer: foreign,
			document: claimDoc, parent: reply.AssignmentOID, rejection: ReasonSignature},
		{name: "result belongs to another signer", kind: MessageResult, signer: foreign,
			document: resultDoc, parent: claim, rejection: ReasonSignature},
		{name: "probe already withdrawn", want: choreographyProbeNotOfferedError,
			kind: MessageCancel, signer: mail.signer, document: []byte(`{}`), parent: reply.AssignmentOID},
	} {
		t.Run(test.name, func(t *testing.T) {
			oid, err := formatMessageCommit(t.Context(), mail.git, test.signer, test.kind,
				test.document, []string{test.parent}, nil)
			require.NoError(t, err)
			fixtureTip := gitx.BranchAdvance{Branch: reply.Branch, ExpectedOld: reply.AssignmentOID, OID: oid}
			require.NoError(t, mail.git.PushAtomicAdvances(t.Context(), mail.endpoint, []gitx.BranchAdvance{fixtureTip}))
			t.Cleanup(func() {
				require.NoError(t, mail.git.PushAtomicAdvances(ctx, mail.endpoint, []gitx.BranchAdvance{
					{Branch: reply.Branch, ExpectedOld: oid, OID: reply.AssignmentOID},
				}))
			})
			wake, unwatch := c.watchProbeReply(reply.Node, reply.Branch)
			defer unwatch()
			receipt, err := c.AcceptProbeReply(t.Context(), reply)
			require.Error(t, err)
			if test.rejection != "" {
				require.Equal(t, test.rejection, RejectionReason(err))
			} else {
				require.EqualError(t, err, test.want)
			}
			require.Zero(t, receipt)
			require.Equal(t, oid, remoteChoreographyOID(t, mail, reply.Branch))
			require.Equal(t, reply.AssignmentOID, c.owned[reply.Node][0].ExpectedOld)
			select {
			case <-wake:
				t.Fatal("a refused probe cannot wake the waiter")
			default:
			}
		})
	}

	foreignRun := reply
	foreignRun.Generation = "prior-generation"
	receipt, err := c.AcceptProbeReply(ctx, foreignRun)
	require.EqualError(t, err, choreographyProbeWrongRunError)
	require.Zero(t, receipt)
	remote := mail.mailbox.remote
	readFailure := errors.New("probe listing interrupted")
	mail.mailbox.remote = &cleanupExactListingFailure{transportx: remote, branch: reply.Branch, err: readFailure}
	receipt, err = c.AcceptProbeReply(ctx, reply)
	require.ErrorIs(t, err, readFailure)
	require.Zero(t, receipt)
	mail.mailbox.remote = remote

	removed, err := mail.mailbox.Withdraw(ctx, reply.Branch, reply.AssignmentOID)
	require.NoError(t, err)
	require.True(t, removed)
	receipt, err = c.AcceptProbeReply(ctx, reply)
	require.EqualError(t, err, choreographyProbeMissingRefError)
	require.Zero(t, receipt)
	require.NoError(t, mail.git.PushCreate(ctx, mail.endpoint, reply.AssignmentOID, reply.Branch))
	exact, err := c.AcceptProbeReply(ctx, reply)
	require.NoError(t, err)
	require.True(t, exact.Accepted)
	require.Equal(t, exact.OID, remoteChoreographyOID(t, mail, reply.Branch))
}
