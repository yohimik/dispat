// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	choreographyLateFirstJoinStartUTC = "2000-01-01T00:00:00Z"
	choreographyLateFirstJoinNode     = "first"
	choreographyLateFirstJoinRequest  = "join-after-admission-window"
	choreographyLateFirstJoinDrain    = "drain-before-expiry"
	choreographyLateFirstJoinEvents   = 2
)

func TestChoreographyFirstJoinAfterAdmissionWindow(t *testing.T) {
	t.Run("active run", func(t *testing.T) {
		s, broker, start := newChoreographyElapsedAdmissionFixture(t)
		join := s.join(t, choreographyMembershipErrorsLate, choreographyMembershipErrorsLateAuthority,
			choreographyLateFirstJoinRequest, start.OID, s.late)
		joined, err := broker.AdmitNode(t.Context(), join)
		require.NoError(t, err)
		require.True(t, joined.Accepted, "signed first join was refused: %s", joined.Reason)
		require.Equal(t, join.Node, joined.Member.Name)
		require.Equal(t, joined.Cursor.OID, broker.memberEpoch[join.Node])
		require.Equal(t, joined.Cursor.OID, s.ledgerTip(t))
		page, err := s.persist.ReadEvents(t.Context(), start, choreographyLateFirstJoinEvents)
		require.NoError(t, err)
		require.Len(t, page.Events, 1)
		require.Equal(t, ChoreographyMemberJoined, page.Events[0].Kind)
		require.Equal(t, join.Node, page.Events[0].Node)
	})

	t.Run("expired task stays final", func(t *testing.T) {
		s, broker, start := newChoreographyElapsedAdmissionFixture(t)
		f := s.graph
		drained, err := broker.DrainNode(t.Context(), ChoreographyDrainProposal{
			ChoreographyRunBinding: f.binding, BootstrapOID: f.bootstrap, GraphRootOID: f.root,
			Node: choreographyMembershipErrorsPeer, CapacityAuthorityID: choreographyMembershipErrorsPeerAuthority,
			MembershipEpochOID: f.complete, ExpectedLedgerOID: start.OID, RequestID: choreographyLateFirstJoinDrain,
		})
		require.NoError(t, err)
		require.True(t, drained.Accepted)
		require.False(t, broker.IsEligibleNodeAdmitted(f.spec.Task))
		require.NoError(t, broker.ExpireUnclaimed(t.Context(), f.spec.Task))
		expiredOID := remoteChoreographyOID(t, f.endpoint, f.spec.Branch)
		require.NotEqual(t, f.taskRoot, expiredOID)
		join := s.join(t, choreographyMembershipErrorsLate, choreographyMembershipErrorsLateAuthority,
			choreographyLateFirstJoinRequest, s.ledgerTip(t), s.late)
		joined, err := broker.AdmitNode(t.Context(), join)
		require.NoError(t, err)
		require.True(t, joined.Accepted, "signed first join was refused: %s", joined.Reason)
		require.True(t, broker.IsEligibleNodeAdmitted(f.spec.Task))
		_, _, err = broker.ExpectedInputIdentity(f.spec.Task)
		require.Error(t, err, "the expired task never becomes ready again")
		require.Equal(t, expiredOID, remoteChoreographyOID(t, f.endpoint, f.spec.Branch))
		page, err := s.persist.ReadEvents(t.Context(), drained.Cursor, choreographyLateFirstJoinEvents)
		require.NoError(t, err)
		require.Len(t, page.Events, choreographyLateFirstJoinEvents)
		require.Equal(t, ChoreographyNoClaimExpired, page.Events[0].Kind)
		require.Equal(t, expiredOID, page.Events[0].TaskOID)
		require.Equal(t, ChoreographyMemberJoined, page.Events[1].Kind)
	})

	t.Run("signed stop and seal refuse first join", func(t *testing.T) {
		s, broker, _ := newChoreographyElapsedAdmissionFixture(t)
		assertRefused := func(cursor ChoreographyEventCursor) {
			t.Helper()
			join := s.join(t, choreographyMembershipErrorsLate, choreographyMembershipErrorsLateAuthority,
				choreographyLateFirstJoinRequest, cursor.OID, s.late)
			refused, err := s.persist.PersistJoin(t.Context(), join)
			require.NoError(t, err)
			require.True(t, refused.Refused)
			require.Equal(t, choreographyJoinRefusalStopping, refused.Reason)
			require.Equal(t, cursor, refused.Cursor)
			require.Equal(t, cursor.OID, s.ledgerTip(t))
		}
		stopped, err := broker.StopClaims(t.Context())
		require.NoError(t, err)
		assertRefused(stopped)
		sealed, err := s.persist.SealRun(t.Context(), choreographyCloseAbortedSeal)
		require.NoError(t, err)
		require.NotEqual(t, stopped, sealed)
		assertRefused(sealed)
	})
}

func newChoreographyElapsedAdmissionFixture(t *testing.T) (*choreographyMembershipErrorsSetup, *FirstNodeBroker, ChoreographyEventCursor) {
	t.Helper()
	s := newChoreographyMembershipErrorsSetup(t)
	f := s.graph
	deadline, err := choreographyExecutionDeadline(s.persist.opts.JoinPolicy, choreographyLateFirstJoinStartUTC)
	require.NoError(t, err)
	head, err := s.persist.LedgerHead(t.Context())
	require.NoError(t, err)
	require.Equal(t, f.complete, head.OID)
	// Publish an already elapsed execution window through the same signed ledger transaction as a live start.
	require.NoError(t, s.persist.persistAtomic(t.Context(), choreographyLedgerMutation{
		Identity: choreographyExecutionStartIdentityPrefix + f.root, ExpectedLedgerOID: head.OID,
		NewTaskOID: f.root,
		Event: ChoreographyEvent{Kind: ChoreographyExecutionStarted, Task: choreographyRunTaskID,
			TaskOID: f.root, GraphRootOID: f.root, ExecutionStartedUTC: choreographyLateFirstJoinStartUTC,
			AdmissionDeadlineUTC: deadline},
	}))
	_, roster, err := ReadChoreographyLedgerRoot(t.Context(), f.endpoint.mailbox, f.binding, f.bootstrap)
	require.NoError(t, err)
	capacities := make(map[string]int, len(roster.Nodes))
	for _, node := range roster.Nodes {
		capacities[node.Name] = node.Capacity
	}
	budgets := make(map[string]int, len(roster.Budgets))
	for _, budget := range roster.Budgets {
		budgets[budget.Name] = budget.Capacity
	}
	broker, err := RecoverFirstNodeBroker(t.Context(), FirstNodeBrokerOptions{
		Binding: f.binding, GraphRootOID: f.root, InitialMembershipEpochOID: f.complete,
		FirstNode: choreographyLateFirstJoinNode, Tasks: f.carrier.Tasks, Templates: f.carrier.Templates,
		Members: roster.Nodes, NodeCapacity: capacities, Budgets: budgets,
		JoinPolicy: s.persist.opts.JoinPolicy, Persist: s.persist,
	})
	require.NoError(t, err)
	require.Equal(t, deadline, broker.admissionDeadlineUTC)
	return s, broker, choreographyFixtureStartCursor(t, s.persist)
}
