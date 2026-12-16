// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	readyPreparationTestBound   = 5 * time.Second
	readyPreparationTestPoll    = 5 * time.Millisecond
	readyPreparationWriterTask  = "writer"
	readyPreparationResolveFail = "the checkout cannot be captured"
)

// startReadyPreparation runs the preparer until the test ends it, and returns
// the function that ends it and waits for it to return.
func startReadyPreparation(t *testing.T, broker *FirstNodeBroker) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() {
		defer close(done)
		broker.RunReadyPreparation(ctx)
	}()
	stop := func() {
		cancel()
		select {
		case <-done:
		case <-time.After(readyPreparationTestBound):
			t.Fatal("the preparer outlived its context")
		}
	}
	t.Cleanup(stop)
	return stop
}

func requireEventuallyPrepared(t *testing.T, broker *FirstNodeBroker, task string) {
	t.Helper()
	require.Eventually(t, func() bool {
		broker.mu.Lock()
		defer broker.mu.Unlock()
		return broker.tasks[task].frameReady
	}, readyPreparationTestBound, readyPreparationTestPoll)
}

// The first node signs a ready task's preparation event before any node
// proposes it, and the node's first proposal, which binds that prepared
// snapshot, is accepted.
func TestReadyPreparationLetsTheFirstProposalBeAccepted(t *testing.T) {
	fixture := newFrameReadyCASTestFixture(t)
	stop := startReadyPreparation(t, fixture.broker)
	requireEventuallyPrepared(t, fixture.broker, fixture.graph.spec.Task)
	stop()
	require.Equal(t, fixture.carrierOID, fixture.broker.tasks[fixture.graph.spec.Task].preparedInputOID)
	page, err := fixture.persist.ReadEvents(t.Context(), ChoreographyEventCursor{}, 5)
	require.NoError(t, err)
	last := page.Events[len(page.Events)-1]
	require.Equal(t, ChoreographyFrameReady, last.Kind)
	require.Equal(t, fixture.carrierOID, last.PreparedInputOID)

	proposal := fixture.proposal
	proposal.ExpectedLedgerOID = page.Cursor.OID
	proposal.Bindings = ChoreographyTaskBindings{PreparedInputOID: fixture.carrierOID}
	proposal.BindingsDigest, err = DigestChoreographyTaskBindings(proposal.Bindings)
	require.NoError(t, err)
	receipt, err := fixture.broker.AcceptClaim(t.Context(), proposal)
	require.NoError(t, err)
	require.True(t, receipt.Accepted, "%+v", receipt)
}

// A task is not prepared ahead while a native writer that it does not
// precede can still change the first node's checkout; once that writer is
// terminal it is.
func TestReadyPreparationWaitsForANativeWriterItDoesNotPrecede(t *testing.T) {
	fixture := newFrameReadyCASTestFixture(t)
	broker, task := fixture.broker, fixture.graph.spec.Task
	broker.mu.Lock()
	defer broker.mu.Unlock()
	broker.preparation = newChoreographyReadyPreparation(broker.tasks)
	writer := &indexedChoreographyTask{spec: ChoreographyTaskSpec{Task: readyPreparationWriterTask}}
	broker.tasks[readyPreparationWriterTask] = writer
	defer delete(broker.tasks, readyPreparationWriterTask)
	broker.preparation.writerAncestors[readyPreparationWriterTask] = map[string]bool{}
	_, ok := broker.nextPreparationCandidateLocked(t.Context())
	require.False(t, ok, "an unrelated native writer can still run")
	broker.preparation.writerAncestors[readyPreparationWriterTask] = map[string]bool{task: true}
	name, ok := broker.nextPreparationCandidateLocked(t.Context())
	require.True(t, ok, "a writer this task precedes cannot run before it is claimed")
	require.Equal(t, task, name)
	broker.preparation.writerAncestors[readyPreparationWriterTask] = map[string]bool{}
	writer.terminal = true
	_, ok = broker.nextPreparationCandidateLocked(t.Context())
	require.True(t, ok, "a terminal writer changes nothing any more")
}

// Only a ready, unclaimed task is prepared, and no more of them than could be
// claimed now plus the look-ahead.
func TestReadyPreparationIsBoundedToReadyClaimableTasks(t *testing.T) {
	fixture := newFrameReadyCASTestFixture(t)
	broker, task := fixture.broker, fixture.graph.spec.Task
	broker.mu.Lock()
	defer broker.mu.Unlock()
	broker.preparation = newChoreographyReadyPreparation(broker.tasks)
	require.Equal(t, 1+choreographyPreparationLookAheadCount, broker.preparationLimitLocked(ChoreographyBudgetBuild),
		"two slots, a build budget of one")
	broker.used[ChoreographyBudgetBuild], broker.nodeUsed["peer"] = 1, 1
	require.Equal(t, 1+choreographyPreparationLookAheadCount, broker.preparationLimitLocked(ChoreographyBudgetBuild),
		"a busy slot does not lower the limit, so freeing it does not trigger a preparation")
	broker.used[ChoreographyBudgetBuild], broker.nodeUsed["peer"] = 0, 0
	broker.budgets[ChoreographyBudgetBuild] = 3
	require.Equal(t, 2+choreographyPreparationLookAheadCount, broker.preparationLimitLocked(ChoreographyBudgetBuild),
		"two slots, a build budget of three")
	broker.budgets[ChoreographyBudgetBuild] = 1

	broker.tasks[task].remaining = 1
	_, ok := broker.nextPreparationCandidateLocked(t.Context())
	require.False(t, ok, "a task with an open predecessor is not ready")
	broker.tasks[task].remaining = 0
	broker.tasks[task].claim = fixture.graph.taskRoot
	_, ok = broker.nextPreparationCandidateLocked(t.Context())
	require.False(t, ok, "a claimed task needs no preparation")
	broker.tasks[task].claim = ""
	broker.executionStarted = false
	_, ok = broker.nextPreparationCandidateLocked(t.Context())
	require.False(t, ok, "nothing is prepared before execution starts")
}

// A preparation that fails ahead leaves the task to its first proposal, which
// prepares it exactly as before.
func TestReadyPreparationFailureLeavesTheTaskToItsFirstProposal(t *testing.T) {
	fixture := newFrameReadyCASTestFixture(t)
	resolve := fixture.broker.resolveBindings
	failing := make(chan struct{})
	fixture.broker.resolveBindings = func(ctx context.Context, task, node string) (ChoreographyTaskBindings, error) {
		select {
		case <-failing:
			return resolve(ctx, task, node)
		default:
			return ChoreographyTaskBindings{}, errors.New(readyPreparationResolveFail)
		}
	}
	stop := startReadyPreparation(t, fixture.broker)
	require.Eventually(t, func() bool {
		fixture.broker.mu.Lock()
		defer fixture.broker.mu.Unlock()
		if fixture.broker.preparation == nil {
			return false
		}
		_, declined := fixture.broker.preparation.isDeclined[fixture.graph.spec.Task]
		return declined
	}, readyPreparationTestBound, readyPreparationTestPoll)
	stop()
	close(failing)
	require.False(t, fixture.broker.tasks[fixture.graph.spec.Task].frameReady)
	receipt, err := fixture.broker.AcceptClaim(t.Context(), fixture.proposal)
	require.NoError(t, err)
	require.True(t, receipt.Refused, "the first proposal prepares the task and is refused as not ready")
	require.True(t, fixture.broker.tasks[fixture.graph.spec.Task].frameReady)
}

// BenchmarkPreparedClaimProposals counts the proposals a node makes per
// accepted claim of a task that needs a prepared input: prepared=off is the
// first proposal preparing it (refused, then proposed again), prepared=on is
// the first node preparing it when it becomes ready.
func BenchmarkPreparedClaimProposals(b *testing.B) {
	for _, isPrepared := range []bool{false, true} {
		b.Run(map[bool]string{false: "prepared=off", true: "prepared=on"}[isPrepared], func(b *testing.B) {
			proposals, claims := 0, 0
			for range b.N {
				b.StopTimer()
				fixture := newFrameReadyCASTestFixture(b)
				b.StartTimer()
				if isPrepared {
					ctx, cancel := context.WithCancel(b.Context())
					done := make(chan struct{})
					go func() {
						defer close(done)
						fixture.broker.RunReadyPreparation(ctx)
					}()
					for !func() bool {
						fixture.broker.mu.Lock()
						defer fixture.broker.mu.Unlock()
						return fixture.broker.tasks[fixture.graph.spec.Task].frameReady
					}() {
						time.Sleep(readyPreparationTestPoll)
					}
					cancel()
					<-done
				}
				proposal := fixture.proposal
				for {
					page, err := fixture.persist.ReadEvents(b.Context(), ChoreographyEventCursor{}, 8)
					if err != nil {
						b.Fatal(err)
					}
					proposal.ExpectedLedgerOID = page.Cursor.OID
					proposal.Bindings = ChoreographyTaskBindings{
						PreparedInputOID: fixture.broker.tasks[fixture.graph.spec.Task].preparedInputOID}
					if proposal.BindingsDigest, err = DigestChoreographyTaskBindings(proposal.Bindings); err != nil {
						b.Fatal(err)
					}
					proposals++
					receipt, err := fixture.broker.AcceptClaim(b.Context(), proposal)
					if err != nil {
						b.Fatal(err)
					}
					if receipt.Accepted {
						claims++
						break
					}
				}
			}
			b.ReportMetric(float64(proposals)/float64(claims), "proposals/claim")
		})
	}
}

// readyPreparationSkipPolicy answers every package with skip, or with err.
type readyPreparationSkipPolicy struct {
	skip bool
	err  error
}

func (p readyPreparationSkipPolicy) ValidateOutcome(string, string) error { return nil }
func (p readyPreparationSkipPolicy) ApplyOutcome(string, string) error    { return nil }
func (p readyPreparationSkipPolicy) ShouldSkip(string) (bool, string, error) {
	return p.skip, "", p.err
}

// A ready task of a package that already failed, or that the release's
// outcome policy will skip, or whose skip cannot be decided, is not prepared
// ahead: its preparation event would be signed for a task that never runs.
func TestReadyPreparationSkipsTasksOfDeadOrSkippedPackages(t *testing.T) {
	fixture := newFrameReadyCASTestFixture(t)
	broker, task := fixture.broker, fixture.graph.spec.Task
	broker.mu.Lock()
	defer broker.mu.Unlock()
	broker.preparation = newChoreographyReadyPreparation(broker.tasks)
	const pkg = "core"
	broker.tasks[task].spec.Package = pkg
	name, ok := broker.nextPreparationCandidateLocked(t.Context())
	require.True(t, ok, "a live package's ready task is prepared")
	require.Equal(t, task, name)

	for _, outcome := range []string{choreographyBrokerOutcomeFailed, choreographyBrokerOutcomeSkipped,
		choreographyBrokerOutcomeCancelled, choreographyBrokerOutcomeRecordBlocked} {
		broker.packageState[pkg] = outcome
		_, ok = broker.nextPreparationCandidateLocked(t.Context())
		require.Falsef(t, ok, "a task of a package that ended %s is not prepared", outcome)
	}
	delete(broker.packageState, pkg)

	broker.outcomePolicy = readyPreparationSkipPolicy{skip: true}
	_, ok = broker.nextPreparationCandidateLocked(t.Context())
	require.False(t, ok, "a task the outcome policy skips is not prepared")
	broker.outcomePolicy = readyPreparationSkipPolicy{err: errors.New(readyPreparationResolveFail)}
	_, ok = broker.nextPreparationCandidateLocked(t.Context())
	require.False(t, ok, "a task whose skip cannot be decided is not prepared")
	broker.outcomePolicy = readyPreparationSkipPolicy{}
	_, ok = broker.nextPreparationCandidateLocked(t.Context())
	require.True(t, ok, "a task the policy keeps is prepared")
}
