// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Staging admitted sweep sets while the sweep still runs (CCME §28.10).
//
// The merge at the end of a sweep assembles every admitted set in a staging
// folder of its own and then moves the sets into the checkout in task order.
// The assembly touches nothing anybody reads, and an admitted set does not
// change, so each set is assembled as soon as it is admitted, on one goroutine
// with one object reader, while the sweep waits for its other tasks. The
// merge then only moves it.
//
// The assembly reads the set's tree and blobs from the object store, which
// are immutable once admitted, and writes only the set's own staging folder
// beside the index in the Git directory, which no snapshot captures and no
// task frame writes. So it takes no snapshot guard: a frame the first node
// keeps for itself never waits for it. At most sweepBatchMaximumSets sets are
// staged ahead at once; the rest are staged by the merge, as before. Whether a set is merged is still decided at the
// end: a set left out for a conflict found later is removed unmoved, and a
// set whose early assembly failed is merged as if none had been tried, which
// is what refuses it if it is at fault.

import (
	"context"
	"sync"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	sweepStagedAheadMessage       = "output set staged while the sweep runs"
	sweepStageAheadLeftMessage    = "the output set is staged by the merge: it could not be staged while the sweep ran"
	sweepStageAheadDroppedMessage = "the output sets staged while the sweep ran are staged again: their reader did not end cleanly"
	sweepStageAheadFullMessage    = "the output set is staged by the merge: as many sets as a merge holds are staged ahead"
	sweepStageAheadTaskLogField   = "task"
)

// sweepStager assembles admitted sets one after another while the sweep
// runs. Admissions enqueue; the merge or the coordinator's close finishes it
// and takes what it staged.
type sweepStager struct {
	coordinator *Coordinator
	ctx         context.Context
	queue       chan *sweepSet
	done        chan struct{}
	mu          sync.Mutex
	isStarted   bool
	isFinished  bool
	// accepted counts the sets enqueued, staged or waiting; it bounds the
	// staging folders held at once to a merge's batch bound.
	accepted int
	// staged is by task, written by the stager's goroutine and read once it
	// has ended.
	staged map[string]stagedSweepSet
	// merge resolves staging folders as the end's merge does; only the
	// stager's goroutine uses it.
	merge sweepMerge
}

func newSweepStager(c *Coordinator, ctx context.Context) *sweepStager {
	return &sweepStager{coordinator: c, ctx: ctx,
		queue: make(chan *sweepSet, sweepBatchMaximumSets), done: make(chan struct{}),
		staged: make(map[string]stagedSweepSet),
		merge:  sweepMerge{coordinator: c, indexPaths: make(map[string]string)}}
}

// enqueue asks for one admitted set to be staged. A set too heavy for a
// batch is left to the merge, which stages it alone, and so is a set
// admitted once the stager has finished, or beyond the sets a merge holds
// staged at once.
func (s *sweepStager) enqueue(set *sweepSet) {
	if s == nil || !isSweepBatchWeight(set.manifest.Bytes, set.manifest.Files) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isFinished {
		return
	}
	if s.accepted >= sweepBatchMaximumSets {
		if outputLog := executionLogger(s.coordinator.Log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
			outputLog.Trace(sweepStageAheadFullMessage,
				logger.Str(sweepStageAheadTaskLogField, set.task))
		}
		return
	}
	if !s.isStarted {
		s.isStarted = true
		go s.run()
	}
	s.accepted++
	s.queue <- set
}

// run stages queued sets until the queue closes. A set that cannot be staged
// is left to the merge; a reader that fails is opened again for the next set.
func (s *sweepStager) run() {
	defer close(s.done)
	var reader *gitx.ObjectReader
	isClean := true
	for set := range s.queue {
		if s.ctx.Err() != nil {
			continue
		}
		if reader == nil {
			opened, err := gitx.OpenObjectReader(s.ctx, s.coordinator.dispatch.Store)
			if err != nil {
				s.leave(set, err)
				continue
			}
			reader = opened
		}
		staged, err := s.stage(set, reader)
		if err != nil {
			s.leave(set, err)
			isClean = isClean && reader.Close() == nil
			reader = nil
			continue
		}
		s.staged[set.task] = staged
	}
	if reader != nil {
		isClean = isClean && reader.Close() == nil
	}
	if !isClean {
		s.dropStaged()
	}
}

// stage assembles and verifies one set in its private staging folder, and
// leaves no folder when it fails.
func (s *sweepStager) stage(set *sweepSet, reader *gitx.ObjectReader) (stagedSweepSet, error) {
	spec, err := s.merge.newStagingSpec(s.ctx, set)
	if err != nil {
		return stagedSweepSet{}, err
	}
	request := s.merge.newInstallRequest(set)
	request.Staging = resolvePrivateStagingPath(spec)
	c := s.coordinator
	if request.Objects, err = readSweepObjects(request, reader); err == nil {
		err = stageOutputsFrom(request, reader)
	}
	if err != nil {
		removeSweepStaging(request)
		return stagedSweepSet{}, err
	}
	if outputLog := executionLogger(c.Log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
		outputLog.Trace(sweepStagedAheadMessage,
			logger.Str(sweepStageAheadTaskLogField, set.task))
	}
	return stagedSweepSet{request: request, spec: spec}, nil
}

func (s *sweepStager) leave(set *sweepSet, err error) {
	if outputLog := executionLogger(s.coordinator.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(sweepStageAheadLeftMessage,
			logger.Err(err),
			logger.Str(sweepStageAheadTaskLogField, set.task))
	}
}

// dropStaged removes every set staged through a reader that did not end
// cleanly: the merge stages them again.
func (s *sweepStager) dropStaged() {
	if len(s.staged) == 0 {
		return
	}
	if outputLog := executionLogger(s.coordinator.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug(sweepStageAheadDroppedMessage,
			logger.Int(sweepBatchSetsLogField, len(s.staged)))
	}
	for task, staged := range s.staged {
		removeSweepStaging(staged.request)
		delete(s.staged, task)
	}
}

// finish stops the stager once every queued set is staged or left, and
// answers the staged sets by task. The merge and the coordinator's close both
// call it; it takes effect once and answers nil after.
func (s *sweepStager) finish() map[string]stagedSweepSet {
	if s == nil {
		return nil
	}
	s.mu.Lock()
	if s.isFinished {
		s.mu.Unlock()
		return nil
	}
	s.isFinished = true
	isStarted := s.isStarted
	s.mu.Unlock()
	close(s.queue)
	if isStarted {
		<-s.done
	}
	return s.staged
}

// discardSweepStagingAhead removes what was staged for a sweep whose merge
// never ran: an interrupted or failed sweep merges nothing.
func (c *Coordinator) discardSweepStagingAhead() {
	for _, staged := range c.sweepStaging.finish() {
		removeSweepStaging(staged.request)
	}
}
