//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	claimAheadTestRunning = "lib:build"
	// claimAheadTestLostAnswer is the default answer: the proposal stays
	// pending, as for any claim whose answer was lost.
	claimAheadTestLostAnswer = "the answer was lost"
)

// workerClaimAheadFixture is a full node of two slots in a compilation run that
// signs claims held ahead: lib:build runs, another task holds the second
// slot, and api:build and cli:build are ready.
type workerClaimAheadFixture struct {
	*compiledRefreshFixture
	running *claimedTask
	answer  func(ChoreographyClaimProposal) (ChoreographyReceipt, error)
}

func newWorkerClaimAheadFixture(t *testing.T) *workerClaimAheadFixture {
	t.Helper()
	base := newCompiledRefreshFixture(t)
	binding := base.run.binding
	var tasks []ChoreographyTaskSpec
	var policies []ChoreographyPackagePolicy
	for _, name := range []string{claimAheadTestRunning, "api:build", "cli:build"} {
		pkg, _, _ := strings.Cut(name, ":")
		tasks = append(tasks, ChoreographyTaskSpec{Task: name, Package: pkg, Kind: KindBuild,
			Branch: FormatChoreographyTaskBranch(binding.Run, name), ReservationOID: strings.Repeat("a", 40),
			Weight: 1, TemplateDigest: strings.Repeat("b", 64), EligibleNodes: []string{base.worker.Node},
			Placement: PlacementWorker, Budget: ChoreographyBudgetBuild})
		policies = append(policies, ChoreographyPackagePolicy{
			Package: pkg, Mode: KindRun, OnError: packagePolicyContinueOnError,
		})
	}
	frontier, err := NewChoreographyFrontier(ChoreographyFrontierOptions{Binding: binding, Node: base.worker.Node,
		Tasks: tasks})
	require.NoError(t, err)
	outcomes, err := NewChoreographyPackageOutcomeEvaluator(policies)
	require.NoError(t, err)
	require.NoError(t, frontier.AttachOutcomePolicy(outcomes))
	cursor := base.run.frontier.cursor
	require.NoError(t, frontier.ApplyEventPage(ChoreographyEventPage{Cursor: cursor, Events: []ChoreographyEvent{{
		Sequence: cursor.Sequence, Kind: ChoreographyClaimAccepted, Task: claimAheadTestRunning, Attempt: 1,
		Node: base.worker.Node, TaskOID: strings.Repeat("9", 40)}}}))
	frontier.graphRootOID, frontier.initialized, frontier.started = base.run.rootOID, true, true
	base.run.frontier = frontier
	base.run.bootstrap.ClaimsAhead = true
	base.worker.compiledRuns = map[string]*workerCompiledRun{binding.Run: base.run}
	fixture := &workerClaimAheadFixture{compiledRefreshFixture: base}
	base.client.claim = func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
		base.proposals = append(base.proposals, proposal)
		return fixture.answer(proposal)
	}
	fixture.answer = func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
		return ChoreographyReceipt{}, errors.New(claimAheadTestLostAnswer)
	}
	for _, task := range []string{claimAheadTestRunning, "other:build"} {
		taskBinding := binding
		if task != claimAheadTestRunning {
			// Its running command certifies the second token but is not a
			// predecessor of work in this run.
			taskBinding.Run += "-other"
		}
		lease, ok, err := base.worker.NodeSlots.TryReserve(t.Context(),
			handoverTestIntentFor(taskBinding, base.worker.Node, task, 1))
		require.NoError(t, err)
		require.True(t, ok)
		base.worker.slots <- struct{}{}
		branch := FormatChoreographyTaskBranch(taskBinding.Run, task)
		running := &claimedTask{assignment: Assignment{Header: Header{Run: taskBinding.Run,
			Generation: taskBinding.Generation, Task: task, Attempt: 1, Branch: branch}},
			tip: ChainTip{Branch: branch}, claimed: strings.Repeat("9", 40),
			slotLease: lease, commandEnd: make(chan struct{})}
		running.reportPhase(KindBuild, true)
		t.Cleanup(base.worker.registerClaim(running))
		if task == claimAheadTestRunning {
			fixture.running = running
		}
	}
	return fixture
}

func (fixture *workerClaimAheadFixture) requireUsed(t *testing.T, used, leases int) {
	t.Helper()
	held, err := fixture.worker.NodeSlots.Held(t.Context())
	require.NoError(t, err)
	require.Len(t, held, leases)
	summary, err := fixture.worker.NodeSlots.readSummary()
	require.NoError(t, err)
	require.Equal(t, used, summary.Used)
}

// pick runs one selection pass. A lost answer is reported and leaves the
// proposal pending.
func (fixture *workerClaimAheadFixture) pick(t *testing.T) {
	t.Helper()
	if _, err := fixture.worker.pickCompiledTasks(t.Context(), fixture.run); err != nil {
		require.ErrorContains(t, err, claimAheadTestLostAnswer)
	}
}

// TestFullNodeProposesOneClaimAheadOnTheRunningTasksLease: with both slots
// busy, the node proposes one claim held ahead whose intent takes over the
// running task's lease weight and in-process slot; its used capacity stays
// at two, and it proposes no second claim ahead while the first is pending.
func TestFullNodeProposesOneClaimAheadOnTheRunningTasksLease(t *testing.T) {
	fixture := newWorkerClaimAheadFixture(t)
	fixture.pick(t)
	require.Len(t, fixture.proposals, 1)
	assert.Equal(t, "api:build", fixture.proposals[0].Task)
	pending := fixture.run.pending["api:build"]
	require.NotNil(t, pending)
	require.NotNil(t, pending.ahead)
	assert.Same(t, fixture.running, pending.ahead.predecessor)
	assert.True(t, fixture.running.hasHandedOverSlot())
	fixture.requireUsed(t, 2, 3)
	require.Len(t, fixture.worker.slots, 2)

	fixture.pick(t)
	require.Len(t, fixture.proposals, 2, "the lost answer is asked again")
	assert.Equal(t, fixture.proposals[0], fixture.proposals[1], "with the same proposal")
	assert.Nil(t, fixture.run.pending["cli:build"], "no second claim ahead")
	fixture.worker.releaseTaskSlot(fixture.running)
	require.Len(t, fixture.worker.slots, 2, "the running task's goroutine leaves its slot to the claim held ahead")
}

// TestRefusedClaimAheadLeavesTheRunningTaskItsSlot: a refusal releases the
// intent and frees nothing the running task's lease holds; the running task
// keeps its in-process slot, and no other claim is proposed ahead of it.
func TestRefusedClaimAheadLeavesTheRunningTaskItsSlot(t *testing.T) {
	fixture := newWorkerClaimAheadFixture(t)
	fixture.answer = func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
		return fixture.refusal(t, proposal, ChoreographyRefusalBusy), nil
	}
	fixture.pick(t)
	require.Len(t, fixture.proposals, 1)
	assert.Nil(t, fixture.run.pending["api:build"])
	assert.False(t, fixture.running.hasHandedOverSlot())
	fixture.requireUsed(t, 2, 2)
	require.Len(t, fixture.worker.slots, 2)
	fixture.pick(t)
	require.Len(t, fixture.proposals, 1, "one claim ahead of each running task")
	fixture.worker.releaseTaskSlot(fixture.running)
	require.Len(t, fixture.worker.slots, 1, "the running task gives its own slot back")
}

// TestClaimAheadWaitsWhileTheRunningLeaseIsInAHandover: where the running
// task's lease still takes part in a hand-over, nothing is proposed, the
// selected task goes back without counting as put back, so the share keeps
// the order the first node reads, and the running task may still have a
// claim held ahead of it once that hand-over ends.
func TestClaimAheadWaitsWhileTheRunningLeaseIsInAHandover(t *testing.T) {
	fixture := newWorkerClaimAheadFixture(t)
	_, ok, err := fixture.worker.NodeSlots.TryReserveHandover(t.Context(), fixture.running.slotLease,
		handoverTestIntentFor(fixture.run.binding, fixture.worker.Node, "earlier:build", 1))
	require.NoError(t, err)
	require.True(t, ok)
	fixture.pick(t)
	assert.Empty(t, fixture.proposals)
	assert.False(t, fixture.running.hasHandedOverSlot())
	fixture.running.slotMu.Lock()
	isTried := fixture.running.isAheadTried
	fixture.running.slotMu.Unlock()
	assert.False(t, isTried, "no claim was proposed ahead of the running task")
	for _, name := range []string{"api:build", "cli:build"} {
		task := fixture.run.frontier.tasks[name]
		assert.Equal(t, frontierReady, task.state, name)
		assert.Zero(t, task.putBackCount, name)
	}
	require.Len(t, fixture.worker.slots, 2)
}

// TestRefusalAfterTheRunningTaskEndedReleasesItsSlot: where the running
// task's goroutine already left its slot to the claim held ahead, the
// claim's refusal releases that slot.
func TestRefusalAfterTheRunningTaskEndedReleasesItsSlot(t *testing.T) {
	fixture := newWorkerClaimAheadFixture(t)
	fixture.pick(t)
	require.NotNil(t, fixture.run.pending["api:build"])
	fixture.worker.releaseTaskSlot(fixture.running)
	require.NoError(t, fixture.worker.settleClaimedNodeSlot(t.Context(), fixture.running, continuationTestSettleOID))
	fixture.requireUsed(t, 2, 2)
	fixture.answer = func(proposal ChoreographyClaimProposal) (ChoreographyReceipt, error) {
		return fixture.refusal(t, proposal, ChoreographyRefusalBusy), nil
	}
	fixture.pick(t)
	assert.Nil(t, fixture.run.pending["api:build"])
	fixture.requireUsed(t, 1, 1)
	require.Len(t, fixture.worker.slots, 1)
}

// TestNoClaimAheadWhereTheRunOrTheRunningTaskDoesNotAdmitIt: no claim held
// ahead in a run whose bootstrap does not sign it, in interpretation, or
// ahead of a task whose command has ended.
func TestNoClaimAheadWhereTheRunOrTheRunningTaskDoesNotAdmitIt(t *testing.T) {
	for _, test := range []struct {
		name   string
		adjust func(*workerClaimAheadFixture)
	}{
		{name: "unsigned", adjust: func(f *workerClaimAheadFixture) { f.run.bootstrap.ClaimsAhead = false }},
		{name: "interpretation", adjust: func(f *workerClaimAheadFixture) { f.run.interpreted = &InterpretedRun{} }},
		{name: "command ended", adjust: func(f *workerClaimAheadFixture) {
			f.running.markProcessGroupEnded()
			f.worker.signalCommandEnd(f.running)
		}},
		{name: "drain", adjust: func(f *workerClaimAheadFixture) { f.run.frontier.draining = true }},
	} {
		t.Run(test.name, func(t *testing.T) {
			fixture := newWorkerClaimAheadFixture(t)
			test.adjust(fixture)
			fixture.pick(t)
			assert.Empty(t, fixture.proposals)
			assert.False(t, fixture.running.hasHandedOverSlot())
			fixture.requireUsed(t, 2, 2)
		})
	}
}

// TestGrantedClaimAheadWaitsForTheRunningCommand: a granted claim held
// ahead starts nothing, and asks nothing of the first node, until the
// running task's command has ended.
func TestGrantedClaimAheadWaitsForTheRunningCommand(t *testing.T) {
	fixture := newWorkerClaimAheadFixture(t)
	fixture.pick(t)
	pending := fixture.run.pending["api:build"]
	require.NotNil(t, pending)
	pending.ahead.assignment = &Assignment{}
	asked := len(fixture.proposals)
	settled, err := fixture.worker.settleCompiledClaim(t.Context(), fixture.run, pending)
	require.NoError(t, err)
	assert.Equal(t, compiledClaimUnsettled, settled)
	assert.Len(t, fixture.proposals, asked)
	assert.Same(t, pending, fixture.run.pending["api:build"])
}

// TestCommandEndTellsAnUnsettledProcessGroupApart: a command that never
// started or whose process group ended lets a claim held ahead start; one
// that started and left its process group not known stopped does not. The
// poll is woken at a command's end only where a claim held ahead waits.
func TestCommandEndTellsAnUnsettledProcessGroupApart(t *testing.T) {
	worker := &Worker{}
	worker.feedNotifications()
	never := &claimedTask{commandEnd: make(chan struct{})}
	isEnded, isUnsettled := never.commandEndState()
	require.False(t, isEnded)
	worker.settleCommandEnd(never)
	isEnded, isUnsettled = never.commandEndState()
	assert.True(t, isEnded)
	assert.False(t, isUnsettled)

	stuck := &claimedTask{commandEnd: make(chan struct{})}
	stuck.reportPhase("build", true)
	worker.settleCommandEnd(stuck)
	isEnded, isUnsettled = stuck.commandEndState()
	assert.True(t, isEnded)
	assert.True(t, isUnsettled)

	ended := &claimedTask{commandEnd: make(chan struct{})}
	ended.reportPhase("build", true)
	ended.markProcessGroupEnded()
	worker.signalCommandEnd(ended)
	worker.settleCommandEnd(ended)
	isEnded, isUnsettled = ended.commandEndState()
	assert.True(t, isEnded)
	assert.False(t, isUnsettled, "the first end decides")
	assert.False(t, ended.handOverAheadSlot(), "no claim is held ahead of an ended command")
	assert.Empty(t, worker.feedWake, "no claim held ahead waited: the poll is not woken")

	awaited := &claimedTask{commandEnd: make(chan struct{}), slotLease: NodeSlotLease{ID: "lease"}}
	require.True(t, awaited.handOverAheadSlot())
	awaited.markAheadTried()
	worker.signalCommandEnd(awaited)
	assert.Len(t, worker.feedWake, 1, "the claim held ahead of the task is started at once")
}

// TestClaimAheadDeadlineCountsFromTheGrant: the deadline of a claim held
// ahead starts at its grant, so a wait that outlasts it leaves no time.
func TestClaimAheadDeadlineCountsFromTheGrant(t *testing.T) {
	expired, stop := resolveTaskDeadlineFrom(t.Context(), 1, time.Now().Add(-2*time.Second))
	defer stop()
	assert.Error(t, expired.Err())
	fresh, stopFresh := resolveTaskDeadlineFrom(t.Context(), 60, time.Time{})
	defer stopFresh()
	deadline, ok := fresh.Deadline()
	require.True(t, ok)
	assert.WithinDuration(t, time.Now().Add(time.Minute), deadline, 5*time.Second)
}
