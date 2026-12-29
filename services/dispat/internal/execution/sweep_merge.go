// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Merging the admitted sets of one sweep (CCME §28.10).
//
// Every set is assembled and verified in a staging folder of its own and then
// moved into the checkout, one set after another in task order. The moves
// decide what the root holds, so they keep that order. The assembly touches
// nothing anybody reads, so small sets are assembled together, through one
// object reader, before the first of them is moved: a sweep of many packages
// whose scripts write one small file each would otherwise start several git
// processes for every package, at the very end of the run.

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	// sweepBatchMaximumBytes is how many bytes of output sets a merge stages
	// together, the first set included. A larger set is staged alone, by the
	// merge and never ahead.
	sweepBatchMaximumBytes = 64 << 20
	// sweepBatchMaximumFiles bounds the files and links staged together, which
	// the bytes do not: an empty file and a link weigh none. It is as many as
	// one task's outputs may hold by default.
	sweepBatchMaximumFiles = models.DefaultExecutionMaxFiles
	// sweepBatchMaximumSets bounds the staging folders of the sets staged
	// ahead while a sweep runs, and those of each batch its merge stages.
	sweepBatchMaximumSets = 128
	sweepBatchSingleSet   = 1

	sweepIndexPathErrorFormat    = "execution: locating the private folder of %s: %w"
	sweepStagingReadErrorFormat  = "execution: reading the run outputs to merge: %w"
	sweepStagingTreeErrorFormat  = "execution: reading the tree %s of the run outputs to merge: %w"
	sweepBatchStagedMessage      = "output sets staged through one object reader"
	sweepBatchLeftToSetsMessage  = "the output sets could not be staged together; each is staged alone"
	sweepTreeReadMessage         = "output tree read on the object reader"
	sweepStagingRetainedMessage  = "a staging folder was not removed"
	sweepBatchSetsLogField       = "sets"
	sweepTreeLogField            = "tree"
	sweepTookLogField            = "took"
	sweepStagingCodeLogField     = "code"
	sweepStagingCategoryLogField = "category"
)

// sweepMerge is one sweep's merge. It lives as long as MergeSweepOutputs and
// runs on its goroutine alone.
type sweepMerge struct {
	coordinator *Coordinator
	// indexPaths is where each owning checkout keeps its index, by the
	// checkout's folder: git answers the same for every set of a repository.
	indexPaths map[string]string
	// stagedAhead is the sets staged while the sweep ran, by task; the merge
	// moves them without staging them again.
	stagedAhead map[string]stagedSweepSet
}

// stagedSweepSet is one set of a batch: its merge, with the staging folder in
// the private Git directory, and what a second folder is derived from.
type stagedSweepSet struct {
	request InstallRequest
	spec    outputStagingSpec
}

// run merges the sets in the given order and answers what each failed one
// failed with. A set that fails fails its own task and no other.
func (m *sweepMerge) run(ctx context.Context, sets []*sweepSet) []error {
	var failures []error
	for len(sets) > 0 {
		if staged, isStaged := m.stagedAhead[sets[0].task]; isStaged {
			if err := m.coordinator.reportSweepMerge(ctx, sets[0], m.mergeStaged(ctx, staged)); err != nil {
				failures = append(failures, err)
			}
			sets = sets[1:]
			continue
		}
		count := countSweepBatch(sets[:m.countUnstagedAhead(sets)])
		failures = append(failures, m.mergeBatch(ctx, sets[:count])...)
		sets = sets[count:]
	}
	return failures
}

// countUnstagedAhead is how many of the next sets were not staged while the
// sweep ran: a batch stages those, and stops at the first that was.
func (m *sweepMerge) countUnstagedAhead(sets []*sweepSet) int {
	for index, set := range sets {
		if _, isStaged := m.stagedAhead[set.task]; isStaged {
			return index
		}
	}
	return len(sets)
}

// removeUnmergedStaging removes what was staged ahead for a set the merge
// leaves out.
func (m *sweepMerge) removeUnmergedStaging(sets []*sweepSet) {
	merged := make(map[string]bool, len(sets))
	for _, set := range sets {
		merged[set.task] = true
	}
	for task, staged := range m.stagedAhead {
		if !merged[task] {
			removeSweepStaging(staged.request)
			delete(m.stagedAhead, task)
		}
	}
}

// countSweepBatch is how many of the next sets are staged before the first of
// them is moved: as many as fit a batch, and one when the first does not.
func countSweepBatch(sets []*sweepSet) int {
	var bytes int64
	files := 0
	count := 0
	for count < min(len(sets), sweepBatchMaximumSets) {
		bytes += sets[count].manifest.Bytes
		files += sets[count].manifest.Files
		if !isSweepBatchWeight(bytes, files) {
			break
		}
		count++
	}
	return max(count, sweepBatchSingleSet)
}

func isSweepBatchWeight(bytes int64, files int) bool {
	return bytes <= sweepBatchMaximumBytes && files <= sweepBatchMaximumFiles
}

// mergeBatch stages the sets together and then moves them one by one. When
// they cannot all be staged, nothing of them is used and each set is merged
// alone, which is what tells the set at fault from its neighbours.
func (m *sweepMerge) mergeBatch(ctx context.Context, sets []*sweepSet) []error {
	var staged []stagedSweepSet
	if isSweepBatchWeight(sets[0].manifest.Bytes, sets[0].manifest.Files) {
		staged = m.stageBatch(ctx, sets)
	}
	var failures []error
	for index, set := range sets {
		var err error
		if staged != nil {
			err = m.mergeStaged(ctx, staged[index])
		} else {
			err = m.mergeAlone(ctx, set)
		}
		if err := m.coordinator.reportSweepMerge(ctx, set, err); err != nil {
			failures = append(failures, err)
		}
	}
	return failures
}

// mergeAlone stages one set and moves it, including the second assembly
// beside the checkout when a linked worktree's Git directory cannot rename
// into it.
func (m *sweepMerge) mergeAlone(ctx context.Context, set *sweepSet) error {
	spec, err := m.newStagingSpec(ctx, set)
	if err != nil {
		return err
	}
	c := m.coordinator
	c.guard.RLock()
	defer c.guard.RUnlock()
	return installStaged(ctx, spec, m.newInstallRequest(set), MergeInstallOutputs)
}

// mergeStaged moves one set of a batch into the checkout and removes its
// staging folder. A set whose files cannot be renamed out of the private Git
// directory has been put back, and is assembled again beside the checkout, as
// installStaged does.
//
// The merges of one sweep run one after another today, so they never wait for
// each other's turn; a merge takes it because the checkout is the one an
// admission installs into.
func (m *sweepMerge) mergeStaged(ctx context.Context, staged stagedSweepSet) error {
	c := m.coordinator
	c.guard.RLock()
	defer c.guard.RUnlock()
	err := mergeStagedEntries(ctx, staged.request)
	removeSweepStaging(staged.request)
	if !isStagedRenameFailure(err) {
		return err
	}
	request, err := moveStagingBeside(staged.spec, staged.request, err)
	if err != nil {
		return err
	}
	return MergeInstallOutputs(ctx, request)
}

// stageBatch assembles and verifies every set in a staging folder of its own,
// all read through one object reader, and answers the staged sets in order.
// It answers nil, and leaves no folder, unless every byte of every set was
// verified and the reader then ended cleanly.
func (m *sweepMerge) stageBatch(ctx context.Context, sets []*sweepSet) []stagedSweepSet {
	c := m.coordinator
	started := time.Now()
	staged, err := m.prepareBatch(ctx, sets)
	if err == nil {
		c.guard.RLock()
		err = stageSweepSets(ctx, c.dispatch.Store, staged)
		c.guard.RUnlock()
	}
	if err != nil {
		for _, set := range staged {
			removeSweepStaging(set.request)
		}
		if outputLog := executionLogger(c.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(sweepBatchLeftToSetsMessage,
				logger.Err(err),
				logger.Int(sweepBatchSetsLogField, len(sets)))
		}
		return nil
	}
	if outputLog := executionLogger(c.Log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
		outputLog.Trace(sweepBatchStagedMessage,
			logger.Int(sweepBatchSetsLogField, len(sets)),
			logger.Duration(sweepTookLogField, time.Since(started)))
	}
	return staged
}

// prepareBatch names the staging folder of every set, creating none.
func (m *sweepMerge) prepareBatch(ctx context.Context, sets []*sweepSet) ([]stagedSweepSet, error) {
	staged := make([]stagedSweepSet, 0, len(sets))
	for _, set := range sets {
		spec, err := m.newStagingSpec(ctx, set)
		if err != nil {
			return nil, err
		}
		request := m.newInstallRequest(set)
		request.Staging = resolvePrivateStagingPath(spec)
		staged = append(staged, stagedSweepSet{request: request, spec: spec})
	}
	return staged, nil
}

func (m *sweepMerge) newInstallRequest(set *sweepSet) InstallRequest {
	c := m.coordinator
	return InstallRequest{Git: c.dispatch.Store, Manifest: set.manifest,
		Dir: set.repository.Dir, turn: &c.installs, Log: c.Log}
}

func (m *sweepMerge) newStagingSpec(ctx context.Context, set *sweepSet) (outputStagingSpec, error) {
	index, err := m.resolveIndexPath(ctx, set.repository)
	if err != nil {
		return outputStagingSpec{}, err
	}
	return outputStagingSpec{indexPath: index, ownerDir: set.repository.Dir,
		run: m.coordinator.Run, packageName: set.task}, nil
}

func (m *sweepMerge) resolveIndexPath(ctx context.Context, repository *gitx.LocalGitx) (string, error) {
	if index, isKnown := m.indexPaths[repository.Dir]; isKnown {
		return index, nil
	}
	index, err := repository.IndexPath(ctx)
	if err != nil {
		return "", fmt.Errorf(sweepIndexPathErrorFormat, repository.Dir, err)
	}
	m.indexPaths[repository.Dir] = index
	return index, nil
}

// stageSweepSets assembles the sets through one reader of the store.
func stageSweepSets(ctx context.Context, store *gitx.LocalGitx, staged []stagedSweepSet) error {
	reader, err := gitx.OpenObjectReader(ctx, store)
	if err != nil {
		return fmt.Errorf(sweepStagingReadErrorFormat, err)
	}
	defer func() { _ = reader.Close() }()
	for _, set := range staged {
		request := set.request
		if request.Objects, err = readSweepObjects(request, reader); err != nil {
			return err
		}
		if err := stageOutputsFrom(request, reader); err != nil {
			return err
		}
	}
	if err := reader.Close(); err != nil {
		return fmt.Errorf(sweepStagingReadErrorFormat, err)
	}
	return nil
}

// readSweepObjects reads the set's tree as readOutputObjects lists it, so a
// tree that is gone since admission stops the batch and is then refused by the
// merge of its set alone.
func readSweepObjects(request InstallRequest, reader *gitx.ObjectReader) ([]string, error) {
	started := time.Now()
	tree := request.Manifest.OutputTree
	named := make(map[string]string, len(request.Manifest.Entries))
	if err := reader.WalkTree(tree, func(entry gitx.TreeEntry) error {
		named[entry.Name] = entry.OID
		return nil
	}); err != nil {
		return nil, fmt.Errorf(sweepStagingTreeErrorFormat, tree, err)
	}
	if outputLog := executionLogger(request.Log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
		outputLog.Trace(sweepTreeReadMessage,
			logger.Str(sweepTreeLogField, tree),
			logger.Duration(sweepTookLogField, time.Since(started)))
	}
	return alignOutputObjects(request.Manifest, named), nil
}

func removeSweepStaging(request InstallRequest) {
	if err := os.RemoveAll(request.Staging); err != nil {
		if outputLog := executionLogger(request.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn(sweepStagingRetainedMessage,
				logger.Err(err),
				logger.Str(sweepStagingCodeLogField, CodeTransportRetained),
				logger.Str(sweepStagingCategoryLogField, CategoryTransportCleanup))
		}
	}
}
