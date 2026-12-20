// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// shareJointFixture feeds one list of ledger events to node-c's frontier and
// to a first node that replays them, so both sides of the share read the same
// signed facts.
type shareJointFixture struct {
	t        *testing.T
	frontier *ChoreographyFrontier
	broker   *FirstNodeBroker
	binding  ChoreographyRunBinding
	specs    map[string]ChoreographyTaskSpec
	// claims pairs the number each side gave every claim so far: the
	// frontier's feed sequence and the first node's ledger-order count.
	claims [][2]uint64
	// pickups maps the test's pickup names to signed pickup identities.
	pickups map[string]string
}

const (
	shareJointRoot        = "root"
	shareJointEpoch       = "initial-epoch"
	shareJointAuthority   = "0123456789abcdef0123456789abcdef"
	shareJointDeadlineUTC = "2026-12-20T12:00:00Z"
	shareJointMaxAttempts = 3
	shareJointHeavyWeight = 2
	// node-a holds the build and the heavy check at once.
	shareJointNodeACapacity = 3
)

func newShareJointFixture(t *testing.T) *shareJointFixture {
	t.Helper()
	binding := ChoreographyRunBinding{Run: "run", Generation: "gen", PlanDigest: "plan", GraphDigest: "graph"}
	spec := func(name string, weight int) ChoreographyTaskSpec {
		return ChoreographyTaskSpec{Task: name, Kind: string(KindBuild), Placement: PlacementAnyNode, Weight: weight,
			Branch: FormatChoreographyTaskBranch(binding.Run, name), ReservationOID: name + "-reservation",
			Budget: ChoreographyBudgetBuild, MaxAttempts: shareJointMaxAttempts, RetryAfterUncertainAttempt: true}
	}
	tasks := []ChoreographyTaskSpec{spec("build", 1), spec("check", shareJointHeavyWeight)}
	members := []ChoreographyRuntimeNode{
		{Name: "node-a", Capacity: shareJointNodeACapacity, Platform: "linux/amd64", AuthorityID: shareJointAuthority},
		{Name: "node-b", Capacity: 1, Platform: "linux/amd64", AuthorityID: shareJointAuthority},
		{Name: "node-c", Capacity: 1, First: true, Platform: "linux/amd64", AuthorityID: shareJointAuthority}}
	frontier, err := NewCompiledChoreographyFrontier(CompiledChoreographyFrontierOptions{Binding: binding,
		GraphRootOID: shareJointRoot, Node: members[2], Members: members, Tasks: tasks})
	require.NoError(t, err)
	broker, err := NewFirstNodeBroker(FirstNodeBrokerOptions{Binding: binding, GraphRootOID: shareJointRoot,
		InitialMembershipEpochOID: shareJointEpoch, FirstNode: "node-c", Tasks: tasks, Members: members,
		JoinPolicy: ChoreographyJoinPolicy{MaxAttempts: shareJointMaxAttempts, RetryAfterUncertainAttempt: true,
			DistributionMode: bootstrapCompilationModeName},
		NodeCapacity: map[string]int{"node-a": shareJointNodeACapacity, "node-b": 1, "node-c": 1},
		Budgets:      map[string]int{ChoreographyBudgetBuild: len(members) * shareJointNodeACapacity},
		Persist:      &acceptedCallbackPersist{binding: binding, root: shareJointRoot}})
	require.NoError(t, err)
	broker.executionStarted = true
	f := &shareJointFixture{t: t, frontier: frontier, broker: broker, binding: binding,
		specs: map[string]ChoreographyTaskSpec{}, claims: [][2]uint64{{0, 0}}, pickups: map[string]string{}}
	for _, task := range tasks {
		f.specs[task.Task] = task
	}
	for _, kind := range []ChoreographyEventKind{ChoreographyInitializationComplete, ChoreographyExecutionStarted} {
		event := ChoreographyEvent{Kind: kind, Task: choreographyRunTaskID, TaskOID: shareJointRoot,
			GraphRootOID: shareJointRoot, AdmissionDeadlineUTC: shareJointDeadlineUTC}
		event.Sequence = f.frontier.cursor.Sequence + 1
		event.LedgerOID = fmt.Sprintf("ledger-%d", event.Sequence)
		require.NoError(t, f.frontier.ApplyEventPage(f.page(event)), "%s", kind)
	}
	return f
}

func (f *shareJointFixture) page(event ChoreographyEvent) ChoreographyEventPage {
	return ChoreographyEventPage{Events: []ChoreographyEvent{event},
		Cursor: ChoreographyEventCursor{OID: event.LedgerOID, Sequence: event.Sequence}}
}

// apply feeds the event to both sides and checks that they agree.
func (f *shareJointFixture) apply(step string, event ChoreographyEvent) {
	f.t.Helper()
	event.Sequence = f.frontier.cursor.Sequence + 1
	event.LedgerOID = fmt.Sprintf("ledger-%d", event.Sequence)
	event.GraphRootOID = shareJointRoot
	if f.pickups[event.PickupID] == "" {
		f.pickups[event.PickupID] = NewChoreographyPickupID()
	}
	event.PickupID = f.pickups[event.PickupID]
	if spec := f.specs[event.Task]; event.Kind != ChoreographyClaimAccepted && event.Kind != ChoreographyCancelIssued &&
		event.Kind != ChoreographyPickupContactLost {
		event.Budget, event.Weight = spec.Budget, spec.Weight
	}
	if event.Kind == ChoreographyClaimAccepted {
		event.MembershipEpochOID, event.CapacityAuthorityID = shareJointEpoch, shareJointAuthority
		event.LeaseIntentID = nodeSlotLeaseID(NodeSlotIntent{Run: f.binding.Run, Task: event.Task,
			Attempt: event.Attempt, PickupID: event.PickupID})
		event.LeaseWeight, event.InputsDigest = f.specs[event.Task].Weight, "inputs"
	}
	if event.ProposalID == "" {
		event.ProposalID, event.ProposalDigest = step, step
	}
	require.NoError(f.t, f.frontier.ApplyEventPage(f.page(event)), "%s: frontier", step)
	f.broker.mu.Lock()
	defer f.broker.mu.Unlock()
	require.NoError(f.t, f.broker.replayEvent(event), "%s: first node", step)
	if event.Kind == ChoreographyClaimAccepted {
		f.claims = append(f.claims, [2]uint64{f.frontier.shareLastClaim[event.Node], f.broker.shareLastClaim[event.Node]})
	}
	for _, node := range []string{"node-a", "node-b"} {
		require.Equal(f.t, f.broker.nodeUsed[node], f.frontier.shareClaimedWeight[node],
			"%s: weight charged on %s", step, node)
		for _, since := range f.claims {
			for _, weight := range []int{1, shareJointHeavyWeight} {
				require.Equal(f.t, f.broker.shareTakerSinceLocked(since[1])(node, weight),
					f.frontier.shareTakerSince(since[0])(node, weight),
					"%s: whether %s counts for a head of weight %d since claim %v", step, node, weight, since)
			}
		}
	}
}

// TestShareIsTheSameAtTheFrontierAndAtTheFirstNode: one list of ledger
// events read by a node's frontier and replayed by the first node leaves
// both with the same weight charged on every node and the same verdict on
// whether a node counts for a share, for heads of weight one and two and
// counted from every earlier claim: through a claim of weight two, a
// contact loss, a newer pickup of the same task, the older pickup's reply
// and terminal, the newer pickup's settlement, a retry and its claim.
func TestShareIsTheSameAtTheFrontierAndAtTheFirstNode(t *testing.T) {
	f := newShareJointFixture(t)
	f.apply("claim", ChoreographyEvent{Kind: ChoreographyClaimAccepted, Task: "build", Attempt: 1, Node: "node-a",
		TaskOID: "claim-one", PriorTaskOID: "build-reservation", PickupID: "pickup-one", AssignmentOID: "assignment-one"})
	f.apply("heavy claim", ChoreographyEvent{Kind: ChoreographyClaimAccepted, Task: "check", Attempt: 1, Node: "node-a",
		TaskOID: "claim-heavy", PriorTaskOID: "check-reservation", PickupID: "pickup-heavy",
		AssignmentOID: "assignment-heavy"})
	f.apply("cancel", ChoreographyEvent{Kind: ChoreographyCancelIssued, Task: "build", Attempt: 1, Node: "node-a",
		TaskOID: "cancel-one", PriorTaskOID: "claim-one", PickupID: "pickup-one", ClaimOID: "claim-one",
		CancelReplyDeadlineUTC: shareJointDeadlineUTC})
	f.apply("contact loss", ChoreographyEvent{Kind: ChoreographyPickupContactLost, Task: "build", Attempt: 1,
		Node: "node-a", TaskOID: "cancel-one", PriorTaskOID: "cancel-one", PickupID: "pickup-one",
		ClaimOID: "claim-one", CancelReplyDeadlineUTC: shareJointDeadlineUTC})
	f.apply("newer claim", ChoreographyEvent{Kind: ChoreographyClaimAccepted, Task: "build", Attempt: 2, Node: "node-b",
		TaskOID: "claim-two", PriorTaskOID: "cancel-one", PickupID: "pickup-two", AssignmentOID: "assignment-two"})
	f.apply("older reply", ChoreographyEvent{Kind: ChoreographyAckAccepted, Task: "build", Attempt: 1, Node: "node-a",
		TaskOID: "claim-two", PriorTaskOID: "claim-two", PickupID: "pickup-one", ClaimOID: "claim-one",
		ResultReceiptOID: "result-one"})
	f.apply("newer result", ChoreographyEvent{Kind: ChoreographyResultAccepted, Task: "build", Attempt: 2,
		Node: "node-b", TaskOID: "claim-two", PriorTaskOID: "claim-two", PickupID: "pickup-two", ClaimOID: "claim-two",
		ResultReceiptOID: "result-two", OutputOID: "output-two"})
	f.apply("older terminal", ChoreographyEvent{Kind: ChoreographyTerminal, Task: "build", Attempt: 1, Node: "node-a",
		TaskOID: "terminal-one", PriorTaskOID: "claim-two", PickupID: "pickup-one", ClaimOID: "claim-one",
		ResultReceiptOID: "result-one"})
	f.apply("newer settlement", ChoreographyEvent{Kind: ChoreographyPickupSettled, Task: "build", Attempt: 2,
		Node: "node-b", TaskOID: "terminal-one", PriorTaskOID: "terminal-one", PickupID: "pickup-two",
		ClaimOID: "claim-two", ResultReceiptOID: "result-two", OutputOID: "output-two"})
	f.apply("heavy result", ChoreographyEvent{Kind: ChoreographyResultAccepted, Task: "check", Attempt: 1,
		Node: "node-a", TaskOID: "claim-heavy", PriorTaskOID: "claim-heavy", PickupID: "pickup-heavy",
		ClaimOID: "claim-heavy", ResultReceiptOID: "result-heavy", OutputOID: "output-heavy"})
	f.apply("retry", ChoreographyEvent{Kind: ChoreographyRetryReady, Task: "check", Attempt: 1, Node: "node-a",
		TaskOID: "retry-heavy", PriorTaskOID: "claim-heavy", PickupID: "pickup-heavy", ClaimOID: "claim-heavy",
		ResultReceiptOID: "result-heavy", OutputOID: "output-heavy"})
	f.apply("retry's claim", ChoreographyEvent{Kind: ChoreographyClaimAccepted, Task: "check", Attempt: 2,
		Node: "node-a", TaskOID: "claim-retry", PriorTaskOID: "retry-heavy", PickupID: "pickup-retry",
		AssignmentOID: "assignment-retry"})
}
