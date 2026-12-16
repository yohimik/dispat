// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	claimBindingPeerA      = "peer-a"
	claimBindingPeerB      = "peer-b"
	claimBindingAuthorityA = "11111111111111111111111111111111"
	claimBindingAuthorityB = "22222222222222222222222222222222"
)

// claimBindingFixture is a first node over a real ledger with three
// independent worker tasks and two peers.
type claimBindingFixture struct {
	persist *GitChoreographyPersist
	broker  *FirstNodeBroker
	opts    FirstNodeBrokerOptions
	binding ChoreographyRunBinding
	specs   map[string]ChoreographyTaskSpec
}

func newClaimBindingFixture(t testing.TB, protocol, budget int, tasks ...ChoreographyTaskSpec) claimBindingFixture {
	t.Helper()
	if len(tasks) == 0 {
		tasks = []ChoreographyTaskSpec{{Task: "a"}, {Task: "b"}, {Task: "c"}}
	}
	for index := range tasks {
		tasks[index].Placement = PlacementWorker
	}
	_, persist, binding, _ := newChoreographyLedgerFixtureWithSettings(t, choreographyLedgerFixtureSettings{
		AuthorityID: "0123456789abcdef0123456789abcdef", AdmissionSeconds: choreographyTestAdmissionSeconds,
		Tasks: tasks, Protocol: protocol, Capacity: budget})
	opts := FirstNodeBrokerOptions{Binding: binding, GraphRootOID: persist.opts.GraphRootOID,
		InitialMembershipEpochOID: persist.opts.InitializationCompleteOID,
		JoinPolicy:                persist.opts.JoinPolicy, FirstNode: "node-a",
		Tasks: persist.opts.Tasks, Templates: persist.opts.Templates,
		Members: []ChoreographyRuntimeNode{
			{Name: "node-a", First: true, Platform: "linux/amd64", Capacity: 1, AuthorityID: "0123456789abcdef0123456789abcdef"},
			{Name: claimBindingPeerA, Platform: "linux/amd64", Capacity: 2, AuthorityID: claimBindingAuthorityA},
			{Name: claimBindingPeerB, Platform: "linux/amd64", Capacity: 2, AuthorityID: claimBindingAuthorityB}},
		NodeCapacity: map[string]int{"node-a": 1, claimBindingPeerA: 2, claimBindingPeerB: 2},
		Budgets:      map[string]int{"build": budget},
		ResolveBindings: func(context.Context, string, string) (ChoreographyTaskBindings, error) {
			return ChoreographyTaskBindings{}, nil
		}, Persist: persist}
	broker, err := NewFirstNodeBroker(opts)
	require.NoError(t, err)
	_, err = broker.StartExecution(t.Context())
	require.NoError(t, err)
	specs := make(map[string]ChoreographyTaskSpec, len(persist.opts.Tasks))
	for _, spec := range persist.opts.Tasks {
		specs[spec.Task] = spec
	}
	return claimBindingFixture{persist: persist, broker: broker, opts: opts, binding: binding, specs: specs}
}

func (f claimBindingFixture) head(t testing.TB) ChoreographyEventCursor {
	t.Helper()
	head, err := f.persist.LedgerHead(t.Context())
	require.NoError(t, err)
	return head
}

// proposal is node's exact proposal of task, bound to the current head.
func (f claimBindingFixture) proposal(t testing.TB, node, task string) ChoreographyClaimProposal {
	t.Helper()
	spec := f.specs[task]
	authority := map[string]string{claimBindingPeerA: claimBindingAuthorityA, claimBindingPeerB: claimBindingAuthorityB}[node]
	bindingsDigest, err := DigestChoreographyTaskBindings(ChoreographyTaskBindings{})
	require.NoError(t, err)
	pickupID := NewChoreographyPickupID()
	return ChoreographyClaimProposal{ChoreographyRunBinding: f.binding, Task: task, Attempt: 1, Node: node,
		Branch: spec.Branch, ExpectedOID: f.broker.tasks[task].tip, ExpectedLedgerOID: f.head(t).OID,
		GraphRootOID: f.persist.opts.GraphRootOID, MembershipEpochOID: f.persist.opts.InitializationCompleteOID,
		CapacityAuthorityID: authority, PickupID: pickupID,
		LeaseIntentID: nodeSlotLeaseID(NodeSlotIntent{Run: f.binding.Run, Task: task, Attempt: 1, PickupID: pickupID}),
		LeaseWeight:   spec.Weight, InputsDigest: spec.InputsDigest, TemplateDigest: spec.TemplateDigest,
		Bindings: ChoreographyTaskBindings{}, BindingsDigest: bindingsDigest, ProposalID: node + "-" + task + "-" + pickupID}
}

func (f claimBindingFixture) accept(t testing.TB, p ChoreographyClaimProposal) ChoreographyReceipt {
	t.Helper()
	receipt, err := f.broker.AcceptClaim(t.Context(), p)
	require.NoError(t, err)
	return receipt
}

// TestClaimBindingAdmitsTwoNodesFromOneFeedPosition: two peers propose
// different ready tasks bound to the same head. Under protocol 5 both are
// admitted on their first proposal; the second claim's ledger parent is the
// first claim, and a restarted first node replays both.
func TestClaimBindingAdmitsTwoNodesFromOneFeedPosition(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 2)
	first := f.proposal(t, claimBindingPeerA, "a")
	second := f.proposal(t, claimBindingPeerB, "b")
	require.Equal(t, first.ExpectedLedgerOID, second.ExpectedLedgerOID)
	require.True(t, f.accept(t, first).Accepted)
	later := f.accept(t, second)
	require.True(t, later.Accepted, "refusal: %s", later.RefusalReason)
	require.Equal(t, 2, f.broker.used["build"])
	replayed := f.accept(t, second)
	require.True(t, replayed.Accepted, "a replayed accepted proposal returns its exact receipt")
	require.Equal(t, later.OID, replayed.OID)
	require.Equal(t, 2, f.broker.used["build"])

	restarted, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	page, err := restarted.ReadEvents(t.Context(), ChoreographyEventCursor{}, 8)
	require.NoError(t, err)
	require.Len(t, page.Events, 4)
	require.Equal(t, ChoreographyClaimAccepted, page.Events[3].Kind)
	opts := f.opts
	opts.Persist = restarted
	recovered, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	require.Equal(t, later.OID, recovered.tasks["b"].claim)
	require.Equal(t, 2, recovered.used["build"])

	strict := f.persist.opts
	strict.BootstrapProtocol = ChoreographyInterpretationProtocolVersion
	older, err := NewGitChoreographyPersist(strict)
	require.NoError(t, err)
	_, err = older.ReadEvents(t.Context(), ChoreographyEventCursor{}, 8)
	require.ErrorContains(t, err, choreographyClaimReplayIdentityError,
		"a reader of an earlier protocol rejects the ledger, which is why protocol 5 is signed")
}

// TestClaimBindingKeepsTheEarlierRuleUnderEarlierProtocols: the same two
// proposals under protocol 3 refuse the second as stale, as before.
func TestClaimBindingKeepsTheEarlierRuleUnderEarlierProtocols(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyProtocolVersion, 2)
	first := f.proposal(t, claimBindingPeerA, "a")
	second := f.proposal(t, claimBindingPeerB, "b")
	require.True(t, f.accept(t, first).Accepted)
	stale := f.accept(t, second)
	require.True(t, stale.Refused)
	require.Equal(t, ChoreographyRefusalStale, stale.RefusalReason)
}

// TestClaimBindingRefusesWhenTheTaskChanged: another node claims the same
// task after the read; the proposal is refused as stale with an exact fence,
// and the node's refreshed proposal is refused busy.
func TestClaimBindingRefusesWhenTheTaskChanged(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 2)
	winner := f.proposal(t, claimBindingPeerA, "a")
	loser := f.proposal(t, claimBindingPeerB, "a")
	require.True(t, f.accept(t, winner).Accepted)
	refused := f.accept(t, loser)
	require.True(t, refused.Refused)
	require.Equal(t, ChoreographyRefusalStale, refused.RefusalReason)
	require.Equal(t, f.head(t).OID, refused.FenceOID)
	require.NotEqual(t, loser.ExpectedLedgerOID, refused.FenceOID)
	again := f.accept(t, loser)
	require.True(t, again.Refused, "a refused proposal is never admitted later")
}

// TestClaimBindingRefusesWhenTheNodeMembershipChanged: a membership event of
// the proposing node after the read makes its proposal stale; one of another
// node does not.
func TestClaimBindingRefusesWhenTheNodeMembershipChanged(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 2)
	own := f.proposal(t, claimBindingPeerA, "a")
	other := f.proposal(t, claimBindingPeerB, "b")
	appendClaimBindingMembershipEvent(t, f, claimBindingPeerA)
	stale := f.accept(t, own)
	require.True(t, stale.Refused)
	require.Equal(t, ChoreographyRefusalStale, stale.RefusalReason)
	otherReceipt := f.accept(t, other)
	require.True(t, otherReceipt.Accepted, "another node's membership event is not a dependency: %s", otherReceipt.RefusalReason)
}

// TestClaimBindingRefusesAfterARunLevelEvent: run stopping after the read
// refuses the proposal as stale.
func TestClaimBindingRefusesAfterARunLevelEvent(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 2)
	proposal := f.proposal(t, claimBindingPeerA, "a")
	_, err := f.broker.StopClaims(t.Context())
	require.NoError(t, err)
	refused := f.accept(t, proposal)
	require.True(t, refused.Refused)
	require.NotEqual(t, ChoreographyRefusalCapacity, refused.RefusalReason)
	require.Nil(t, f.broker.tasks["a"].pickups[proposal.PickupID])
}

// appendClaimBindingMembershipEvent signs a membership event naming node;
// the broker's own membership state is left alone, so only the dependency
// mark can refuse the proposal.
func appendClaimBindingMembershipEvent(t testing.TB, f claimBindingFixture, node string) {
	t.Helper()
	require.NoError(t, f.persist.persistAtomic(t.Context(), choreographyLedgerMutation{
		Identity: "membership-" + node, NewTaskOID: f.persist.opts.GraphRootOID,
		Event: ChoreographyEvent{Kind: ChoreographyMemberCapacityChanged, Task: choreographyMembershipTaskID,
			Node: node, TaskOID: f.persist.opts.GraphRootOID}}))
}

// TestClaimBindingWritesACapacityRefusalAtALaterHead: with room for one
// claim, two proposals bound to one position admit exactly one; the other
// is refused for capacity with a written refusal, which a replay of the same
// proposal returns.
func TestClaimBindingWritesACapacityRefusalAtALaterHead(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 1)
	first := f.proposal(t, claimBindingPeerA, "a")
	second := f.proposal(t, claimBindingPeerB, "b")
	require.True(t, f.accept(t, first).Accepted)
	refused := f.accept(t, second)
	require.True(t, refused.Refused)
	require.Equal(t, ChoreographyRefusalCapacity, refused.RefusalReason)
	query, err := FormatClaimReceiptQuery(second)
	require.NoError(t, err)
	_, written := f.persist.refused[query.ProposalDigest]
	require.True(t, written, "a refusal no later ledger movement fences is written")
	replayed := f.accept(t, second)
	require.True(t, replayed.Refused)
	require.Equal(t, refused.FenceOID, replayed.FenceOID)
	require.Equal(t, 1, f.broker.used["build"])
}

// TestClaimBindingRefusesUnknownAndPreRestartPositions: a position of
// another ledger, or one from before the first node's restart, is refused.
func TestClaimBindingRefusesUnknownAndPreRestartPositions(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 2)
	foreign := f.proposal(t, claimBindingPeerA, "a")
	foreign.ExpectedLedgerOID = f.persist.opts.GraphRootOID
	refused := f.accept(t, foreign)
	require.True(t, refused.Refused)
	require.Equal(t, ChoreographyRefusalStale, refused.RefusalReason)

	before := f.proposal(t, claimBindingPeerB, "b")
	require.True(t, f.accept(t, f.proposal(t, claimBindingPeerA, "a")).Accepted)
	restarted, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	opts := f.opts
	opts.Persist = restarted
	recovered, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	receipt, err := recovered.AcceptClaim(t.Context(), before)
	require.NoError(t, err)
	require.True(t, receipt.Refused, "a position before the restart floor is never admitted")
	require.Equal(t, ChoreographyRefusalStale, receipt.RefusalReason)
}

// TestClaimBindingAdmitsNothingAfterLockLoss: a first node that lost its
// lock admits no claim bound to an earlier position.
func TestClaimBindingAdmitsNothingAfterLockLoss(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 2)
	first := f.proposal(t, claimBindingPeerA, "a")
	second := f.proposal(t, claimBindingPeerB, "b")
	require.True(t, f.accept(t, first).Accepted)
	lost := errors.New("lock lost")
	f.persist.opts.VerifyFirst = func(context.Context) error { return lost }
	_, err := f.broker.AcceptClaim(t.Context(), second)
	require.ErrorIs(t, err, lost)
	require.Equal(t, 1, f.broker.used["build"])
}

// TestClaimBindingSerializesConcurrentProposals: proposals for different
// tasks bound to one position, decided concurrently, admit exactly as many
// claims as the budget allows and refuse the others with a signed answer.
func TestClaimBindingSerializesConcurrentProposals(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 2)
	proposals := []ChoreographyClaimProposal{f.proposal(t, claimBindingPeerA, "a"),
		f.proposal(t, claimBindingPeerB, "b"), f.proposal(t, claimBindingPeerA, "c")}
	receipts := make([]ChoreographyReceipt, len(proposals))
	errs := make([]error, len(proposals))
	var wg sync.WaitGroup
	for index := range proposals {
		wg.Add(1)
		go func() {
			defer wg.Done()
			receipts[index], errs[index] = f.broker.AcceptClaim(context.Background(), proposals[index])
		}()
	}
	wg.Wait()
	accepted := 0
	for index, receipt := range receipts {
		require.NoError(t, errs[index])
		require.True(t, receipt.Accepted != receipt.Refused)
		if receipt.Accepted {
			accepted++
		}
	}
	require.Equal(t, 2, accepted)
	require.Equal(t, 2, f.broker.used["build"])
}

// TestClaimDependencyDecisionTable: each dependency, changed after the bound
// position, refuses; unchanged, admits; an unknown or pre-floor position
// refuses; the earlier protocols refuse any earlier position.
func TestClaimDependencyDecisionTable(t *testing.T) {
	newPersist := func(protocol int) *GitChoreographyPersist {
		return &GitChoreographyPersist{opts: GitChoreographyOptions{BootstrapProtocol: protocol},
			ledgerTip: "p0", eventIndex: map[string]uint64{"p0": 0}}
	}
	appendEvent := func(g *GitChoreographyPersist, task, node string) {
		g.sequence++
		event := ChoreographyEvent{Sequence: g.sequence, Task: task, Node: node}
		g.events = append(g.events, event)
		g.ledgerTip = "p" + string(rune('0'+g.sequence))
		g.eventIndex[g.ledgerTip] = g.sequence
		g.indexTaskEventLocked(event)
	}
	for _, row := range []struct {
		name     string
		task     string
		node     string
		protocol int
		changed  string
	}{
		{"another task's event", "b", "", ChoreographyDependencyScopedProtocolVersion, ""},
		{"another node's membership", choreographyMembershipTaskID, claimBindingPeerB, ChoreographyDependencyScopedProtocolVersion, ""},
		{"the claimed task's event", "a", "", ChoreographyDependencyScopedProtocolVersion, ChoreographyDependencyTask},
		{"the node's membership", choreographyMembershipTaskID, claimBindingPeerA, ChoreographyDependencyScopedProtocolVersion, ChoreographyDependencyMembership},
		{"a run-level event", choreographyRunTaskID, "", ChoreographyDependencyScopedProtocolVersion, ChoreographyDependencyRun},
		{"another task's event under protocol 4", "b", "", ChoreographyInterpretationProtocolVersion, ChoreographyDependencyPosition},
	} {
		t.Run(row.name, func(t *testing.T) {
			g := newPersist(row.protocol)
			appendEvent(g, "c", "")
			g.judgeClaimBindingLocked("a", claimBindingPeerA, "p1")
			bound := g.ledgerTip
			appendEvent(g, row.task, row.node)
			verdict := g.judgeClaimBindingLocked("a", claimBindingPeerA, bound)
			require.Equal(t, row.changed, verdict.Changed)
			require.Equal(t, row.changed == "", g.isReplayedClaimBindingValidLocked(
				ChoreographyClaimProposal{Task: "a", Node: claimBindingPeerA, ExpectedLedgerOID: bound}, "other"))
			require.Equal(t, row.changed != "", g.IsClaimProposalFenced("a", claimBindingPeerA, 1))
		})
	}
	g := newPersist(ChoreographyDependencyScopedProtocolVersion)
	appendEvent(g, "c", "")
	appendEvent(g, "c", "")
	g.judgeClaimBindingLocked("a", claimBindingPeerA, "p2")
	appendEvent(g, "b", "")
	require.Equal(t, ChoreographyDependencyPosition, g.judgeClaimBindingLocked("a", claimBindingPeerA, "p1").Changed,
		"below the floor")
	require.Equal(t, ChoreographyDependencyPosition, g.judgeClaimBindingLocked("a", claimBindingPeerA, "unknown").Changed)
	require.True(t, g.judgeClaimBindingLocked("a", claimBindingPeerA, "p2").IsAdmissible())
	require.True(t, g.judgeClaimBindingLocked("a", claimBindingPeerA, "p3").IsAtHead())
}

// TestClaimBindingIsJudgedAgainAtTheLedgerWrite: a dependency that changes
// after the broker's decision and before the ledger compare-and-swap stops
// the claim from landing.
func TestClaimBindingIsJudgedAgainAtTheLedgerWrite(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 2)
	proposal := f.proposal(t, claimBindingPeerA, "a")
	proposal.resolvedBindings = &ChoreographyTaskBindings{}
	appendClaimBindingMembershipEvent(t, f, claimBindingPeerA)
	_, err := f.persist.PersistClaim(t.Context(), proposal)
	require.ErrorIs(t, err, errChoreographyClaimBindingMoved)
	tip, err := f.persist.opts.Mailbox.readRemoteTip(t.Context(), f.specs["a"].Branch)
	require.NoError(t, err)
	require.Equal(t, f.specs["a"].ReservationOID, tip, "the task ref did not move")
}

// TestClaimBindingRefusesAMembershipChangeDuringBindingResolution: the
// node's membership changes while the broker resolves the claim's bindings,
// outside its lock. The decision under the lock refuses the proposal as
// stale with a signed answer instead of failing on the epoch mismatch.
func TestClaimBindingRefusesAMembershipChangeDuringBindingResolution(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 2)
	proposal := f.proposal(t, claimBindingPeerA, "a")
	f.broker.resolveBindings = func(context.Context, string, string) (ChoreographyTaskBindings, error) {
		appendClaimBindingMembershipEvent(t, f, claimBindingPeerA)
		f.broker.mu.Lock()
		f.broker.memberEpoch[claimBindingPeerA] = f.head(t).OID
		f.broker.mu.Unlock()
		return ChoreographyTaskBindings{}, nil
	}
	refused := f.accept(t, proposal)
	require.True(t, refused.Refused)
	require.Equal(t, ChoreographyRefusalStale, refused.RefusalReason)
}
