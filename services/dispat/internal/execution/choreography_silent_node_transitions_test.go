// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestChoreographySilentNodeRetainsAttemptAndTracksSignedReleaseAndReadiness(t *testing.T) {
	fixture, persist, binding, parent := newChoreographyLedgerFixtureWithSettings(t,
		choreographyLedgerFixtureSettings{AuthorityID: "0123456789abcdef0123456789abcdef", AdmissionSeconds: 2,
			Tasks: []ChoreographyTaskSpec{
				{Task: "parent:build", Package: "parent", Kind: KindBuild, Placement: PlacementOrchestrator},
				{Task: "other:build", Package: "other", Kind: KindBuild, Placement: PlacementOrchestrator},
				{Task: "child:build", Package: "child", Kind: KindBuild, Placement: PlacementOrchestrator,
					Predecessors: []string{"parent:build"}},
			}})
	clk, window := silentNodeFixtureClock(t, persist)
	broker := recoverSilentNodeFixture(t, persist, clk)
	other, child := persist.opts.Tasks[1], persist.opts.Tasks[2]
	claim, accepted := claimSilentNodeFixtureTask(t, broker, persist, parent)
	clk.Advance(window * 2)
	requireNoClaimDisposition(t, broker.ExpireUnclaimed(t.Context(), other.Task),
		choreographyNoClaimDispositionEligible)
	require.Equal(t, parent.Weight, broker.nodeUsed[claim.Node])

	cold, err := NewGitChoreographyPersist(persist.opts)
	require.NoError(t, err)
	broker = recoverSilentNodeFixture(t, cold, clk)
	clk.Advance(window * 2)
	requireNoClaimDisposition(t, broker.ExpireUnclaimed(t.Context(), other.Task),
		choreographyNoClaimDispositionEligible)
	result := acceptPackageFixtureResult(t, fixture, broker, binding, parent,
		accepted, claim, "liveness-parent-result", StatusSucceeded)
	resultAt := clk.Now()
	require.Equal(t, resultAt, broker.memberActivity[claim.Node].lastAcceptedAt)
	clk.Advance(window * 2)
	requireNoClaimDisposition(t, broker.ExpireUnclaimed(t.Context(), other.Task),
		choreographyNoClaimDispositionEligible)
	require.NoError(t, broker.DecideAttempt(t.Context(), ChoreographyDecision{
		ChoreographyRunBinding: binding, Task: parent.Task, Branch: parent.Branch,
		Attempt: claim.Attempt, Node: claim.Node, ResultOID: result.OID, Succeeded: true}))
	require.Zero(t, broker.nodeUsed[claim.Node])

	clk.Advance(window - time.Nanosecond)
	requireNoClaimDisposition(t, broker.ExpireUnclaimed(t.Context(), other.Task),
		choreographyNoClaimDispositionEligible)
	clk.Advance(time.Nanosecond)
	require.NoError(t, broker.ExpireUnclaimed(t.Context(), other.Task))
	require.ErrorContains(t, broker.ExpireUnclaimed(t.Context(), child.Task), "1 predecessor edges remain")
	require.NoError(t, broker.SettleTaskPackage(t.Context(), ChoreographyTaskPackageSettlement{TaskID: parent.Task}))
	clk.Advance(window - time.Nanosecond)
	requireNoClaimDisposition(t, broker.ExpireUnclaimed(t.Context(), child.Task),
		choreographyNoClaimDispositionEligible)
	clk.Advance(time.Nanosecond)
	require.NoError(t, broker.ExpireUnclaimed(t.Context(), child.Task))
	require.Equal(t, resultAt, broker.memberActivity[claim.Node].lastAcceptedAt,
		"settling a package or releasing a charge does not change the node's activity")
}

func TestChoreographySilentNodeActivityIsOnlyFreshSignedClaimResultOrAck(t *testing.T) {
	fixture, persist, binding, build := newChoreographyLedgerFixtureWithSettings(t,
		choreographyLedgerFixtureSettings{AuthorityID: "0123456789abcdef0123456789abcdef", AdmissionSeconds: 2,
			Tasks: []ChoreographyTaskSpec{
				{Task: "build", Package: "main", Kind: KindBuild, Placement: PlacementOrchestrator},
				{Task: "cancel", Package: "other", Kind: KindBuild, Placement: PlacementOrchestrator},
			}})
	clk, _ := silentNodeFixtureClock(t, persist)
	broker := recoverSilentNodeFixture(t, persist, clk)
	claim, accepted := claimSilentNodeFixtureTask(t, broker, persist, build)
	claimAt := clk.Now()
	require.Equal(t, claimAt, broker.memberActivity[claim.Node].lastAcceptedAt)
	clk.Advance(time.Second)
	replayed, err := broker.AcceptClaim(t.Context(), claim)
	require.NoError(t, err)
	require.Equal(t, accepted, replayed)
	require.Equal(t, claimAt, broker.memberActivity[claim.Node].lastAcceptedAt)

	value := Result{Header: Header{Protocol: ChoreographyProtocolVersion, Kind: build.Kind,
		Run: binding.Run, Generation: binding.Generation, PlanDigest: binding.PlanDigest,
		Task: build.Task, Attempt: claim.Attempt, Node: claim.Node, Branch: build.Branch},
		Assignment: accepted.OID, Status: StatusSucceeded}
	proposal, pack := prepareChoreographyFixturePickupResult(t, fixture,
		choreographyFixturePickupResult{Claim: claim, Accepted: accepted, Result: value, ProposalID: "liveness-result"})
	result, err := broker.AcceptResult(t.Context(), proposal, pack)
	require.NoError(t, err)
	resultAt := clk.Now()
	require.Equal(t, resultAt, broker.memberActivity[claim.Node].lastAcceptedAt)
	clk.Advance(time.Second)
	replayed, err = broker.AcceptResult(t.Context(), proposal, pack)
	require.NoError(t, err)
	require.Equal(t, result, replayed)
	require.Equal(t, resultAt, broker.memberActivity[claim.Node].lastAcceptedAt)
	require.NoError(t, broker.DecideAttempt(t.Context(), ChoreographyDecision{
		ChoreographyRunBinding: binding, Task: build.Task, Branch: build.Branch,
		Attempt: claim.Attempt, Node: claim.Node, ResultOID: result.OID, Succeeded: true}))

	cancelled := persist.opts.Tasks[1]
	claim, accepted = claimSilentNodeFixtureTask(t, broker, persist, cancelled)
	claimAt = clk.Now()
	clk.Advance(time.Second)
	cancelOID, err := broker.CancelClaim(t.Context(), ChoreographyCancellation{
		ChoreographyRunBinding: binding, Task: cancelled.Task, Branch: cancelled.Branch,
		Attempt: claim.Attempt, Node: claim.Node, AssignmentOID: accepted.AssignmentOID, ClaimOID: accepted.OID})
	require.NoError(t, err)
	require.Equal(t, claimAt, broker.memberActivity[claim.Node].lastAcceptedAt)
	ack := ChoreographyAckProposal{ChoreographyRunBinding: binding, Task: cancelled.Task,
		Branch: cancelled.Branch, Attempt: claim.Attempt, Node: claim.Node, AssignmentOID: accepted.AssignmentOID,
		CancelOID: cancelOID, ProposalID: "liveness-ack", Phase: PhaseAuthorizationWait}
	acknowledged, err := broker.AcceptAck(t.Context(), ack)
	require.NoError(t, err)
	ackAt := clk.Now()
	require.Equal(t, ackAt, broker.memberActivity[claim.Node].lastAcceptedAt)
	clk.Advance(time.Second)
	replayed, err = broker.AcceptAck(t.Context(), ack)
	require.NoError(t, err)
	require.Equal(t, acknowledged, replayed)
	require.Equal(t, ackAt, broker.memberActivity[claim.Node].lastAcceptedAt)
}

func claimSilentNodeFixtureTask(t *testing.T, broker *FirstNodeBroker, persist *GitChoreographyPersist,
	spec ChoreographyTaskSpec) (ChoreographyClaimProposal, ChoreographyReceipt) {
	t.Helper()
	claim := ChoreographyClaimProposal{ChoreographyRunBinding: persist.opts.Binding,
		Task: spec.Task, Attempt: 1, Node: "node-a", Branch: spec.Branch,
		ExpectedOID: spec.ReservationOID, InputsDigest: spec.InputsDigest,
		PickupID: NewChoreographyPickupID(), ProposalID: "liveness-claim-" + spec.Task}
	completeChoreographyFixtureClaim(t, persist, &claim)
	accepted, err := broker.AcceptClaim(t.Context(), claim)
	require.NoError(t, err)
	require.True(t, accepted.Accepted)
	return claim, accepted
}

func TestChoreographySilentNodeCapacityUpdateDoesNotRenewFirstAdmission(t *testing.T) {
	s, _, start := newChoreographyElapsedAdmissionFixture(t)
	clk, window := silentNodeFixtureClock(t, s.persist)
	broker := recoverSilentNodeFixture(t, s.persist, clk)
	clk.Advance(window / 2)
	join := s.join(t, choreographyMembershipErrorsLate, choreographyMembershipErrorsLateAuthority,
		"activity-first-admission", start.OID, s.late)
	receipt, err := broker.AdmitNode(t.Context(), join)
	require.NoError(t, err)
	require.True(t, receipt.Accepted)
	admittedAt := clk.Now()
	clk.Advance(window - time.Nanosecond)
	member := receipt.Member
	member.Capacity++
	// Exercise the signed membership event reader. This revision has no
	// API to request a capacity update from the serving first node.
	require.NoError(t, s.persist.persistAtomic(t.Context(), choreographyLedgerMutation{
		Identity: "activity-capacity-update", ExpectedLedgerOID: receipt.Cursor.OID,
		NewTaskOID: s.graph.root,
		Event: ChoreographyEvent{Kind: ChoreographyMemberCapacityChanged,
			Task: choreographyMembershipTaskID, TaskOID: s.graph.root,
			Node: member.Name, Member: &member, GraphRootOID: s.graph.root},
	}))
	page, err := s.persist.ReadEvents(t.Context(), receipt.Cursor, 2)
	require.NoError(t, err)
	require.Len(t, page.Events, 1)
	require.NoError(t, broker.replayEvent(page.Events[0]))
	require.Equal(t, member.Capacity, broker.nodeCaps[member.Name])
	require.Equal(t, admittedAt, broker.memberActivity[member.Name].admittedAt)
	require.True(t, broker.memberActivity[member.Name].lastAcceptedAt.IsZero())
	require.True(t, broker.budgetReleasedAt.IsZero())
	requireNoClaimDisposition(t, broker.ExpireUnclaimed(t.Context(), s.graph.spec.Task),
		choreographyNoClaimDispositionEligible)
	clk.Advance(time.Nanosecond)
	require.NoError(t, broker.ExpireUnclaimed(t.Context(), s.graph.spec.Task))
}

func TestChoreographySilentNodeContinuationRenewsOnlyAfterSignedSettlement(t *testing.T) {
	f := newSettlementTransactionFixture(t)
	clk, _ := silentNodeFixtureClock(t, f.persist)
	f.broker.mu.Lock()
	f.broker.clock = clk
	before := f.broker.memberActivity["node-a"].lastAcceptedAt
	f.broker.mu.Unlock()
	entry := f.continuationEntry(t)
	f.broker.mu.Lock()
	held := f.broker.memberActivity["node-a"].lastAcceptedAt
	f.broker.mu.Unlock()
	require.Equal(t, before, held)
	clk.Advance(time.Second)
	require.NoError(t, f.settle(t))
	claim := f.answer(t, entry)
	require.True(t, claim.Accepted)
	f.broker.mu.Lock()
	fresh := f.broker.memberActivity[claim.Node].lastAcceptedAt
	f.broker.mu.Unlock()
	require.Equal(t, clk.Now(), fresh)
	clk.Advance(time.Second)
	require.NoError(t, f.settle(t))
	f.broker.mu.Lock()
	replayed := f.broker.memberActivity[claim.Node].lastAcceptedAt
	f.broker.mu.Unlock()
	require.Equal(t, fresh, replayed)
}
