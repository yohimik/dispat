// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// stageAhead gives the fixture's coordinator the stager a sweep's dispatch
// opens, and stages every given set as its admission does.
func (f *sweepMergeFixture) stageAhead(t *testing.T, sets ...*sweepSet) {
	t.Helper()
	if f.coordinator.sweepStaging == nil {
		f.coordinator.sweepStaging = newSweepStager(f.coordinator, t.Context())
	}
	for _, set := range sets {
		f.coordinator.sweepStaging.enqueue(set)
	}
}

// TestASweepSetIsStagedWhileTheSweepRuns: assembling the sets at the end
// takes a reader and a write of every file after the last task answered. A
// set staged when it was admitted is only moved by the merge, which then
// starts no git process at all.
func TestASweepSetIsStagedWhileTheSweepRuns(t *testing.T) {
	f := newSweepMergeFixture(t)
	for index := range 3 {
		f.stageAhead(t, f.admitFiles(t, fmt.Sprintf("p%02d:run", index), map[string]string{
			fmt.Sprintf("p%02d.out", index): fmt.Sprintf("%d\n", index), "shared.txt": "same\n"}))
	}
	staged := f.coordinator.sweepStaging.finish()
	require.Len(t, staged, 3, "every set was staged before the merge")
	f.coordinator.sweepStaging = &sweepStager{isFinished: true}
	merge := sweepMerge{coordinator: f.coordinator, indexPaths: map[string]string{}, stagedAhead: staged}
	before := gitx.GitInvocations()

	require.Empty(t, merge.run(t.Context(), f.coordinator.sweepOutputs.collectMergeable()))

	assert.Zero(t, gitx.GitInvocations()-before, "the merge only moves what was staged")
	for index := range 3 {
		assert.Equal(t, fmt.Sprintf("%d\n", index), readInstalled(t, f.dir, fmt.Sprintf("coverage/p%02d.out", index)))
	}
	assert.Equal(t, "same\n", readInstalled(t, f.dir, "coverage/shared.txt"))
	f.requireNoStagingLeft(t)
}

// TestSweepSetsStagedAheadKeepTaskOrder: a set staged when it was admitted
// and one the merge stages are moved in task order, so the checkout holds
// what merging each alone in that order leaves, as without staging ahead.
func TestSweepSetsStagedAheadKeepTaskOrder(t *testing.T) {
	f := newSweepMergeFixture(t)
	f.stageAhead(t, f.admitFiles(t, "b:run", map[string]string{"report/inner.txt": "inner\n"}))
	f.admitFiles(t, "a:run", map[string]string{"report": "flat\n"})

	err := f.coordinator.MergeSweepOutputs(t.Context())

	require.ErrorContains(t, err, "b:run")
	assert.Equal(t, ReasonDestinationComponent, OutputFaultReason(err))
	assert.Equal(t, "flat\n", readInstalled(t, f.dir, "coverage/report"))
	f.requireNoStagingLeft(t)
}

// TestASetLeftOutAfterItWasStagedLeavesNothing: two sets that disagree about
// a path are both left out once the sweep ends, staged or not, and their
// staging folders go with them.
func TestASetLeftOutAfterItWasStagedLeavesNothing(t *testing.T) {
	f := newSweepMergeFixture(t)
	f.stageAhead(t,
		f.admitFiles(t, "a:run", map[string]string{"same.txt": "a\n", "a.txt": "a\n"}),
		f.admitFiles(t, "b:run", map[string]string{"same.txt": "b\n", "b.txt": "b\n"}),
		f.admitFiles(t, "c:run", map[string]string{"c.txt": "c\n"}))

	require.NoError(t, f.coordinator.MergeSweepOutputs(t.Context()))

	assert.Equal(t, "c\n", readInstalled(t, f.dir, "coverage/c.txt"))
	assert.NoFileExists(t, filepath.Join(f.dir, "coverage", "a.txt"))
	assert.NoFileExists(t, filepath.Join(f.dir, "coverage", "b.txt"))
	f.requireNoStagingLeft(t)
}

// TestASweepThatMergesNothingRemovesWhatItStaged: an interrupted or failed
// sweep merges nothing, and the coordinator's close removes every set it
// staged while it ran.
func TestASweepThatMergesNothingRemovesWhatItStaged(t *testing.T) {
	f := newSweepMergeFixture(t)
	f.stageAhead(t, f.admitFiles(t, "a:run", map[string]string{"a.txt": "a\n"}))

	require.NoError(t, f.coordinator.Close(t.Context()))

	assert.NoFileExists(t, filepath.Join(f.dir, "coverage", "a.txt"))
	f.requireNoStagingLeft(t)
	f.stageAhead(t, f.admitFiles(t, "b:run", map[string]string{"b.txt": "b\n"}))
	require.Empty(t, f.coordinator.sweepStaging.finish(), "nothing is staged once the stager finished")
	f.requireNoStagingLeft(t)
}

// TestStagingAheadOutlivesTheWatchersButNotTheRun: a choreographed sweep
// stops its watchers when it attaches and admits its sets afterwards, so the
// stager a dispatch opens does not share the watchers' context; a cancelled
// run merges nothing, so the stager ends with the run's own context.
func TestStagingAheadOutlivesTheWatchersButNotTheRun(t *testing.T) {
	run, cancel := context.WithCancel(t.Context())
	defer cancel()
	coordinator := NewCoordinator("run", "digest", "generation",
		LocalNode{Name: "here", Capacity: 1}, nil, nil, nil,
		Timeouts{}, TransferLimits{}, zerolog.Nop())
	coordinator.Start(run, Dispatch{Concurrency: 2})
	defer func() { require.NoError(t, coordinator.Close(t.Context())) }()

	coordinator.stopWatching()
	require.NoError(t, coordinator.sweepStaging.ctx.Err(), "staging still runs once the watchers stopped")

	cancel()
	require.Error(t, coordinator.sweepStaging.ctx.Err(), "and ends with the run")
}

// TestACancelledRunStagesNothingMore: sets admitted while an interrupted
// sweep drains are not assembled only to be removed by its close.
func TestACancelledRunStagesNothingMore(t *testing.T) {
	f := newSweepMergeFixture(t)
	run, cancel := context.WithCancel(t.Context())
	f.coordinator.sweepStaging = newSweepStager(f.coordinator, run)
	cancel()

	for index := range 3 {
		f.coordinator.sweepStaging.enqueue(f.admitFiles(t, fmt.Sprintf("p%02d:run", index),
			map[string]string{fmt.Sprintf("p%02d.out", index): "x\n"}))
	}

	require.Empty(t, f.coordinator.sweepStaging.finish(), "nothing was staged after the run was cancelled")
	f.requireNoStagingLeft(t)
}

// TestSetsStagedAheadAreBoundedByABatch: a sweep holds at most a batch of
// sets staged ahead; the merge stages the rest, as before.
func TestSetsStagedAheadAreBoundedByABatch(t *testing.T) {
	f := newSweepMergeFixture(t)
	// The fixture's log is not written from two goroutines at once, and the
	// stager logs while this test enqueues.
	f.coordinator.Log = zerolog.Nop()
	f.coordinator.sweepStaging = newSweepStager(f.coordinator, t.Context())
	f.coordinator.sweepStaging.accepted = sweepBatchMaximumSets - 1
	first := f.admitFiles(t, "a:run", map[string]string{"a.txt": "a\n"})
	beyond := f.admitFiles(t, "b:run", map[string]string{"b.txt": "b\n"})
	f.coordinator.sweepStaging.enqueue(first)
	f.coordinator.sweepStaging.enqueue(beyond)

	staged := f.coordinator.sweepStaging.finish()
	require.Contains(t, staged, first.task)
	require.NotContains(t, staged, beyond.task, "the set beyond the bound is left to the merge")
	for _, set := range staged {
		removeSweepStaging(set.request)
	}
}
