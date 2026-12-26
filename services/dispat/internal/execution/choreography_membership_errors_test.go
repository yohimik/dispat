// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

const (
	choreographyMembershipErrorsAdmissionSeconds = 3600
	choreographyMembershipErrorsMaxPackBytes     = 1 << 20
	choreographyMembershipErrorsLate             = "late"
	choreographyMembershipErrorsLater            = "later"
	choreographyMembershipErrorsPeer             = "peer"
	choreographyMembershipErrorsStranger         = "stranger"
	choreographyMembershipErrorsOther            = "other"
	choreographyMembershipErrorsLateAuthority    = "22222222222222222222222222222222"
	choreographyMembershipErrorsLaterAuthority   = "33333333333333333333333333333333"
	choreographyMembershipErrorsPeerAuthority    = "11111111111111111111111111111111"
	choreographyMembershipErrorsCapacity         = 1
	choreographyMembershipErrorsForgedSignature  = "forged-shared-token"
)

// choreographyMembershipErrorsSetup is a first node's persistence of a
// complete graph whose policy admits two keyed late joiners and one peer.
type choreographyMembershipErrorsSetup struct {
	graph   graphCarrierFixture
	persist *GitChoreographyPersist
	late    ed25519.PrivateKey
	later   ed25519.PrivateKey
}

func newChoreographyMembershipErrorsSetup(t *testing.T) *choreographyMembershipErrorsSetup {
	t.Helper()
	f := newCompleteGraphCarrierFixture(t)
	latePublic, latePrivate, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	laterPublic, laterPrivate, err := ed25519.GenerateKey(rand.Reader)
	require.NoError(t, err)
	policy := ChoreographyJoinPolicy{AdmissionDurationSeconds: choreographyMembershipErrorsAdmissionSeconds,
		Authorized: []ChoreographyAuthorizedNode{
			{Name: choreographyMembershipErrorsLate, CoordinationEndpoint: f.endpoint.endpoint,
				IdentityPublicKey: base64.RawURLEncoding.EncodeToString(latePublic), LateJoin: true},
			{Name: choreographyMembershipErrorsLater, CoordinationEndpoint: f.endpoint.endpoint,
				IdentityPublicKey: base64.RawURLEncoding.EncodeToString(laterPublic), LateJoin: true},
			{Name: choreographyMembershipErrorsPeer, CoordinationEndpoint: f.endpoint.endpoint}}}
	require.NoError(t, policy.Validate(f.endpoint.endpoint))
	persist, err := NewGitChoreographyPersist(GitChoreographyOptions{
		Binding: f.binding, Mailbox: f.endpoint.mailbox, Ledger: ChoreographyLedgerReservation{
			Branch: FormatChoreographyLedgerBranch(f.binding.Run), OID: f.ledgerRoot},
		BootstrapOID: f.bootstrap, GraphRootOID: f.root, InitializationCompleteOID: f.complete,
		Tasks: f.carrier.Tasks, Templates: f.carrier.Templates, JoinPolicy: policy,
		AlgorithmVersion: ChoreographyGraphAlgorithmVersion, MaxPackBytes: choreographyMembershipErrorsMaxPackBytes,
		VerifyFirst:  func(context.Context) error { return nil },
		VerifyResult: func(context.Context, ChoreographyResultProposal, Result, *gitx.LocalGitx) error { return nil },
	})
	require.NoError(t, err)
	return &choreographyMembershipErrorsSetup{graph: f, persist: persist, late: latePrivate, later: laterPrivate}
}

// join is a signed late join of node at the expected ledger tip.
func (s *choreographyMembershipErrorsSetup) join(t *testing.T, node, authority, request, expected string,
	key ed25519.PrivateKey) ChoreographyJoinProposal {
	t.Helper()
	f := s.graph
	proposal := ChoreographyJoinProposal{ChoreographyRunBinding: f.binding,
		BootstrapOID: f.bootstrap, GraphRootOID: f.root, AlgorithmVersion: ChoreographyGraphAlgorithmVersion,
		Node: node, Endpoint: f.endpoint.endpoint, RequestID: request, ExpectedLedgerOID: expected,
		Report: NodeReport{Protocol: ChoreographyProtocolVersion, Dispat: "same-build", OS: "linux", Arch: "amd64",
			Capacity: choreographyMembershipErrorsCapacity, AuthorityID: authority, GitVersion: "git"}}
	require.NoError(t, SignChoreographyJoinProposal(&proposal, key))
	return proposal
}

func (s *choreographyMembershipErrorsSetup) ledgerTip(t *testing.T) string {
	t.Helper()
	return remoteChoreographyOID(t, s.graph.endpoint, s.persist.opts.Ledger.Branch)
}

func TestChoreographyMembershipErrorsJoinRefusesWhatThePolicyDoesNotAdmit(t *testing.T) {
	s := newChoreographyMembershipErrorsSetup(t)
	complete := s.graph.complete
	valid := s.join(t, choreographyMembershipErrorsLate, choreographyMembershipErrorsLateAuthority,
		"join-late", complete, s.late)
	mutate := func(change func(*ChoreographyJoinProposal)) ChoreographyJoinProposal {
		proposal := valid
		change(&proposal)
		return proposal
	}
	tests := []struct {
		name     string
		proposal ChoreographyJoinProposal
		want     string
	}{
		{name: "incomplete proposal", proposal: ChoreographyJoinProposal{}, want: joinProposalIncompleteErrorMessage},
		{name: "another graph root", proposal: mutate(func(p *ChoreographyJoinProposal) {
			p.GraphRootOID = choreographyMembershipErrorsOther
		}), want: choreographyJoinRequestMismatchErrorMessage},
		{name: "node outside the policy", proposal: mutate(func(p *ChoreographyJoinProposal) {
			p.Node = choreographyMembershipErrorsStranger
		}), want: choreographyJoinPolicyMismatchErrorMessage},
		{name: "another endpoint", proposal: mutate(func(p *ChoreographyJoinProposal) {
			p.Endpoint = choreographyMembershipErrorsOther
		}), want: choreographyJoinPolicyMismatchErrorMessage},
		{name: "unsigned identity", proposal: mutate(func(p *ChoreographyJoinProposal) {
			p.IdentitySignature = choreographyMembershipErrorsForgedSignature
		}), want: "execution:"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			receipt, err := s.persist.PersistJoin(t.Context(), test.proposal)
			require.ErrorContains(t, err, test.want)
			require.False(t, receipt.Accepted)
			require.Equal(t, complete, s.ledgerTip(t))
		})
	}
	t.Run("unreadable ledger", func(t *testing.T) {
		choreographyGitErrorsInstall(t, s.persist, choreographyGitErrorsListing, choreographyGitErrorsNoEarlyCalls)
		_, err := s.persist.PersistJoin(t.Context(), valid)
		require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	})
	t.Run("lost push", func(t *testing.T) {
		choreographyGitErrorsInstall(t, s.persist, choreographyGitErrorsAtomicPush, choreographyGitErrorsNoEarlyCalls)
		_, err := s.persist.PersistJoin(t.Context(), valid)
		require.ErrorIs(t, err, choreographyGitErrorsRemoteCause)
	})
}

func TestChoreographyMembershipErrorsJoinRefusalsNameTheirReason(t *testing.T) {
	s := newChoreographyMembershipErrorsSetup(t)
	complete := s.graph.complete
	stale := s.join(t, choreographyMembershipErrorsLate, choreographyMembershipErrorsLateAuthority,
		"join-late-stale", choreographyMembershipErrorsOther, s.late)
	refused, err := s.persist.PersistJoin(t.Context(), stale)
	require.NoError(t, err)
	require.True(t, refused.Refused)
	require.Equal(t, choreographyJoinRefusalStale, refused.Reason)
	require.Equal(t, complete, s.ledgerTip(t))

	join := s.join(t, choreographyMembershipErrorsLate, choreographyMembershipErrorsLateAuthority,
		"join-late", complete, s.late)
	accepted, err := s.persist.PersistJoin(t.Context(), join)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	replayed, err := s.persist.PersistJoin(t.Context(), join)
	require.NoError(t, err)
	require.Equal(t, accepted.Cursor, replayed.Cursor, "a retried join answers its durable receipt")

	replacement := s.join(t, choreographyMembershipErrorsLate, choreographyMembershipErrorsLaterAuthority,
		"join-late-replacement", accepted.Cursor.OID, s.late)
	refused, err = s.persist.PersistJoin(t.Context(), replacement)
	require.NoError(t, err)
	require.Equal(t, choreographyJoinRefusalAlreadyAdmitted, refused.Reason)

	stop, err := s.persist.StopClaims(t.Context())
	require.NoError(t, err)
	later := s.join(t, choreographyMembershipErrorsLater, choreographyMembershipErrorsLaterAuthority,
		"join-after-stop", stop.OID, s.later)
	refused, err = s.persist.PersistJoin(t.Context(), later)
	require.NoError(t, err)
	require.Equal(t, choreographyJoinRefusalStopping, refused.Reason)
	require.Equal(t, stop.OID, s.ledgerTip(t), "a refused join appends nothing")
}
