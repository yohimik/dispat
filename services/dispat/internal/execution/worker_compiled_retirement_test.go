// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

func TestSealedCompiledRunRetiresOnlyAfterLocalClaimAndProposalSettle(t *testing.T) {
	binding := testReturnBinding()
	channel := &workerReturnChannel{binding: binding, client: &fakeWorkerReturn{}}
	run := &workerCompiledRun{binding: binding, channel: channel,
		frontier: &ChoreographyFrontier{sealed: true},
		pending:  map[string]*workerCompiledClaim{"task": {}}}
	w := &Worker{compiledRuns: map[string]*workerCompiledRun{binding.Run: run},
		returnChannels: map[string]*workerReturnChannel{binding.Run: channel},
		claimed: map[workerClaimIdentity]*claimedTask{{Branch: "branch"}: {assignment: Assignment{
			Header: Header{Run: binding.Run}}}}}
	retired, err := w.retireSealedCompiledRun(t.Context(), run)
	require.NoError(t, err)
	require.False(t, retired)
	delete(run.pending, "task")
	retired, err = w.retireSealedCompiledRun(t.Context(), run)
	require.NoError(t, err)
	require.False(t, retired)
	delete(w.claimed, workerClaimIdentity{Branch: "branch"})
	retired, err = w.retireSealedCompiledRun(t.Context(), run)
	require.NoError(t, err)
	require.True(t, retired)
	require.Empty(t, w.compiledRuns)
	require.Empty(t, w.returnChannels)
}

// Closing a retired interpretation run removes its private pinned
// materialization; a failure there must reach the node's log, naming the run
// and the folder, rather than vanish once the run has left compiledRuns.
func TestRetiredInterpretedRunCloseFailureIsReported(t *testing.T) {
	fixture := newCompiledRefreshFixture(t)
	var logs bytes.Buffer
	fixture.worker.Log = zerolog.New(&logs)
	closeFailure := errors.New("private interpretation checkout was not removed")
	privateDir := filepath.Join(t.TempDir(), "interpretation-run-1")
	fixture.run.interpreted = &InterpretedRun{Close: func() error { return closeFailure }, Dir: privateDir}
	fixture.run.frontier.sealed = true
	fixture.worker.compiledRuns = map[string]*workerCompiledRun{fixture.run.binding.Run: fixture.run}
	fixture.worker.returnChannels = map[string]*workerReturnChannel{fixture.run.binding.Run: fixture.run.channel}
	fixture.client.poll = func(ChoreographyEventRequest) (ChoreographyEventPage, error) {
		return ChoreographyEventPage{}, errors.New("first-node listener closed")
	}
	_, err := fixture.worker.pollCompiledEvents(t.Context(), fixture.run)
	require.NoError(t, err, "the sealed run retired; its cleanup failure is not a poll failure")
	require.NotContains(t, fixture.worker.compiledRuns, fixture.run.binding.Run, "the sealed run was retired")
	require.Contains(t, logs.String(), `"level":"warn"`)
	require.Contains(t, logs.String(), closeFailure.Error())
	require.Contains(t, logs.String(), `"run":"run-1"`)
	require.Contains(t, logs.String(), privateDir)
}

// The final refresh before a drain reports what it could not read instead of
// dropping it; the drain still decides what happens to each run.
func TestSealedRunRefreshReturnsRetirementFailures(t *testing.T) {
	fixture := newCompiledRefreshFixture(t)
	fixture.run.frontier.sealed = true
	fixture.worker.compiledRuns = map[string]*workerCompiledRun{fixture.run.binding.Run: fixture.run}
	fixture.worker.returnChannels = map[string]*workerReturnChannel{}
	err := fixture.worker.refreshSealedCompiledRuns(t.Context())
	require.ErrorContains(t, err, compiledRetirementMissingRunError)
}

// Retirement proves the run holds no lease, so checkouts that earlier
// processes left for the same run go with the run's own.
func TestRetiredInterpretedRunRemovesEarlierCheckoutsOfTheSameRun(t *testing.T) {
	fixture := newCompiledRefreshFixture(t)
	fixture.worker.StateDir = t.TempDir()
	root := filepath.Join(fixture.worker.StateDir, interpretationWorkDir)
	earlier := filepath.Join(root, formatInterpretationCheckoutPrefix(fixture.run.binding.Run)+"earlier")
	other := filepath.Join(root, formatInterpretationCheckoutPrefix("another-run")+"live")
	for _, dir := range []string{earlier, other} {
		require.NoError(t, os.MkdirAll(dir, 0o700))
	}
	closed := 0
	fixture.run.interpreted = &InterpretedRun{Close: func() error { closed++; return nil }}
	fixture.run.frontier.sealed = true
	fixture.worker.compiledRuns = map[string]*workerCompiledRun{fixture.run.binding.Run: fixture.run}
	fixture.worker.returnChannels = map[string]*workerReturnChannel{fixture.run.binding.Run: fixture.run.channel}
	retired, err := fixture.worker.retireSealedCompiledRun(t.Context(), fixture.run)
	require.NoError(t, err)
	require.True(t, retired)
	require.Equal(t, 1, closed)
	require.NoDirExists(t, earlier)
	require.DirExists(t, other)
}

// The first node keeps no state folder a later start would sweep, so its
// picker removes the checkout even when a task is still unsettled at the
// stop bound and its lease is still held.
func TestFirstNodePickerRemovesInterpretationCheckoutAfterSettlementTimeout(t *testing.T) {
	fixture := newCompiledRefreshFixture(t)
	_, acquired, err := fixture.worker.NodeSlots.TryReserve(t.Context(), NodeSlotIntent{
		Run: fixture.run.binding.Run, Task: "api:build", Attempt: 1, Weight: 1})
	require.NoError(t, err)
	require.True(t, acquired)
	closed := 0
	fixture.run.interpreted = &InterpretedRun{Close: func() error { closed++; return nil }}
	fixture.worker.running.Add(1)
	defer fixture.worker.running.Done()
	err = fixture.worker.finishCompiledLocalRun(fixture.run, time.Millisecond)
	require.ErrorContains(t, err, compiledLocalPickerSettlementTimeoutError)
	require.Equal(t, 1, closed)
	require.Nil(t, fixture.run.interpreted)
}

// A long-lived choreographer keeps no per-run bookkeeping for runs it has
// retired, however many it has served.
func TestRetiredRunsLeaveNoUnavailableOrParkedEntries(t *testing.T) {
	const retiredRunCount = 5
	worker, _ := newWorkerFixture(t, "unused", ChainTip{}, validProbe("unused"))
	worker.compiledRuns = make(map[string]*workerCompiledRun)
	worker.returnChannels = make(map[string]*workerReturnChannel)
	worker.compiledUnavailable = make(map[string]*workerCompiledUnavailable)
	worker.parkedReturn = make(map[string]*parkedReturnRun)
	for index := range retiredRunCount {
		fixture := newCompiledRefreshFixtureForRun(t, fmt.Sprintf("run-%d", index))
		run := fixture.run
		run.frontier.sealed = true
		worker.compiledRuns[run.binding.Run] = run
		worker.returnChannels[run.binding.Run] = run.channel
		worker.compiledUnavailable[run.binding.Run] = &workerCompiledUnavailable{drained: true}
		worker.parkedReturn[run.binding.Run] = &parkedReturnRun{entries: map[string]*parkedReturnClaim{}}
		retired, err := worker.retireSealedCompiledRun(t.Context(), run)
		require.NoError(t, err)
		require.True(t, retired)
	}
	require.Empty(t, worker.compiledRuns)
	require.Empty(t, worker.compiledUnavailable)
	require.Empty(t, worker.parkedReturn)
}

// A drained run's record goes when the mailbox poll finds its signed notice
// gone. A record whose drain proposal is still unsettled stays.
func TestVanishedNoticeForgetsOnlyDrainedUnavailableRuns(t *testing.T) {
	f := newMailboxFixture(t)
	ctx := t.Context()
	drained, pending := "dispat-slot-drained", "dispat-slot-pending"
	drainedOID, err := prepareTestReservation(ctx, f.mailbox, &Reservation{Header: reservationHeader(drained)})
	require.NoError(t, err)
	pendingOID, err := prepareTestReservation(ctx, f.mailbox, &Reservation{Header: reservationHeader(pending)})
	require.NoError(t, err)
	require.NoError(t, f.git.PushCreateAtomic(ctx, f.endpoint, []gitx.CreateRef{
		{Branch: drained, OID: drainedOID}, {Branch: pending, OID: pendingOID}}))
	worker, _ := newWorkerFixture(t, "unused", ChainTip{}, validProbe("unused"))
	worker.compiledUnavailable = map[string]*workerCompiledUnavailable{
		"drained-run": {notice: drained, drained: true},
		"pending-run": {notice: pending, proposal: &ChoreographyDrainProposal{}},
	}
	f.mailbox.onVanished = worker.forgetVanishedNotices
	_, err = f.mailbox.ObserveManyExact(ctx, []string{drained, pending})
	require.NoError(t, err)
	_, err = f.git.DeleteRemoteBranchesLease(ctx, f.endpoint, []gitx.BranchLease{
		{Branch: drained, ExpectedOld: drainedOID}, {Branch: pending, ExpectedOld: pendingOID}})
	require.NoError(t, err)
	_, err = f.mailbox.ObserveManyExact(ctx, []string{drained, pending})
	require.NoError(t, err)
	require.NotContains(t, worker.compiledUnavailable, "drained-run")
	require.Contains(t, worker.compiledUnavailable, "pending-run")
}
