// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	fanoutProvider  = "prov:1:"
	fanoutConsumerA = "conza:1:"
	fanoutConsumerB = "conzb:1:"
	fanoutConsumerC = "conzc:1:"
)

type fanoutFrontierFixture struct {
	t    *testing.T
	a, b *ChoreographyFrontier
}

func newFanoutFrontierFixture(t *testing.T, otherReadyTask bool) fanoutFrontierFixture {
	t.Helper()
	specs := []ChoreographyTaskSpec{
		shareSpec(fanoutProvider, shareExecutors),
		shareSpec(fanoutConsumerA, shareExecutors, fanoutProvider),
		shareSpec(fanoutConsumerB, shareExecutors, fanoutProvider),
	}
	specs[0].Package, specs[1].Package, specs[2].Package = "prov", "conza", "conzb"
	if otherReadyTask {
		spec := shareSpec(fanoutConsumerC, shareExecutors, fanoutProvider)
		spec.Package = "conzc"
		specs = append(specs, spec)
	}
	for i := range specs {
		specs[i].NeedsPreparedInput = true
	}
	members := []ChoreographyRuntimeNode{
		{Name: shareFirstNode, First: true, Capacity: 1, Platform: "linux/arm64"},
		{Name: "build-a", Capacity: 1, Platform: "linux/arm64"},
		{Name: "build-b", Capacity: 1, Platform: "linux/arm64"},
	}
	frontier := func(member ChoreographyRuntimeNode) *ChoreographyFrontier {
		f, err := NewCompiledChoreographyFrontier(CompiledChoreographyFrontierOptions{
			Binding: testReturnBinding(), GraphRootOID: shareJointRoot, Node: member,
			Members: members, Tasks: specs,
		})
		require.NoError(t, err)
		require.NoError(t, f.AttachOutcomePolicy(&testedOutcomePolicy{status: map[string]string{}}))
		return f
	}
	f := fanoutFrontierFixture{t: t, a: frontier(members[1]), b: frontier(members[2])}
	f.apply(ChoreographyEvent{Kind: ChoreographyInitializationComplete, Task: choreographyRunTaskID, TaskOID: shareJointRoot})
	f.apply(ChoreographyEvent{Kind: ChoreographyExecutionStarted, Task: choreographyRunTaskID,
		TaskOID: shareJointRoot, AdmissionDeadlineUTC: shareJointDeadlineUTC})
	f.prepare(fanoutProvider)
	require.Equal(t, fanoutProvider, selectSpread(t, f.a))
	f.claim(f.a, fanoutProvider)
	require.Zero(t, f.b.shareLastClaim[f.b.node], "the ready peer has never claimed")
	return f
}

func (f fanoutFrontierFixture) selectProviderContinuation() {
	f.t.Helper()
	target, alone, found := f.a.ContinuationTarget(fanoutProvider, func(string) bool { return true })
	require.True(f.t, found)
	require.False(f.t, alone)
	require.Equal(f.t, fanoutConsumerA, target)
	selected, err := f.a.SelectContinuation(target)
	require.NoError(f.t, err)
	require.True(f.t, selected.Spec.NeedsPreparedInput)
}

func (f fanoutFrontierFixture) apply(event ChoreographyEvent) {
	f.t.Helper()
	event.Sequence = f.a.cursor.Sequence + 1
	event.LedgerOID = fmt.Sprintf("fanout-ledger-%d", event.Sequence)
	event.GraphRootOID = shareJointRoot
	page := ChoreographyEventPage{Events: []ChoreographyEvent{event},
		Cursor: ChoreographyEventCursor{OID: event.LedgerOID, Sequence: event.Sequence}}
	for _, frontier := range []*ChoreographyFrontier{f.a, f.b} {
		require.NoError(f.t, frontier.ApplyEventPage(page), "%s %s on %s", event.Kind, event.Task, frontier.node)
	}
}

func (f fanoutFrontierFixture) claim(frontier *ChoreographyFrontier, name string) {
	f.t.Helper()
	task := frontier.tasks[name]
	require.Equal(f.t, name+"-prepared", frontier.PreparedInputOID(name))
	digest, providers, tip, err := frontier.ReadyClaimInputs(name)
	require.NoError(f.t, err)
	require.NotEmpty(f.t, digest)
	require.Equal(f.t, task.spec.ReservationOID, tip)
	if name != fanoutProvider {
		require.Equal(f.t, []string{fanoutProvider + "-output"}, providers)
	}
	f.apply(ChoreographyEvent{Kind: ChoreographyClaimAccepted, Task: name, Package: task.spec.Package,
		Node: frontier.node, Attempt: 1, TaskOID: name + "-claim", PriorTaskOID: task.tipOID,
		AssignmentOID: name + "-assignment", PickupID: NewChoreographyPickupID()})
}

func (f fanoutFrontierFixture) finish(name string, succeeded bool) {
	f.t.Helper()
	task := f.a.tasks[name]
	pickup := task.pickups[task.currentPickupID]
	result := ChoreographyEvent{Kind: ChoreographyResultAccepted, Task: name, Package: task.spec.Package,
		Node: pickup.node, Attempt: 1, PickupID: task.currentPickupID, ClaimOID: task.tipOID,
		TaskOID: task.tipOID, PriorTaskOID: task.tipOID, ResultReceiptOID: name + "-receipt",
		OutputOID: name + "-output", ProposalID: name + "-result", ProposalDigest: name + "-result-digest"}
	f.apply(result)
	result.Kind, result.TaskOID, result.Succeeded = ChoreographyTerminal, name+"-terminal", succeeded
	f.apply(result)
	if name == fanoutProvider {
		for _, frontier := range []*ChoreographyFrontier{f.a, f.b} {
			require.Equal(f.t, 1, frontier.tasks[fanoutConsumerA].remaining)
			require.Equal(f.t, 1, frontier.tasks[fanoutConsumerB].remaining)
		}
	}
	settlement := ChoreographyEvent{Kind: ChoreographyTaskPackageSettled, Task: name, Package: task.spec.Package,
		Attempt: 1, TaskOID: result.TaskOID, PriorTaskOID: result.TaskOID}
	if !succeeded {
		settlement.PackageOutcome = frontierPackageOutcomeFailed
	}
	f.apply(settlement)
}

func (f fanoutFrontierFixture) prepare(name string) {
	f.t.Helper()
	task := f.a.tasks[name]
	f.apply(ChoreographyEvent{Kind: ChoreographyFrameReady, Task: name, Package: task.spec.Package,
		Attempt: 1, TaskOID: task.tipOID, PriorTaskOID: task.tipOID, PreparedInputOID: name + "-prepared"})
}

func TestCompiledFrontierFanoutHandoff(t *testing.T) {
	t.Run("ordinary picks split the two ready consumers", func(t *testing.T) {
		f := newFanoutFrontierFixture(t, false)
		f.finish(fanoutProvider, true)
		for _, frontier := range []*ChoreographyFrontier{f.a, f.b} {
			require.Zero(t, frontier.tasks[fanoutConsumerA].remaining)
			require.Zero(t, frontier.tasks[fanoutConsumerB].remaining)
			require.Zero(t, frontier.shareClaimedWeight[f.a.node])
		}
		f.prepare(fanoutConsumerA)
		f.prepare(fanoutConsumerB)
		pickA, pickB := selectSpread(t, f.a), selectSpread(t, f.b)
		t.Logf("provider settled; ordinary picks: %s=%s %s=%s", f.a.node, pickA, f.b.node, pickB)
		require.Equal(t, fanoutConsumerA, pickA)
		require.Equal(t, fanoutConsumerB, pickB)
	})

	t.Run("busy worker cannot hold the other consumer ahead", func(t *testing.T) {
		for _, claimVisible := range []bool{false, true} {
			t.Run(fmt.Sprintf("first consumer claim visible=%t", claimVisible), func(t *testing.T) {
				f := newFanoutFrontierFixture(t, false)
				f.finish(fanoutProvider, true)
				f.prepare(fanoutConsumerB)
				require.Equal(t, fanoutConsumerB, selectSpread(t, f.a))
				if claimVisible {
					f.claim(f.a, fanoutConsumerB)
					require.Equal(t, 1, f.a.shareClaimedWeight[f.a.node])
				}
				f.prepare(fanoutConsumerA)
				require.Zero(t, f.a.shareLastClaim[f.b.node])
				require.Zero(t, f.a.shareClaimedWeight[f.b.node])
				pickAhead := selectAhead(t, f.a, fanoutConsumerB, 1)
				pickB := selectSpread(t, f.b)
				t.Logf("running=%s on %s ahead=%q free=%s ordinary=%q", fanoutConsumerB, f.a.node, pickAhead, f.b.node, pickB)
				require.Empty(t, pickAhead)
				if claimVisible {
					require.Equal(t, fanoutConsumerA, pickB)
				} else {
					// Before B sees the first claim it can still select
					// conzb under its independent view and lose admission.
					require.Equal(t, fanoutConsumerB, pickB)
				}
			})
		}
	})

	t.Run("ordinary selection can put both consumers on one worker", func(t *testing.T) {
		f := newFanoutFrontierFixture(t, false)
		f.finish(fanoutProvider, true)
		f.prepare(fanoutConsumerB)
		require.Equal(t, fanoutConsumerB, selectSpread(t, f.a))
		f.claim(f.a, fanoutConsumerB)
		f.prepare(fanoutConsumerA)
		require.Empty(t, selectAhead(t, f.a, fanoutConsumerB, 1))
		f.finish(fanoutConsumerB, false)
		require.Zero(t, f.a.shareClaimedWeight[f.a.node], "the first consumer's result freed A")
		pickA := selectSpread(t, f.a)
		require.Equal(t, fanoutConsumerA, pickA)
		f.claim(f.a, fanoutConsumerA)
		_, found, err := f.b.SelectReady()
		require.NoError(t, err)
		require.False(t, found)
		require.Zero(t, f.b.shareLastClaim[f.b.node])
		t.Logf("ordinary ordering: %s finished %s, then claimed %s; %s had no claim", f.a.node, fanoutConsumerB, pickA, f.b.node)
	})
}
