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
		broker.RunReadyPreparation(ctx, nil)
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

// readyPreparationScopes answers fixed folders by task; a task it does not
// name is left unanswered.
type readyPreparationScopes struct {
	reads  map[string][]ChoreographyFolder
	writes map[string][]ChoreographyFolder
}

func (s readyPreparationScopes) ResolveReadFolders(spec ChoreographyTaskSpec) ([]ChoreographyFolder, bool) {
	folders, ok := s.reads[spec.Task]
	return folders, ok
}

func (s readyPreparationScopes) ResolveWriteFolders(spec ChoreographyTaskSpec) ([]ChoreographyFolder, bool) {
	folders, ok := s.writes[spec.Task]
	return folders, ok
}

// A task is not prepared ahead while a native writer that it does not
// precede can still write a folder its inputs are compared over; a writer of
// other folders, of a folder its read leaves out, or one the task precedes,
// does not hold it back, and once the writer is terminal nothing does.
func TestReadyPreparationWaitsOnlyForAWriterOfAFolderItReads(t *testing.T) {
	const repository, folder = "repo", "packages/app"
	leftOut := []string{"packages/application"}
	for _, tc := range []struct {
		name        string
		reads       []ChoreographyFolder
		writes      []ChoreographyFolder
		isUnknown   bool
		isFollowing bool
		isHeld      bool
	}{
		{name: "writer of the folder it reads", writes: []ChoreographyFolder{{Repository: repository, Path: folder}}, isHeld: true},
		{name: "writer inside the folder it reads", writes: []ChoreographyFolder{{Repository: repository, Path: folder + "/dist"}}, isHeld: true},
		{name: "writer of the repository root", writes: []ChoreographyFolder{{Repository: repository}}, isHeld: true},
		{name: "writer of every repository", writes: []ChoreographyFolder{{}}, isHeld: true},
		{name: "writer of unknown folders", isUnknown: true, isHeld: true},
		{name: "writer of another package's folder", writes: []ChoreographyFolder{{Repository: repository, Path: "packages/application"}}},
		{name: "writer of the same folder in another repository", writes: []ChoreographyFolder{{Repository: "other", Path: folder}}},
		{name: "writer the task precedes", isUnknown: true, isFollowing: true},
		{name: "writer of a folder its read leaves out",
			reads:  []ChoreographyFolder{{Repository: repository, Path: "packages", Except: leftOut}},
			writes: []ChoreographyFolder{{Repository: repository, Path: "packages/application"}}},
		{name: "writer inside a folder its read leaves out",
			reads:  []ChoreographyFolder{{Repository: repository, Path: "packages", Except: leftOut}},
			writes: []ChoreographyFolder{{Repository: repository, Path: "packages/application/dist"}}},
		{name: "writer of the rest of a folder whose read leaves one out", isHeld: true,
			reads:  []ChoreographyFolder{{Repository: repository, Path: "packages", Except: leftOut}},
			writes: []ChoreographyFolder{{Repository: repository, Path: "packages/shared"}}},
		{name: "writer of a folder a whole-repository read leaves out",
			reads:  []ChoreographyFolder{{Repository: repository, Except: leftOut}},
			writes: []ChoreographyFolder{{Repository: repository, Path: "packages/application"}}},
		{name: "writer of the root under a whole-repository read leaving a folder out", isHeld: true,
			reads:  []ChoreographyFolder{{Repository: repository, Except: leftOut}},
			writes: []ChoreographyFolder{{Repository: repository}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := newFrameReadyCASTestFixture(t)
			broker, task := fixture.broker, fixture.graph.spec.Task
			broker.mu.Lock()
			defer broker.mu.Unlock()
			writer := &indexedChoreographyTask{spec: ChoreographyTaskSpec{Task: readyPreparationWriterTask, ExecutorOwned: true}}
			broker.tasks[readyPreparationWriterTask] = writer
			if tc.isFollowing {
				broker.tasks[task].children = append(broker.tasks[task].children, readyPreparationWriterTask)
			}
			reads := tc.reads
			if reads == nil {
				reads = []ChoreographyFolder{{Repository: repository, Path: folder}}
			}
			scopes := readyPreparationScopes{
				reads:  map[string][]ChoreographyFolder{task: reads},
				writes: map[string][]ChoreographyFolder{}}
			if !tc.isUnknown {
				scopes.writes[readyPreparationWriterTask] = tc.writes
			}
			broker.preparation = newChoreographyReadyPreparation(broker.tasks, scopes)
			broker.refreshPreparationLocked(t.Context())
			name, ok := broker.nextPreparationCandidateLocked(t.Context())
			if !tc.isHeld {
				require.True(t, ok, "nothing this writer can write is read by the task")
				require.Equal(t, task, name)
				return
			}
			require.False(t, ok, "the writer can still write what the task reads")
			writer.terminal = true
			broker.touchPreparationEventLocked(ChoreographyEvent{Kind: ChoreographyTerminal, Task: readyPreparationWriterTask})
			name, ok = broker.nextPreparationCandidateLocked(t.Context())
			require.True(t, ok, "a terminal writer changes nothing any more")
			require.Equal(t, task, name)
		})
	}
}

// Without scopes every writer the task does not precede holds it back, as
// before the folders were known.
func TestReadyPreparationWithoutScopesWaitsForEveryWriter(t *testing.T) {
	fixture := newFrameReadyCASTestFixture(t)
	broker := fixture.broker
	broker.mu.Lock()
	defer broker.mu.Unlock()
	broker.tasks[readyPreparationWriterTask] = &indexedChoreographyTask{
		spec: ChoreographyTaskSpec{Task: readyPreparationWriterTask, ExecutorOwned: true}}
	broker.preparation = newChoreographyReadyPreparation(broker.tasks, nil)
	broker.refreshPreparationLocked(t.Context())
	_, ok := broker.nextPreparationCandidateLocked(t.Context())
	require.False(t, ok)
}

// A pass re-evaluates the tasks the new ledger events name, not every task:
// a change no event reports is not seen until an event names the task.
func TestReadyPreparationFollowsTheLedgerEvents(t *testing.T) {
	fixture := newFrameReadyCASTestFixture(t)
	broker, task := fixture.broker, fixture.graph.spec.Task
	broker.mu.Lock()
	defer broker.mu.Unlock()
	broker.tasks[task].remaining = 1
	broker.preparation = newChoreographyReadyPreparation(broker.tasks, nil)
	broker.refreshPreparationLocked(t.Context())
	_, ok := broker.nextPreparationAfterEventsLocked(t.Context())
	require.False(t, ok, "a task with an open predecessor is not ready")

	broker.tasks[task].remaining = 0
	evaluations := broker.preparation.evaluations
	_, ok = broker.nextPreparationAfterEventsLocked(t.Context())
	require.False(t, ok, "no event named the task")
	require.Equal(t, evaluations, broker.preparation.evaluations, "a pass with no event evaluates nothing")

	broker.touchPreparationEventLocked(ChoreographyEvent{Kind: ChoreographyTerminal, Task: task})
	name, ok := broker.nextPreparationCandidateLocked(t.Context())
	require.True(t, ok, "an event naming the task makes it a candidate")
	require.Equal(t, task, name)

	const pkg = "core"
	broker.tasks[task].spec.Package = pkg
	broker.preparation = newChoreographyReadyPreparation(broker.tasks, nil)
	broker.refreshPreparationLocked(t.Context())
	broker.packageState[pkg] = choreographyBrokerOutcomeFailed
	broker.touchPreparationEventLocked(ChoreographyEvent{Kind: ChoreographyTaskPackageSettled, Package: pkg})
	require.Empty(t, broker.preparation.candidates, "a settled package's tasks are evaluated again")
}

// Only a ready, unclaimed task is prepared, and no more of them than could be
// claimed now plus the look-ahead.
func TestReadyPreparationIsBoundedToReadyClaimableTasks(t *testing.T) {
	fixture := newFrameReadyCASTestFixture(t)
	broker, task := fixture.broker, fixture.graph.spec.Task
	broker.mu.Lock()
	defer broker.mu.Unlock()
	broker.preparation = newChoreographyReadyPreparation(broker.tasks, nil)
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
	broker.refreshPreparationLocked(t.Context())
	_, ok := broker.nextPreparationCandidateLocked(t.Context())
	require.False(t, ok, "a task with an open predecessor is not ready")
	broker.tasks[task].remaining = 0
	broker.tasks[task].claim = fixture.graph.taskRoot
	broker.refreshPreparationLocked(t.Context())
	_, ok = broker.nextPreparationCandidateLocked(t.Context())
	require.False(t, ok, "a claimed task needs no preparation")
	broker.tasks[task].claim = ""
	broker.refreshPreparationLocked(t.Context())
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
						fixture.broker.RunReadyPreparation(ctx, nil)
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
	const pkg = "core"
	broker.tasks[task].spec.Package = pkg
	broker.preparation = newChoreographyReadyPreparation(broker.tasks, nil)
	broker.refreshPreparationLocked(t.Context())
	name, ok := broker.nextPreparationCandidateLocked(t.Context())
	require.True(t, ok, "a live package's ready task is prepared")
	require.Equal(t, task, name)

	for _, outcome := range []string{choreographyBrokerOutcomeFailed, choreographyBrokerOutcomeSkipped,
		choreographyBrokerOutcomeCancelled, choreographyBrokerOutcomeRecordBlocked} {
		broker.packageState[pkg] = outcome
		broker.refreshPreparationLocked(t.Context())
		_, ok = broker.nextPreparationCandidateLocked(t.Context())
		require.Falsef(t, ok, "a task of a package that ended %s is not prepared", outcome)
	}
	delete(broker.packageState, pkg)
	broker.refreshPreparationLocked(t.Context())

	broker.outcomePolicy = readyPreparationSkipPolicy{skip: true}
	_, ok = broker.nextPreparationCandidateLocked(t.Context())
	require.False(t, ok, "a task the outcome policy skips is not prepared")
	broker.outcomePolicy = readyPreparationSkipPolicy{err: errors.New(readyPreparationResolveFail)}
	broker.refreshPreparationLocked(t.Context())
	_, ok = broker.nextPreparationCandidateLocked(t.Context())
	require.False(t, ok, "a task whose skip cannot be decided is not prepared")
	broker.outcomePolicy = readyPreparationSkipPolicy{}
	broker.refreshPreparationLocked(t.Context())
	_, ok = broker.nextPreparationCandidateLocked(t.Context())
	require.True(t, ok, "a task the policy keeps is prepared")
}
