// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"

	"github.com/rs/zerolog"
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

// TestClaimBindingRefusesUnknownPositionsAndKeepsRefusalsAcrossARestart: a
// position of another ledger is refused as stale. After the first node
// restarts, it rebuilds every mark and the refused identities by replaying
// the ledger: a proposal it refused as stale, the unknown position included,
// is stale again, one it refused in writing gets that refusal again, and one
// bound before the restart that nothing it depends on followed is judged on
// the current state.
func TestClaimBindingRefusesUnknownPositionsAndKeepsRefusalsAcrossARestart(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 1)
	foreign := f.proposal(t, claimBindingPeerA, "a")
	foreign.ExpectedLedgerOID = f.persist.opts.GraphRootOID
	refused := f.accept(t, foreign)
	require.True(t, refused.Refused)
	require.Equal(t, ChoreographyRefusalStale, refused.RefusalReason)

	stale := f.proposal(t, claimBindingPeerB, "a")
	waiting := f.proposal(t, claimBindingPeerB, "c")
	require.True(t, f.accept(t, f.proposal(t, claimBindingPeerA, "a")).Accepted)
	require.Equal(t, ChoreographyRefusalStale, f.accept(t, stale).RefusalReason)
	written := f.proposal(t, claimBindingPeerB, "b")
	writtenRefusal := f.accept(t, written)
	require.Equal(t, ChoreographyRefusalCapacity, writtenRefusal.RefusalReason)

	restarted, err := NewGitChoreographyPersist(f.persist.opts)
	require.NoError(t, err)
	opts := f.opts
	opts.Persist = restarted
	recovered, err := RecoverFirstNodeBroker(t.Context(), opts)
	require.NoError(t, err)
	for _, again := range []ChoreographyClaimProposal{foreign, stale, written} {
		receipt, err := recovered.AcceptClaim(t.Context(), again)
		require.NoError(t, err)
		require.True(t, receipt.Refused, "a refused proposal stays refused after a restart")
	}
	// The written refusal is found again by the proposal's identity, which
	// the restart rebuilt from the ledger: the same refusal and fence, and
	// no second refusal event.
	before, err := restarted.LedgerHead(t.Context())
	require.NoError(t, err)
	again, err := recovered.AcceptClaim(t.Context(), written)
	require.NoError(t, err)
	require.Equal(t, writtenRefusal.RefusalReason, again.RefusalReason)
	require.Equal(t, writtenRefusal.FenceOID, again.FenceOID)
	after, err := restarted.LedgerHead(t.Context())
	require.NoError(t, err)
	require.Equal(t, before, after, "a proposal refused in writing is not judged again after a restart")
	receipt, err := recovered.AcceptClaim(t.Context(), waiting)
	require.NoError(t, err)
	require.Equal(t, ChoreographyRefusalCapacity, receipt.RefusalReason,
		"bound before the restart and unchanged: judged on the current state, here the full budget")
}

// TestClaimBindingRefusalsAtTheHeadAreWrittenAndFinal: every kind of
// refusal of a proposal bound to the current head that is not stale is a
// ledger event; the identical proposal delivered again after an unrelated
// event, as a duplicate or a node's retry, gets the same refusal and is
// never admitted.
func TestClaimBindingRefusalsAtTheHeadAreWrittenAndFinal(t *testing.T) {
	for _, kind := range []struct {
		name   string
		reason string
		budget int
		setup  func(t *testing.T, f claimBindingFixture) ChoreographyClaimProposal
	}{
		{"run budget", ChoreographyRefusalCapacity, 1, func(t *testing.T, f claimBindingFixture) ChoreographyClaimProposal {
			require.True(t, f.accept(t, f.proposal(t, claimBindingPeerA, "a")).Accepted)
			return f.proposal(t, claimBindingPeerB, "b")
		}},
		{"node capacity", ChoreographyRefusalCapacity, 3, func(t *testing.T, f claimBindingFixture) ChoreographyClaimProposal {
			require.True(t, f.accept(t, f.proposal(t, claimBindingPeerA, "a")).Accepted)
			require.True(t, f.accept(t, f.proposal(t, claimBindingPeerA, "b")).Accepted)
			return f.proposal(t, claimBindingPeerA, "c")
		}},
		{"busy", ChoreographyRefusalBusy, 2, func(t *testing.T, f claimBindingFixture) ChoreographyClaimProposal {
			require.True(t, f.accept(t, f.proposal(t, claimBindingPeerA, "a")).Accepted)
			return f.proposal(t, claimBindingPeerB, "a")
		}},
		{"not ready", ChoreographyRefusalNotReady, 2, func(t *testing.T, f claimBindingFixture) ChoreographyClaimProposal {
			return f.proposal(t, claimBindingPeerA, "after")
		}},
		{"stopping", ChoreographyRefusalStopping, 2, func(t *testing.T, f claimBindingFixture) ChoreographyClaimProposal {
			_, err := f.broker.StopClaims(t.Context())
			require.NoError(t, err)
			return f.proposal(t, claimBindingPeerA, "a")
		}},
	} {
		t.Run(kind.name, func(t *testing.T) {
			f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, kind.budget,
				ChoreographyTaskSpec{Task: "a"}, ChoreographyTaskSpec{Task: "b"}, ChoreographyTaskSpec{Task: "c"},
				ChoreographyTaskSpec{Task: "after", Predecessors: []string{"a"}})
			proposal := kind.setup(t, f)
			before := f.head(t)
			refused := f.accept(t, proposal)
			require.True(t, refused.Refused)
			require.Equal(t, kind.reason, refused.RefusalReason)
			query, err := FormatClaimReceiptQuery(proposal)
			require.NoError(t, err)
			_, written := f.persist.refused[query.ProposalDigest]
			require.True(t, written, "the refusal is a ledger event")
			require.Greater(t, f.head(t).Sequence, before.Sequence)
			appendClaimBindingMembershipEvent(t, f, claimBindingPeerB+"-other")
			again := f.accept(t, proposal)
			require.True(t, again.Refused, "a refused proposal is never admitted later")
			require.Equal(t, refused.RefusalReason, again.RefusalReason)
			require.Equal(t, refused.FenceOID, again.FenceOID)
		})
	}
}

// TestClaimBindingAnotherNodesRefusalIsNoDependency: a written refusal of
// one node's proposal for a task changes nothing a claim reads, so another
// node's proposal for that task bound before it is judged on the current
// state rather than refused as stale.
func TestClaimBindingAnotherNodesRefusalIsNoDependency(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 1)
	require.True(t, f.accept(t, f.proposal(t, claimBindingPeerA, "a")).Accepted)
	first := f.proposal(t, claimBindingPeerA, "b")
	second := f.proposal(t, claimBindingPeerB, "b")
	require.Equal(t, ChoreographyRefusalCapacity, f.accept(t, first).RefusalReason)
	receipt := f.accept(t, second)
	require.True(t, receipt.Refused)
	require.Equal(t, ChoreographyRefusalCapacity, receipt.RefusalReason, "not stale: the refusal is no dependency")
}

// claimBindingStaleLine is the part of a stale refusal's debug line this
// file reads.
type claimBindingStaleLine struct {
	Message    string `json:"message"`
	Worker     string `json:"worker"`
	Task       string `json:"task"`
	Dependency string `json:"dependency"`
	Bound      uint64 `json:"boundSequence"`
	Head       uint64 `json:"headSequence"`
}

// claimBindingStaleLines are the stale refusal lines of a JSON log, in order.
func claimBindingStaleLines(t *testing.T, logs string) []claimBindingStaleLine {
	t.Helper()
	var lines []claimBindingStaleLine
	for _, text := range strings.Split(strings.TrimSpace(logs), "\n") {
		var line claimBindingStaleLine
		require.NoError(t, json.Unmarshal([]byte(text), &line), "%s", text)
		if line.Message == choreographyClaimStaleMessage {
			lines = append(lines, line)
		}
	}
	return lines
}

// TestClaimBindingLogsTheDependencyOfAStaleRefusalTheLookupFinds: a
// proposal bound before another node's claim of its task is refused as stale
// by the lookup, before any decision, and the debug log names the dependency
// that made it stale and both positions, as it does for a stale refusal the
// decision judges (here a position of another ledger); each is logged once.
func TestClaimBindingLogsTheDependencyOfAStaleRefusalTheLookupFinds(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 2)
	var logs bytes.Buffer
	f.broker.log = zerolog.New(&logs).Level(zerolog.DebugLevel)
	first := f.proposal(t, claimBindingPeerA, "a")
	stale := f.proposal(t, claimBindingPeerB, "a")
	foreign := f.proposal(t, claimBindingPeerB, "b")
	foreign.ExpectedLedgerOID = f.persist.opts.GraphRootOID
	require.True(t, f.accept(t, first).Accepted)
	head := f.head(t)
	require.Equal(t, ChoreographyRefusalStale, f.accept(t, stale).RefusalReason)
	require.Equal(t, ChoreographyRefusalStale, f.accept(t, foreign).RefusalReason)
	lines := claimBindingStaleLines(t, logs.String())
	require.Len(t, lines, 2, "%s", logs.String())
	require.Equal(t, claimBindingStaleLine{Message: choreographyClaimStaleMessage, Worker: claimBindingPeerB, Task: "a",
		Dependency: ChoreographyDependencyTask, Bound: head.Sequence - 1, Head: head.Sequence}, lines[0])
	require.Equal(t, claimBindingPeerB, lines[1].Worker)
	require.Equal(t, "b", lines[1].Task)
	require.Equal(t, ChoreographyDependencyPosition, lines[1].Dependency)
}

// TestClaimBindingAdmitsNothingAfterLockLoss: a first node that lost its
// lock makes no new decision: a proposal bound to an earlier position that
// would pass validation, one it would refuse in writing, and one bound to a
// position that is not of the ledger get no signed answer, though a signed
// run's rule says the first is admitted. A decision written before the loss
// is still answered from the ledger, and so is a stale refusal, which the
// ledger alone determines: a proposal bound to a ledger position that a
// dependency event follows is refused as stale, decided before or not.
func TestClaimBindingAdmitsNothingAfterLockLoss(t *testing.T) {
	f := newClaimBindingFixture(t, ChoreographyDependencyScopedProtocolVersion, 2)
	first := f.proposal(t, claimBindingPeerA, "a")
	second := f.proposal(t, claimBindingPeerB, "b")
	staleDecided := f.proposal(t, claimBindingPeerB, "a")
	staleUndecided := f.proposal(t, claimBindingPeerB, "a")
	foreign := f.proposal(t, claimBindingPeerB, "c")
	foreign.ExpectedLedgerOID = f.persist.opts.GraphRootOID
	require.True(t, f.accept(t, first).Accepted)
	require.Equal(t, ChoreographyRefusalStale, f.accept(t, staleDecided).RefusalReason)
	busy := f.proposal(t, claimBindingPeerB, "a")
	before := f.head(t)
	lost := errors.New("lock lost")
	f.persist.opts.VerifyFirst = func(context.Context) error { return lost }
	_, err := f.broker.AcceptClaim(t.Context(), second)
	require.ErrorIs(t, err, lost)
	_, err = f.broker.AcceptClaim(t.Context(), busy)
	require.ErrorIs(t, err, lost, "no written refusal either")
	_, err = f.broker.AcceptClaim(t.Context(), foreign)
	require.ErrorIs(t, err, lost, "a position that is not of the ledger needs a decision")
	for _, stale := range []ChoreographyClaimProposal{staleDecided, staleUndecided} {
		receipt, err := f.broker.AcceptClaim(t.Context(), stale)
		require.NoError(t, err)
		require.True(t, receipt.Refused)
		require.Equal(t, ChoreographyRefusalStale, receipt.RefusalReason, "the ledger shows the claim it depends on")
	}
	require.True(t, f.accept(t, first).Accepted, "the receipt of a claim written before the loss")
	require.Equal(t, before, f.head(t))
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
// position, refuses; unchanged, admits; a refusal event is no dependency; an
// unknown position refuses; the earlier protocols refuse any earlier
// position.
func TestClaimDependencyDecisionTable(t *testing.T) {
	newPersist := func(protocol int) *GitChoreographyPersist {
		return &GitChoreographyPersist{opts: GitChoreographyOptions{BootstrapProtocol: protocol},
			ledgerTip: "p0", eventIndex: map[string]uint64{"p0": 0}}
	}
	appendEvent := func(g *GitChoreographyPersist, task, node string, kinds ...ChoreographyEventKind) {
		g.sequence++
		event := ChoreographyEvent{Sequence: g.sequence, Task: task, Node: node}
		if len(kinds) != 0 {
			event.Kind = kinds[0]
		}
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
				ChoreographyClaimProposal{Task: "a", Node: claimBindingPeerA, ExpectedLedgerOID: bound}, ChoreographyEvent{}, "other"))
			require.Equal(t, row.changed != "", g.IsClaimProposalFenced("a", claimBindingPeerA, 1))
		})
	}
	g := newPersist(ChoreographyDependencyScopedProtocolVersion)
	appendEvent(g, "c", "")
	appendEvent(g, "c", "")
	appendEvent(g, "a", claimBindingPeerB, ChoreographyClaimRefused)
	require.True(t, g.judgeClaimBindingLocked("a", claimBindingPeerA, "p2").IsAdmissible(),
		"another node's written refusal of the task is no dependency")
	appendEvent(g, choreographyMembershipTaskID, claimBindingPeerA, ChoreographyMemberJoinRefused)
	require.True(t, g.judgeClaimBindingLocked("a", claimBindingPeerA, "p2").IsAdmissible(),
		"a join refusal naming the node is no dependency")
	require.False(t, g.IsClaimProposalFenced("a", claimBindingPeerA, 2))
	require.Equal(t, ChoreographyDependencyPosition, g.judgeClaimBindingLocked("a", claimBindingPeerA, "unknown").Changed)
	require.True(t, g.judgeClaimBindingLocked("a", claimBindingPeerA, "p4").IsAtHead())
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

// TestClaimBindingPinnedIdentityRefusalIsWrittenAtTheHeadAndLater: in an
// interpretation run of protocol 5 a proposal whose derived bindings differ
// is refused with bindings-mismatch and a written refusal, bound to the
// current head or to an earlier position that nothing it depends on
// followed; the same proposal delivered again gets the same refusal, and the
// node is refused for good.
func TestClaimBindingPinnedIdentityRefusalIsWrittenAtTheHeadAndLater(t *testing.T) {
	for _, later := range []bool{false, true} {
		f := newPinnedClaimFixture(t, ChoreographyInputIdentityPinned)
		f.persist.mu.Lock()
		f.persist.dependencies = newChoreographyClaimDependencies(ChoreographyDependencyScopedProtocolVersion)
		for _, event := range f.persist.events {
			f.persist.dependencies.record(event)
		}
		f.persist.mu.Unlock()
		unrelated := func(identity string) {
			require.NoError(t, f.persist.persistAtomic(t.Context(), choreographyLedgerMutation{
				Identity: identity, NewTaskOID: f.graph.root,
				Event: ChoreographyEvent{Kind: ChoreographyMemberCapacityChanged, Task: choreographyMembershipTaskID,
					Node: "another-node", TaskOID: f.graph.root}}))
		}
		if later {
			unrelated("unrelated-before")
		}
		proposal := f.proposal(t, "pinned-mismatch", "0000000000000000000000000000000000000000000000000000000000000000")
		refused, err := f.broker.AcceptClaim(t.Context(), proposal)
		require.NoError(t, err)
		require.True(t, refused.Refused)
		require.Equal(t, ChoreographyRefusalBindingsMismatch, refused.RefusalReason)
		query, err := FormatClaimReceiptQuery(proposal)
		require.NoError(t, err)
		_, written := f.persist.refused[query.ProposalDigest]
		require.True(t, written)
		require.True(t, f.broker.finallyRefused["peer"])
		unrelated("unrelated-after")
		again, err := f.broker.AcceptClaim(t.Context(), proposal)
		require.NoError(t, err)
		require.Equal(t, refused, again)
	}
}

// TestClaimBindingDecidesEachProposalOfAPinnedRefusedNodeOnItsOwn: a
// pinned-identity refusal is no dependency and no ban the broker enforces.
// After it the node proposes nothing new, but a proposal it had already sent,
// bound to the same position, is decided on its own: a second differing
// digest gets its own written refusal, and an agreeing one is admitted.
func TestClaimBindingDecidesEachProposalOfAPinnedRefusedNodeOnItsOwn(t *testing.T) {
	f := newPinnedClaimFixture(t, ChoreographyInputIdentityPinned)
	f.persist.mu.Lock()
	f.persist.dependencies = newChoreographyClaimDependencies(ChoreographyDependencyScopedProtocolVersion)
	for _, event := range f.persist.events {
		f.persist.dependencies.record(event)
	}
	f.persist.mu.Unlock()
	mismatch := "0000000000000000000000000000000000000000000000000000000000000000"
	agreeing, err := DigestChoreographyTaskBindings(f.full)
	require.NoError(t, err)
	first := f.proposal(t, "pinned-first", mismatch)
	second := f.proposal(t, "pinned-second", mismatch)
	third := f.proposal(t, "pinned-third", agreeing)

	refused, err := f.broker.AcceptClaim(t.Context(), first)
	require.NoError(t, err)
	require.Equal(t, ChoreographyRefusalBindingsMismatch, refused.RefusalReason)
	require.True(t, f.broker.finallyRefused["peer"])
	again, err := f.broker.AcceptClaim(t.Context(), second)
	require.NoError(t, err)
	require.Equal(t, ChoreographyRefusalBindingsMismatch, again.RefusalReason, "not stale: the refusal is no dependency")
	require.NotEqual(t, refused.FenceOID, again.FenceOID, "its own written refusal")
	admitted, err := f.broker.AcceptClaim(t.Context(), third)
	require.NoError(t, err)
	require.True(t, admitted.Accepted, "decided on the current state, as any proposal")
}
