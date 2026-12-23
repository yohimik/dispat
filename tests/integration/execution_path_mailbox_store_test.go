// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// What a path mailbox's own store asks of a write in place.
//
// A copy into a path mailbox writes loose objects. One of as many objects as
// git's default unpack limit is synced, as git syncs the pack it would keep;
// an unpack limit an operator stated, or a copy past the copy's own ceiling,
// leaves the write to `git push`, which keeps a pack. A mailbox whose refs
// live in reftable, or that folds the case of ref names, is read by git
// rather than from its ref files.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	// pathStoreCountEnv names the file the sweep's script writes the
	// number of seeded files it found to.
	pathStoreCountEnv = "DISPAT_IT_PATH_STORE_COUNT"
	// pathStoreCountScript records where it ran, then how many seeded files
	// the package folder holds.
	pathStoreCountScript = executionRecordingScript + ` && ls data | wc -l > "$` + pathStoreCountEnv + `"`
	pathStoreDataFolder  = "data"
	pathStoreFileFormat  = "f%04d.txt"
	pathStoreBodyFormat  = "seeded file %d\n"
	// pathStoreDefaultUnpackFiles is more files than git's default unpack
	// limit of 100 objects, fewer than the copy's ceiling of 1024.
	pathStoreDefaultUnpackFiles = 150
	// pathStoreCeilingFiles is more files than the copy's ceiling.
	pathStoreCeilingFiles = 1100
	// pathStoreStatedUnpackLimit is an unpack limit far below the copies a
	// seeded sweep makes, in git's own suffixed spelling of 1024 for one of
	// the cases.
	pathStoreStatedUnpackLimit = "4"
	pathStoreSuffixedLimit     = "1k"
	pathStoreFolderMode        = 0o755
)

// pathStoreCase is one store a sweep runs through, and how many seeded
// files its package holds.
type pathStoreCase struct {
	name  string
	files int
	// arrange states what the case is about on the mailbox at its real path.
	arrange func(t *testing.T, mailbox string)
	// isHandedOver says the copies go to `git push`.
	isHandedOver bool
}

var pathStoreCases = []pathStoreCase{
	{name: "a copy past git's default unpack limit", files: pathStoreDefaultUnpackFiles,
		arrange: func(*testing.T, string) {}},
	{name: "an unpack limit stated on the mailbox", files: pathStoreDefaultUnpackFiles, isHandedOver: true,
		arrange: func(t *testing.T, mailbox string) {
			bareGit(t, mailbox, "config", "receive.unpackLimit", pathStoreStatedUnpackLimit)
		}},
	{name: "a suffixed transfer unpack limit and a copy past the ceiling", files: pathStoreCeilingFiles,
		isHandedOver: true, arrange: func(t *testing.T, mailbox string) {
			bareGit(t, mailbox, "config", "transfer.unpackLimit", pathStoreSuffixedLimit)
		}},
	{name: "a copy past the ceiling", files: pathStoreCeilingFiles, isHandedOver: true,
		arrange: func(*testing.T, string) {}},
	{name: "refs kept in reftable", files: 1, arrange: func(*testing.T, string) {}},
	{name: "ref names folded by case", files: 1, arrange: func(t *testing.T, mailbox string) {
		bareGit(t, mailbox, "config", "core.ignoreCase", "true")
	}},
}

// newPathStoreRig is a sweep rig whose package holds files seeded files,
// with its mailbox named by its path; a reftable case gets a mailbox that
// keeps its refs in reftable.
func newPathStoreRig(t *testing.T, store pathStoreCase) *executionRig {
	t.Helper()
	path := findPathMailboxSpelling(t, pathMailboxPathSpellingName)
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.Scripts["tests"] = models.Script{pathStoreCountScript}
		executionSweepPinnedToWorkers(cfg)
	}, spellRigMailbox(path))
	for i := range store.files {
		rig.repo.WriteFile(filepath.Join("packages", "core", pathStoreDataFolder, fmt.Sprintf(pathStoreFileFormat, i)),
			fmt.Sprintf(pathStoreBodyFormat, i))
	}
	rig.repo.Commit("chore(core): seed data files")
	if store.name == "refs kept in reftable" {
		require.NoError(t, os.RemoveAll(rig.mailbox))
		require.NoError(t, os.MkdirAll(rig.mailbox, pathStoreFolderMode))
		bareGit(t, rig.mailbox, "init", "-q", "--bare", "--ref-format=reftable", ".")
		bareGit(t, rig.mailbox, "config", "gc.auto", "0")
		bareGit(t, rig.mailbox, "config", "receive.autogc", "false")
	}
	return rig
}

// TestExecutionPathMailboxCopiesWhatItsStoreAllows: a sweep through a path
// mailbox ends with exit 0, its task on the worker reading every seeded file
// of its package, and no lock left, whatever the mailbox's store asks of the
// copy: past git's default unpack limit the copy is written in place and
// synced; an unpack limit stated on the mailbox, in git's plain or suffixed
// spelling, or a copy past the copy's ceiling sends the writes to
// `git push`; and a mailbox whose refs live in reftable or whose ref names
// fold case is read by git and written in place.
func TestExecutionPathMailboxCopiesWhatItsStoreAllows(t *testing.T) {
	for _, store := range pathStoreCases {
		t.Run(store.name, func(t *testing.T) {
			rig := newPathStoreRig(t, store)
			resolved, err := filepath.EvalSymlinks(rig.mailbox)
			require.NoError(t, err)
			store.arrange(t, resolved)
			recorder := harness.NewGitFault(t, harness.GitFault{Pattern: "*" + resolved + "*",
				Nth: pathMailboxNeverFailOrdinal})
			count := filepath.Join(t.TempDir(), "count")
			path := findPathMailboxSpelling(t, pathMailboxPathSpellingName)
			worker := rig.startWorker(executionWorkerConfig(rig.mailbox, spellNodeMailbox(rig.mailbox, path)), 0,
				append(recorder.Env(), pathStoreCountEnv+"="+count)...)
			result := rig.sweep(recorder.Env())
			replies := stopAll(t, []*executionWorker{worker})
			require.Equal(t, 0, result.Code, "stdout:\n%s\nstderr:\n%s\nworker:\n%s",
				result.Stdout, result.Stderr, replies[0].Stderr)
			assert.Equal(t, executionNode, rig.nodesByPackage()["core"], "the task ran on the worker")
			assert.False(t, remoteHoldsLock(t, rig.origin))
			seen, err := os.ReadFile(count)
			require.NoError(t, err)
			assert.Equal(t, strconv.Itoa(store.files), strings.TrimSpace(string(seen)),
				"the task read every seeded file")
			if store.isHandedOver {
				pushes := 0
				for line := range strings.Lines(recorder.Record()) {
					if slices.ContainsFunc(strings.Fields(line), func(field string) bool {
						return slices.Contains(pathHandOverWrites, field)
					}) {
						pushes++
					}
				}
				assert.Positive(t, pushes, "the copies the store declines went through `git push`")
			}
		})
	}
}
