// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	choreographyDrainPersistErrorsPlatform = "linux/amd64"
	choreographyDrainPersistErrorsStale    = "stale-ledger-oid"
)

func choreographyDrainPersistErrorsProposal(s *choreographyMembershipErrorsSetup, node, authority, request,
	expected string) ChoreographyDrainProposal {
	f := s.graph
	return ChoreographyDrainProposal{ChoreographyRunBinding: f.binding,
		BootstrapOID: f.bootstrap, GraphRootOID: f.root, Node: node,
		CapacityAuthorityID: authority, MembershipEpochOID: f.complete,
		ExpectedLedgerOID: expected, RequestID: request}
}

func choreographyDrainPersistErrorsMember(node, authority string) ChoreographyRuntimeNode {
	return ChoreographyRuntimeNode{Name: node, Platform: choreographyDrainPersistErrorsPlatform,
		Capacity: choreographyMembershipErrorsCapacity, AuthorityID: authority}
}

func TestChoreographyDrainPersistErrorsRefuseAnotherIdentity(t *testing.T) {
	s := newChoreographyMembershipErrorsSetup(t)
	complete := s.graph.complete
	peer := choreographyDrainPersistErrorsMember(choreographyMembershipErrorsPeer, choreographyMembershipErrorsPeerAuthority)
	valid := choreographyDrainPersistErrorsProposal(s, peer.Name, peer.AuthorityID, "peer-stop", complete)
	first := peer
	first.First = true
	stranger := choreographyDrainPersistErrorsMember(choreographyMembershipErrorsStranger,
		choreographyMembershipErrorsPeerAuthority)
	tests := []struct {
		name     string
		proposal ChoreographyDrainProposal
		member   ChoreographyRuntimeNode
		want     string
	}{
		{name: "incomplete proposal", proposal: ChoreographyDrainProposal{}, member: peer, want: "execution:"},
		{name: "another member", proposal: valid,
			member: choreographyDrainPersistErrorsMember(choreographyMembershipErrorsLate, peer.AuthorityID),
			want:   choreographyDrainPersistIdentityError},
		{name: "the first node", proposal: valid, member: first, want: choreographyDrainPersistIdentityError},
		{name: "node outside the policy", proposal: choreographyDrainPersistErrorsProposal(s, stranger.Name,
			stranger.AuthorityID, "stranger-stop", complete), member: stranger, want: choreographyDrainIdentityError},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			receipt, err := s.persist.PersistDrain(t.Context(), test.proposal, test.member)
			require.ErrorContains(t, err, test.want)
			require.False(t, receipt.Accepted)
			require.Equal(t, complete, s.ledgerTip(t))
		})
	}
	t.Run("unreadable ledger", func(t *testing.T) {
		choreographyGitErrorsInstall(t, s.persist, choreographyGitErrorsListing, choreographyGitErrorsNoEarlyCalls)
		_, err := s.persist.PersistDrain(t.Context(), valid, peer)
		require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	})
	t.Run("lost push", func(t *testing.T) {
		choreographyGitErrorsInstall(t, s.persist, choreographyGitErrorsAtomicPush, choreographyGitErrorsNoEarlyCalls)
		_, err := s.persist.PersistDrain(t.Context(), valid, peer)
		require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
		require.Equal(t, complete, s.ledgerTip(t))
	})
}

func TestChoreographyDrainPersistErrorsRefusalsNameTheirReason(t *testing.T) {
	s := newChoreographyMembershipErrorsSetup(t)
	complete := s.graph.complete
	peer := choreographyDrainPersistErrorsMember(choreographyMembershipErrorsPeer, choreographyMembershipErrorsPeerAuthority)
	stale := choreographyDrainPersistErrorsProposal(s, peer.Name, peer.AuthorityID, "peer-stale",
		choreographyDrainPersistErrorsStale)
	refused, err := s.persist.PersistDrain(t.Context(), stale, peer)
	require.NoError(t, err)
	require.True(t, refused.Refused)
	require.Equal(t, choreographyDrainRefusalStale, refused.Reason)
	require.Equal(t, complete, s.ledgerTip(t))

	drain := choreographyDrainPersistErrorsProposal(s, peer.Name, peer.AuthorityID, "peer-stop", complete)
	accepted, err := s.persist.PersistDrain(t.Context(), drain, peer)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	again := choreographyDrainPersistErrorsProposal(s, peer.Name, peer.AuthorityID, "peer-stop-again",
		accepted.Cursor.OID)
	refused, err = s.persist.PersistDrain(t.Context(), again, peer)
	require.NoError(t, err)
	require.Equal(t, choreographyDrainRefusalAlready, refused.Reason)

	stop, err := s.persist.StopClaims(t.Context())
	require.NoError(t, err)
	late := choreographyDrainPersistErrorsMember(choreographyMembershipErrorsLate, choreographyMembershipErrorsLateAuthority)
	afterStop := choreographyDrainPersistErrorsProposal(s, late.Name, late.AuthorityID, "late-stop", stop.OID)
	require.NoError(t, SignChoreographyDrainProposal(&afterStop, s.late))
	refused, err = s.persist.PersistDrain(t.Context(), afterStop, late)
	require.NoError(t, err)
	require.Equal(t, choreographyDrainRefusalStopping, refused.Reason)
	require.Equal(t, stop.OID, s.ledgerTip(t), "a refused drain appends nothing")
}
