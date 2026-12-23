// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// The merge at the end of a sweep: what the checkout holds afterwards must be
// what merging every set alone, in task order, leaves there, whatever is
// staged together.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// sweepMergeFixture is a coordinator whose sweep admitted the captured sets
// of several tasks, over a checkout that holds none of their files.
type sweepMergeFixture struct {
	*stageAdmissions
}

func newSweepMergeFixture(t testing.TB) *sweepMergeFixture {
	t.Helper()
	return &sweepMergeFixture{newStageAdmissions(t)}
}

// admitFiles records the set of one task that wrote files under `coverage`.
func (f *sweepMergeFixture) admitFiles(t testing.TB, task string, files map[string]string) *sweepSet {
	t.Helper()
	root := filepath.Join(f.dir, "coverage")
	require.NoError(t, os.RemoveAll(root))
	require.NoError(t, os.MkdirAll(root, 0o755))
	for name, content := range files {
		f.writeAtRoot(t, "coverage/"+name, content)
	}
	manifest, err := f.captureSweep(t, []string{"coverage"})
	require.NoError(t, err)
	manifest.Task = task
	require.NoError(t, os.RemoveAll(root))
	set := &sweepSet{task: task, packageName: task, node: "build-a", repository: f.git,
		manifest: manifest}
	f.coordinator.sweepOutputs.admit(set)
	return set
}

func (f *sweepMergeFixture) requireNoStagingLeft(t *testing.T) {
	t.Helper()
	left, err := filepath.Glob(filepath.Join(f.dir, ".git", "dispat-outputs-*"))
	require.NoError(t, err)
	require.Empty(t, left)
	aside, err := filepath.Glob(filepath.Join(f.dir, "coverage", "*"+asidePrefix+"*"))
	require.NoError(t, err)
	require.Empty(t, aside)
}

// TestSweepMergeProcessesDoNotGrowWithItsSets: one process finds the private
// folder of the checkout and one reads every byte, for one set or for ten.
func TestSweepMergeProcessesDoNotGrowWithItsSets(t *testing.T) {
	for _, count := range []int{1, 2, 10} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			f := newSweepMergeFixture(t)
			for index := range count {
				f.admitFiles(t, fmt.Sprintf("p%02d:run", index), map[string]string{
					fmt.Sprintf("p%02d.out", index): fmt.Sprintf("%d\n", index), "shared.txt": "same\n"})
			}
			before := gitx.GitInvocations()

			require.NoError(t, f.coordinator.MergeSweepOutputs(t.Context()))

			assert.EqualValues(t, 2, gitx.GitInvocations()-before)
			for index := range count {
				assert.Equal(t, fmt.Sprintf("%d\n", index), readInstalled(t, f.dir, fmt.Sprintf("coverage/p%02d.out", index)))
			}
			assert.Equal(t, "same\n", readInstalled(t, f.dir, "coverage/shared.txt"))
			f.requireNoStagingLeft(t)
		})
	}
}

// TestSweepMergeKeepsTaskOrderBetweenSets: one task writes a file where
// another writes a folder. No path is named twice, so both are admitted; the
// set of the task that comes first is merged, whichever answered first, and
// the other is refused whole.
func TestSweepMergeKeepsTaskOrderBetweenSets(t *testing.T) {
	flat := map[string]string{"report": "flat\n", "flat.txt": "flat\n"}
	nested := map[string]string{"report/inner.txt": "inner\n", "nested.txt": "inner\n"}
	for name, tc := range map[string]struct {
		first, second map[string]string
		kept, content string
		left          string
	}{
		"file first":   {first: flat, second: nested, kept: "report", content: "flat\n", left: "nested.txt"},
		"folder first": {first: nested, second: flat, kept: "report/inner.txt", content: "inner\n", left: "flat.txt"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newSweepMergeFixture(t)
			f.admitFiles(t, "b:run", tc.second)
			f.admitFiles(t, "a:run", tc.first)

			err := f.coordinator.MergeSweepOutputs(t.Context())

			require.ErrorContains(t, err, "b:run")
			assert.Equal(t, ReasonDestinationComponent, OutputFaultReason(err))
			assert.Equal(t, tc.content, readInstalled(t, f.dir, "coverage/"+tc.kept))
			assert.NoFileExists(t, filepath.Join(f.dir, "coverage", tc.left), "the refused set left nothing")
			f.requireNoStagingLeft(t)
		})
	}
}

// TestSweepMergeRefusesOnlyTheSetAtFault: a set whose bytes are not what its
// manifest promised, or whose object is gone, is refused for that reason, and
// the sets staged with it are merged.
func TestSweepMergeRefusesOnlyTheSetAtFault(t *testing.T) {
	removeObject := func(t *testing.T, f *sweepMergeFixture, oid string) {
		require.NoError(t, os.Remove(filepath.Join(f.dir, ".git", "objects", oid[:2], oid[2:])))
	}
	for name, tc := range map[string]struct {
		spoil  func(*testing.T, *sweepMergeFixture, *sweepSet)
		reason OutputReason
	}{
		"other bytes": {reason: ReasonContentDigest, spoil: func(_ *testing.T, _ *sweepMergeFixture, set *sweepSet) {
			set.manifest.Entries[0].SHA256 = digestOf("something else")
		}},
		"object gone": {reason: ReasonBytesMissing, spoil: func(t *testing.T, f *sweepMergeFixture, set *sweepSet) {
			objects, err := readOutputObjects(t.Context(), InstallRequest{Git: f.git, Manifest: set.manifest})
			require.NoError(t, err)
			removeObject(t, f, objects[0])
		}},
		"tree gone": {reason: ReasonBytesMissing, spoil: func(t *testing.T, f *sweepMergeFixture, set *sweepSet) {
			removeObject(t, f, set.manifest.OutputTree)
		}},
		"folder of the tree gone": {reason: ReasonBytesMissing, spoil: func(t *testing.T, f *sweepMergeFixture, set *sweepSet) {
			removeObject(t, f, f.run(t, "rev-parse", set.manifest.OutputTree+":coverage"))
		}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newSweepMergeFixture(t)
			f.admitFiles(t, "a:run", map[string]string{"a.out": "a\n"})
			spoiled := f.admitFiles(t, "b:run", map[string]string{"b.out": "b\n"})
			f.admitFiles(t, "c:run", map[string]string{"c.out": "c\n"})
			tc.spoil(t, f, spoiled)

			err := f.coordinator.MergeSweepOutputs(t.Context())

			assert.Equal(t, tc.reason, OutputFaultReason(err))
			assert.Equal(t, "a\n", readInstalled(t, f.dir, "coverage/a.out"))
			assert.NoFileExists(t, filepath.Join(f.dir, "coverage", "b.out"))
			assert.Equal(t, "c\n", readInstalled(t, f.dir, "coverage/c.out"))
			for task, outcome := range map[string]string{"a:run": OutputsAdmitted, "b:run": OutputsRejected, "c:run": OutputsAdmitted} {
				actual, _ := f.coordinator.sweepOutputs.resolveOutcome(task)
				assert.Equal(t, outcome, actual, task)
			}
			f.requireNoStagingLeft(t)
		})
	}
}

// TestSweepMergeRequiresCleanReaderExit: bytes read from a git process that
// then failed are not merged, whether sets are staged together or alone.
func TestSweepMergeRequiresCleanReaderExit(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the failing Git process fixture uses a POSIX shell")
	}
	f := newSweepMergeFixture(t)
	f.admitFiles(t, "a:run", map[string]string{"a.out": "a\n"})
	f.admitFiles(t, "b:run", map[string]string{"b.out": "b\n"})
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	bin := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(bin, "git"), []byte(
		"#!/bin/sh\n\"$DISPAT_TEST_REAL_GIT\" \"$@\" || exit\ncase \" $* \" in *' cat-file --batch '*) exit 73 ;; esac\n"), 0o755))
	t.Setenv("DISPAT_TEST_REAL_GIT", realGit)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	err = f.coordinator.MergeSweepOutputs(t.Context())

	require.ErrorContains(t, err, "exit status 73")
	assert.NoDirExists(t, filepath.Join(f.dir, "coverage"))
	f.requireNoStagingLeft(t)
}

// TestInterruptedSweepMergeMovesNothing: a merge that starts cancelled
// refuses every set and leaves the checkout and its private folder alone.
func TestInterruptedSweepMergeMovesNothing(t *testing.T) {
	f := newSweepMergeFixture(t)
	f.admitFiles(t, "a:run", map[string]string{"a.out": "a\n"})
	f.admitFiles(t, "b:run", map[string]string{"b.out": "b\n"})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	err := f.coordinator.MergeSweepOutputs(ctx)

	require.ErrorContains(t, err, "a:run")
	require.ErrorContains(t, err, "b:run")
	assert.NoDirExists(t, filepath.Join(f.dir, "coverage"))
	f.requireNoStagingLeft(t)
}

// cancellingLog cancels a run when a line with its text is logged.
type cancellingLog struct {
	text   string
	cancel context.CancelFunc
}

func (l cancellingLog) Write(line []byte) (int, error) {
	if strings.Contains(string(line), l.text) {
		l.cancel()
	}
	return len(line), nil
}

// TestCancelledSweepMergeIsNotReportedAsMissingBytes: a run cancelled while
// its sets are staged, or before the first of them is moved, says that it was
// cancelled and gives no output reason, because nothing is wrong with a set.
func TestCancelledSweepMergeIsNotReportedAsMissingBytes(t *testing.T) {
	for name, tc := range map[string]struct {
		logged, message string
	}{
		"while staging": {logged: "object reader opened", message: "cancelled while its tree was listed"},
		"before moving": {logged: sweepBatchStagedMessage, message: "cancelled before any of it was moved"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newSweepMergeFixture(t)
			f.admitFiles(t, "a:run", map[string]string{"a.out": "a\n"})
			f.admitFiles(t, "b:run", map[string]string{"b.out": "b\n"})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			log := zerolog.New(cancellingLog{text: tc.logged, cancel: cancel}).Level(zerolog.TraceLevel)
			f.git.Log, f.coordinator.Log = log, log

			err := f.coordinator.MergeSweepOutputs(ctx)

			require.ErrorIs(t, err, context.Canceled)
			assert.Equal(t, 2, strings.Count(err.Error(), tc.message), err.Error())
			assert.Empty(t, OutputFaultReason(err))
			assert.NotContains(t, err.Error(), string(ReasonBytesMissing))
			assert.NoDirExists(t, filepath.Join(f.dir, "coverage"))
			f.requireNoStagingLeft(t)
		})
	}
}

// TestSweepBatchesAreBounded: what a merge holds staged together is bounded in
// bytes, in files and in folders, and a large set is staged alone.
func TestSweepBatchesAreBounded(t *testing.T) {
	sized := func(sizes ...int64) []*sweepSet {
		sets := make([]*sweepSet, 0, len(sizes))
		for _, size := range sizes {
			sets = append(sets, &sweepSet{manifest: &OutputManifest{Bytes: size}})
		}
		return sets
	}
	assert.Equal(t, 1, countSweepBatch(sized(sweepBatchMaximumBytes+1, 1)), "a large set is alone")
	assert.Equal(t, 1, countSweepBatch(sized(1, sweepBatchMaximumBytes)), "a set that does not fit waits")
	assert.Equal(t, 2, countSweepBatch(sized(1, sweepBatchMaximumBytes-1, 1)))
	assert.Equal(t, 3, countSweepBatch(sized(0, 0, 0)))
	assert.Equal(t, sweepBatchMaximumSets, countSweepBatch(sized(make([]int64, sweepBatchMaximumSets+1)...)))

	// Empty files and links weigh no bytes, and each still takes a file.
	filed := func(counts ...int) []*sweepSet {
		sets := make([]*sweepSet, 0, len(counts))
		for _, files := range counts {
			sets = append(sets, &sweepSet{manifest: &OutputManifest{Files: files}})
		}
		return sets
	}
	assert.Equal(t, 1, countSweepBatch(filed(sweepBatchMaximumFiles+1, 1)), "a set of many files is alone")
	assert.Equal(t, 1, countSweepBatch(filed(1, sweepBatchMaximumFiles)), "a set that does not fit waits")
	assert.Equal(t, 2, countSweepBatch(filed(1, sweepBatchMaximumFiles-1, 1)))
}

// TestSweepMergeStagesLinksAndEmptySets: a set with a link, an executable and
// an empty root keep what they are when they are staged with others.
func TestSweepMergeStagesLinksAndEmptySets(t *testing.T) {
	f := newSweepMergeFixture(t)
	f.admitFiles(t, "a:run", map[string]string{"a.out": "a\n"})
	root := filepath.Join(f.dir, "coverage")
	f.writeAtRoot(t, "coverage/tool", "#!/bin/sh\n")
	hasModesAndLinks := runtime.GOOS != "windows"
	if hasModesAndLinks {
		require.NoError(t, os.Chmod(filepath.Join(root, "tool"), 0o755))
		require.NoError(t, os.Symlink("tool", filepath.Join(root, "latest")))
	}
	manifest, err := f.captureSweep(t, []string{"coverage"})
	require.NoError(t, err)
	require.NoError(t, os.RemoveAll(root))
	f.coordinator.sweepOutputs.admit(&sweepSet{task: "b:run", packageName: "b", repository: f.git, manifest: manifest})
	f.admitFiles(t, "c:run", nil)

	require.NoError(t, f.coordinator.MergeSweepOutputs(t.Context()))

	if hasModesAndLinks {
		target, err := os.Readlink(filepath.Join(root, "latest"))
		require.NoError(t, err)
		assert.Equal(t, "tool", target)
		info, err := os.Stat(filepath.Join(root, "tool"))
		require.NoError(t, err)
		assert.NotZero(t, info.Mode().Perm()&0o100, "the executable stays one")
	}
	assert.True(t, strings.HasPrefix(readInstalled(t, f.dir, "coverage/tool"), "#!"))
	f.requireNoStagingLeft(t)
}
