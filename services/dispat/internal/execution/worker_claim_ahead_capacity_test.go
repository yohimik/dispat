// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build linux || darwin

package execution

import (
	"bytes"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	claimAheadCapacityThemeTask    = "theme:5:"
	claimAheadCapacityPublishTask  = "theme:publish"
	claimAheadCapacityFinishedTask = "theme:1:"
	claimAheadCapacityCoreTask     = "core:1:"
)

// TestClaimAheadWaitsForRunningCapacity replays the release restoration's
// reporting gap. Its finished build still owns a slot while the continuation
// on the second slot runs and an independent core task is ready.
func TestClaimAheadWaitsForRunningCapacity(t *testing.T) {
	for _, order := range []struct {
		name              string
		releaseBeforePick bool
		unregisterBefore  bool
	}{
		{name: "ended command still registered"},
		{name: "slot already returned", releaseBeforePick: true},
		{name: "unregistered before slot return", unregisterBefore: true},
	} {
		t.Run(order.name, func(t *testing.T) {
			scenario := newClaimAheadCapacityScenario(t)
			if order.unregisterBefore {
				scenario.unregisterOriginal()
			}
			if !order.releaseBeforePick {
				scenario.requireNoSelection(t)
				scenario.requireSlotUse(t, 2, 2)
			}
			scenario.releaseOriginal(t)
			select {
			case <-scenario.worker.pollNotifications():
			default:
				t.Fatal("returning the reporting build's slot must wake the picker")
			}
			core := scenario.pickCore(t)
			require.Nil(t, core.ahead, "the vacant slot must be used by an ordinary proposal")
			require.False(t, scenario.theme.hasHandedOverSlot())
			ended, _ := scenario.theme.commandEndState()
			require.False(t, ended, "core took the ordinary slot while the theme test was still running")
			scenario.requireSlotUse(t, 2, 2)
		})
	}
}

// TestClaimAheadWaitsForTheBoundRunningCommand checks unaccepted and not-yet-
// started owners first, then grants exactly one claim ahead when both local
// slots run. The grant's command still waits for the selected predecessor.
func TestClaimAheadWaitsForTheBoundRunningCommand(t *testing.T) {
	scenario := newClaimAheadCapacityScenario(t)
	scenario.releaseOriginal(t)
	otherBinding := scenario.run.binding
	otherBinding.Run += "-other"
	const otherTask = "independent:build"
	lease := takeClaimAheadCapacitySlot(t, scenario.worker, otherBinding, otherTask, KindBuild)
	scenario.requireNoSelection(t)
	scenario.requireSlotUse(t, 2, 2)
	other := newClaimAheadCapacityTask(otherBinding, otherTask, KindBuild, "", strings.Repeat("c", 40), lease)
	t.Cleanup(scenario.worker.registerClaim(other))
	scenario.requireNoSelection(t)

	other.reportPhase(KindBuild, true)
	core := scenario.pickCore(t)
	require.NotNil(t, core.ahead)
	require.Same(t, scenario.theme, core.ahead.predecessor, "the other running claim belongs to another run")
	require.True(t, scenario.theme.hasHandedOverSlot())
	require.False(t, other.hasHandedOverSlot())
	require.NotZero(t, core.ahead.grantedAt)
	scenario.requireSlotUse(t, 2, 3)

	mailbox, ok := scenario.worker.Mailbox.(*fakeMailbox)
	require.True(t, ok)
	// Supply the assignment at the post-fetch seam. The start path performs
	// its own branch reread, recorded by this mailbox, once eligible.
	assignment := &Assignment{Header: Header{Run: scenario.run.binding.Run, Task: claimAheadCapacityCoreTask,
		Attempt: 1, Branch: core.proposal.Branch}}
	settled, err := scenario.worker.holdGrantedAhead(t.Context(), scenario.run, core, assignment, scenario.coreGrant)
	require.NoError(t, err)
	require.Equal(t, compiledClaimUnsettled, settled)
	require.Empty(t, mailbox.rereads)

	other.markProcessGroupEnded()
	scenario.worker.signalCommandEnd(other)
	scenario.worker.releaseTaskSlot(other)
	progress, err := scenario.worker.pickCompiledTasks(t.Context(), scenario.run)
	require.NoError(t, err)
	require.False(t, progress)
	require.Same(t, core, scenario.run.pending[claimAheadCapacityCoreTask])
	require.Len(t, scenario.proposals, 1, "the spare token caused no second proposal")
	require.Empty(t, mailbox.rereads, "unrelated command end cannot authorize the granted command")

	scenario.theme.markProcessGroupEnded()
	scenario.worker.signalCommandEnd(scenario.theme)
	_, err = scenario.worker.pickCompiledTasks(t.Context(), scenario.run)
	require.NoError(t, err)
	require.Equal(t, []string{core.proposal.Branch}, mailbox.rereads,
		"only the granted claim's own predecessor end permits the start-authority branch reread")
}

type claimAheadCapacityScenario struct {
	*compiledRefreshFixture
	original           *claimedTask
	unregisterOriginal func()
	theme              *claimedTask
	finalityOID        string
	coreGrant          ChoreographyReceipt
}

func newClaimAheadCapacityScenario(t *testing.T) *claimAheadCapacityScenario {
	t.Helper()
	ctx := t.Context()
	fixture := newCompiledRefreshFixture(t)
	worker, run := fixture.worker, fixture.run
	run.bootstrap.ClaimsAhead = true
	worker.compiledRuns = map[string]*workerCompiledRun{run.binding.Run: run}

	themeSpec := claimAheadCapacityTaskSpec(run.binding, worker.Node, claimAheadCapacityThemeTask, claimAheadCapacityFinishedTask)
	themeSpec.Kind, themeSpec.Stage = KindStage, "test"
	frontier, err := NewCompiledChoreographyFrontier(CompiledChoreographyFrontierOptions{
		Binding: run.binding, GraphRootOID: run.rootOID,
		Node: ChoreographyRuntimeNode{Name: worker.Node, Platform: "linux/amd64", Capacity: 2}, Tasks: []ChoreographyTaskSpec{
			themeSpec,
			{Task: claimAheadCapacityPublishTask, Package: "theme", Kind: "publish", ExecutorOwned: true, LocalAuthority: true,
				Weight: 1, Budget: ChoreographyBudgetPublish, Placement: PlacementOrchestrator,
				Branch:         FormatChoreographyTaskBranch(run.binding.Run, claimAheadCapacityPublishTask),
				ReservationOID: strings.Repeat("a", 40), Predecessors: []string{claimAheadCapacityThemeTask}},
			claimAheadCapacityTaskSpec(run.binding, worker.Node, claimAheadCapacityFinishedTask),
			claimAheadCapacityTaskSpec(run.binding, worker.Node, claimAheadCapacityCoreTask),
		},
	})
	require.NoError(t, err)
	run.frontier = frontier
	policy, err := NewChoreographyPackageOutcomeEvaluator([]ChoreographyPackagePolicy{
		{Package: "theme", Mode: KindRun, OnError: packagePolicyContinueOnError},
		{Package: "core", Mode: KindRun, OnError: packagePolicyContinueOnError},
	})
	require.NoError(t, err)
	require.NoError(t, frontier.AttachOutcomePolicy(policy))

	original, unregister := registerClaimAheadCapacityTask(t, worker, run, claimAheadCapacityFinishedTask, KindBuild, "", strings.Repeat("1", 40))
	original.markProcessGroupEnded()
	worker.signalCommandEnd(original)
	require.Len(t, worker.slots, 1)

	claimCursor := ChoreographyEventCursor{OID: run.membershipEpoch, Sequence: 3}
	require.NoError(t, frontier.ApplyEventPage(ChoreographyEventPage{
		Cursor: claimCursor, Head: claimCursor, Events: []ChoreographyEvent{
			{Sequence: 1, Kind: ChoreographyInitializationComplete, Task: choreographyRunTaskID,
				TaskOID: run.rootOID, GraphRootOID: run.rootOID},
			{Sequence: 2, Kind: ChoreographyExecutionStarted, Task: choreographyRunTaskID,
				TaskOID: run.rootOID, GraphRootOID: run.rootOID, AdmissionDeadlineUTC: "deadline"},
			{Sequence: 3, Kind: ChoreographyClaimAccepted, Task: claimAheadCapacityFinishedTask, Package: "theme",
				Attempt: 1, Node: worker.Node, TaskOID: original.claimed, GraphRootOID: run.rootOID,
				PriorTaskOID: strings.Repeat("a", 40), AssignmentOID: strings.Repeat("b", 40)},
		},
	}))

	finalityOID := strings.Repeat("3", 40)
	outputOID := strings.Repeat("4", 40)
	resultOID := strings.Repeat("7", 40)
	themeClaimOID := strings.Repeat("2", 40)
	themeAssignmentOID := strings.Repeat("b", 40)
	settlementOID := strings.Repeat("8", 40)
	first := &fakeContinuationReturn{fakeWorkerReturn: fixture.client}
	run.channel.client = first
	first.answers = []func(ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationReply, error){
		func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, ChoreographyContinuationReply, error) {
			require.Equal(t, claimAheadCapacityThemeTask, proposal.Task)
			return ChoreographyReceipt{Kind: choreographyResultKind, Accepted: true, OID: resultOID},
				ChoreographyContinuationReply{IsAnswered: true, Receipt: ChoreographyReceipt{
					GraphRootOID: run.rootOID, Accepted: true, OID: themeClaimOID, AssignmentOID: themeAssignmentOID,
					Cursor: ChoreographyEventCursor{OID: strings.Repeat("9", 40), Sequence: 7},
				}}, nil
		},
	}
	offer, err := worker.offerContinuation(ctx, original)
	require.NoError(t, err)
	require.NotNil(t, offer)
	require.Equal(t, claimAheadCapacityThemeTask, offer.proposal.Task, "the result carries the now-ready theme stage")
	require.True(t, offer.proposal.Continuation)
	require.NotEmpty(t, offer.proposal.PickupID)
	continued := run.pending[claimAheadCapacityThemeTask]
	require.NotNil(t, continued)
	require.NotEqual(t, original.slotLease.ID, continued.lease.ID)
	require.False(t, continued.isHandedOver, "theme:5 reserved the second ordinary slot")
	require.False(t, original.hasHandedOverSlot(), "the reporting theme:1 kept its original token")
	require.Len(t, worker.slots, 2)
	_, err = worker.submitResultWithContinuation(ctx, original, run.channel,
		ChoreographyResultProposal{ChoreographyRunBinding: run.binding, Task: claimAheadCapacityFinishedTask, ProposalID: "theme-result"},
		bytes.NewReader(nil), offer)
	require.NoError(t, err)
	require.Len(t, first.submissions, 1)

	cursor := ChoreographyEventCursor{OID: strings.Repeat("9", 40), Sequence: 7}
	require.NoError(t, frontier.ApplyEventPage(ChoreographyEventPage{Cursor: cursor, Head: cursor, Events: []ChoreographyEvent{
		{Sequence: 4, Kind: ChoreographyResultAccepted, Task: claimAheadCapacityFinishedTask, Package: "theme",
			Attempt: 1, Node: worker.Node, TaskOID: resultOID, OutputOID: outputOID,
			ProposalID: "theme-result", ProposalDigest: strings.Repeat("9", 64)},
		{Sequence: 5, Kind: ChoreographyTerminal, Task: claimAheadCapacityFinishedTask, Package: "theme",
			Attempt: 1, Node: worker.Node, TaskOID: finalityOID, ResultReceiptOID: resultOID,
			OutputOID: outputOID, Succeeded: true, GraphRootOID: run.rootOID},
		{Sequence: 6, LedgerOID: settlementOID, Kind: ChoreographyTaskPackageSettled,
			Task: claimAheadCapacityFinishedTask, Package: "theme", Attempt: 1, TaskOID: finalityOID,
			PriorTaskOID: finalityOID, GraphRootOID: run.rootOID},
		{Sequence: 7, Kind: ChoreographyClaimAccepted, Task: claimAheadCapacityThemeTask, Package: "theme",
			Attempt: 1, Node: worker.Node, TaskOID: themeClaimOID, GraphRootOID: run.rootOID,
			PriorTaskOID: themeSpec.ReservationOID, AssignmentOID: themeAssignmentOID,
			PickupID: offer.proposal.PickupID, SettlementLedgerOID: settlementOID},
	}}))
	require.True(t, frontier.IsTaskPackageSettled(claimAheadCapacityFinishedTask))
	_, applied, err := deriveContinuationIdentity(run, continued, themeClaimOID)
	require.NoError(t, err)
	require.True(t, applied, "the feed links theme:5 to theme:1 package settlement")
	// A fake mailbox deliberately stops compiled continuation startup at the
	// carrier fetch. Carry the exact reservation into the running fixture here.
	settled, err := worker.settleContinuationClaim(ctx, run, continued)
	require.ErrorContains(t, err, compiledNoticeMailboxError)
	require.Equal(t, compiledClaimUnsettled, settled)
	delete(run.pending, claimAheadCapacityThemeTask)
	theme := newClaimAheadCapacityTask(run.binding, claimAheadCapacityThemeTask, KindStage, "test", themeClaimOID, continued.lease)
	theme.claimsAhead = true
	theme.reportPhase("test", true)
	t.Cleanup(worker.registerClaim(theme))
	require.Empty(t, frontier.claimableReadied(frontier.tasks[claimAheadCapacityThemeTask]),
		"theme publish belongs to the executor and cannot be a worker continuation")
	require.Equal(t, frontierReady, frontier.tasks[claimAheadCapacityCoreTask].state)
	require.Empty(t, run.pending)
	require.Equal(t, 1, frontier.tasks[claimAheadCapacityPublishTask].remaining, "theme is still unresolved")

	scenario := &claimAheadCapacityScenario{compiledRefreshFixture: fixture, original: original,
		unregisterOriginal: unregister, theme: theme, finalityOID: finalityOID}
	fixture.client.claim = func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
		fixture.proposals = append(fixture.proposals, proposal)
		query, err := FormatClaimReceiptQuery(proposal)
		require.NoError(t, err)
		scenario.coreGrant = testReturnReceipt(choreographyClaimKind, run.binding, proposal.Task, proposal.Attempt,
			proposal.Node, proposal.Branch, proposal.ProposalID, query.ProposalDigest, strings.Repeat("5", 40))
		scenario.coreGrant.GraphRootOID = run.rootOID
		scenario.coreGrant.AssignmentOID = strings.Repeat("6", 40)
		return scenario.coreGrant, nil
	}
	scenario.requireSlotUse(t, 2, 2)
	return scenario
}

func (s *claimAheadCapacityScenario) requireSlotUse(t *testing.T, used, leases int) {
	t.Helper()
	summary, err := s.worker.NodeSlots.readSummary()
	require.NoError(t, err)
	require.Equal(t, used, summary.Used)
	require.Len(t, s.worker.slots, used, "local tokens agree with the slot journal")
	held, err := s.worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	require.Len(t, held, leases)
}

func (s *claimAheadCapacityScenario) requireNoSelection(t *testing.T) {
	t.Helper()
	progress, err := s.worker.pickCompiledTasks(t.Context(), s.run)
	require.NoError(t, err)
	require.False(t, progress)
	require.Empty(t, s.proposals)
	require.Empty(t, s.run.pending)
	require.Equal(t, frontierReady, s.run.frontier.tasks[claimAheadCapacityCoreTask].state)
	require.False(t, s.theme.hasHandedOverSlot())
	require.False(t, s.theme.isAheadTried)
}

func (s *claimAheadCapacityScenario) releaseOriginal(t *testing.T) {
	t.Helper()
	require.NoError(t, s.worker.settleClaimedNodeSlot(t.Context(), s.original, s.finalityOID))
	s.worker.releaseTaskSlot(s.original)
	s.requireSlotUse(t, 1, 1)
}

func (s *claimAheadCapacityScenario) pickCore(t *testing.T) *workerCompiledClaim {
	t.Helper()
	// An accepted receipt reaches the assignment carrier fetch: the fake
	// mailbox deliberately stops the production path there.
	_, err := s.worker.pickCompiledTasks(t.Context(), s.run)
	require.ErrorContains(t, err, compiledNoticeMailboxError)
	require.Len(t, s.proposals, 1)
	require.Equal(t, claimAheadCapacityCoreTask, s.proposals[0].Task)
	pending := s.run.pending[claimAheadCapacityCoreTask]
	require.NotNil(t, pending)
	return pending
}

func claimAheadCapacityTaskSpec(binding ChoreographyRunBinding, node, task string, predecessors ...string) ChoreographyTaskSpec {
	pkg, _, _ := strings.Cut(task, ":")
	return ChoreographyTaskSpec{Task: task, Package: pkg, Kind: KindBuild,
		Branch: FormatChoreographyTaskBranch(binding.Run, task), ReservationOID: strings.Repeat("a", 40),
		Weight: 1, TemplateDigest: strings.Repeat("b", 64), EligibleNodes: []string{node},
		Placement: PlacementWorker, Budget: ChoreographyBudgetBuild, Predecessors: predecessors}
}

func takeClaimAheadCapacitySlot(t *testing.T, worker *Worker, binding ChoreographyRunBinding, task, kind string) NodeSlotLease {
	t.Helper()
	intent := handoverTestIntentFor(binding, worker.Node, task, 1)
	intent.Recovery.Kind = kind
	lease, ok, err := worker.NodeSlots.TryReserve(t.Context(), intent)
	require.NoError(t, err)
	require.True(t, ok)
	worker.slots <- struct{}{}
	return lease
}

func registerClaimAheadCapacityTask(t *testing.T, worker *Worker, run *workerCompiledRun, task, kind, stage, claimOID string) (*claimedTask, func()) {
	t.Helper()
	lease := takeClaimAheadCapacitySlot(t, worker, run.binding, task, kind)
	running := newClaimAheadCapacityTask(run.binding, task, kind, stage, claimOID, lease)
	running.reportPhase(kind, true)
	unregister := worker.registerClaim(running)
	t.Cleanup(unregister)
	return running, unregister
}

func newClaimAheadCapacityTask(binding ChoreographyRunBinding, task, kind, stage, claimOID string,
	lease NodeSlotLease) *claimedTask {
	branch := FormatChoreographyTaskBranch(binding.Run, task)
	return &claimedTask{assignment: Assignment{Header: Header{Run: binding.Run,
		Generation: binding.Generation, Kind: kind, Task: task, Attempt: 1, Branch: branch}, Stage: stage},
		tip: ChainTip{Branch: branch}, claimed: claimOID, slotLease: lease, commandEnd: make(chan struct{})}
}
