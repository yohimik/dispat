// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// A path mailbox with a reference-transaction hook.
//
// git runs a repository's reference-transaction hook for every ref
// transaction, receive-pack's included. A write in place states, besides its
// updates, a verify line for each ref it relies on, and git hands the hook
// each such line as `<old> <zero> <ref>`, which no hook can tell from a
// delete and which a push never sends. A mailbox with that hook is therefore
// written through `git push`, so the hook is handed what a push hands it.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	// pathRefHookRefusingScript refuses, once prepared, any transaction
	// that deletes a coordination branch.
	pathRefHookRefusingScript = `#!/bin/sh
[ "$1" = prepared ] || exit 0
refused=0
while read -r old new ref; do
	case "$ref" in refs/heads/dispat-*) ;; *) continue ;; esac
	case "$new" in *[!0]*) ;; *) refused=1 ;; esac
done
exit "$refused"
`
	// pathRefHookRecordingFormat appends each line the hook is handed to a
	// file, after the transaction's state.
	pathRefHookRecordingFormat = "#!/bin/sh\nwhile read -r line; do printf '%%s %%s\\n' \"$1\" \"$line\" >> %q; done\n"
	pathRefHookName            = "reference-transaction"
	pathRefHookMode            = 0o755
	pathRefHookZeroMark        = "zero"
	pathRefHookObjectMark      = "object"
	pathRefHookDispatPrefix    = "refs/heads/dispat-"
	pathRefHookOtherRef        = "other"
)

// pathRefHookOutcome is what a sweep left that does not depend on how its
// mailbox was named.
type pathRefHookOutcome struct {
	code     int
	node     string
	retained bool
	branches map[string]int
}

// pathRefHookBranchKinds counts the coordination branches a mailbox holds by
// kind: the name up to its first run-specific part.
func pathRefHookBranchKinds(t *testing.T, mailbox string) map[string]int {
	t.Helper()
	kinds := map[string]int{}
	for _, branch := range executionMailboxBranches(t, mailbox) {
		kinds[pathRefHookKind(branch)]++
	}
	return kinds
}

// pathRefHookKind is a ref's kind: a coordination branch's name up to its
// first run-specific part, any other ref as one kind.
func pathRefHookKind(ref string) string {
	name, isCoordination := strings.CutPrefix(ref, pathRefHookDispatPrefix)
	if !isCoordination {
		return pathRefHookOtherRef
	}
	kind, _, _ := strings.Cut(name, "-")
	return kind
}

// runPathRefHookSweep runs one sweep through a mailbox spelled as given,
// whose hooks folder holds hook as its reference-transaction hook.
func runPathRefHookSweep(t *testing.T, spelling pathMailboxSpelling, hook func(mailbox string) string) (pathRefHookOutcome, string) {
	t.Helper()
	return runPathMailboxSweep(t, spelling, func(mailbox string) {
		hooks := filepath.Join(mailbox, "hooks")
		require.NoError(t, os.MkdirAll(hooks, pathRefHookMode))
		require.NoError(t, os.WriteFile(filepath.Join(hooks, pathRefHookName), []byte(hook(mailbox)), pathRefHookMode))
	})
}

// runPathMailboxSweep runs one sweep through a mailbox spelled as given,
// after arrange shaped the mailbox, and answers what it left and the
// mailbox.
func runPathMailboxSweep(t *testing.T, spelling pathMailboxSpelling, arrange func(mailbox string)) (pathRefHookOutcome, string) {
	t.Helper()
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.Scripts["tests"] = models.Script{executionRecordingScript}
		executionSweepPinnedToWorkers(cfg)
	}, spellRigMailbox(spelling))
	arrange(rig.mailbox)
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox, spellNodeMailbox(rig.mailbox, spelling)), 0)
	result := rig.sweep(nil)
	replies := stopAll(t, []*executionWorker{worker})
	t.Logf("%s: exit %d\nstderr:\n%s\nworker:\n%s", spelling.name, result.Code, result.Stderr, replies[0].Stderr)
	return pathRefHookOutcome{code: result.Code, node: rig.nodesByPackage()["core"],
		retained: harness.IsCodePresent(result.Events, executionRetainedCode),
		branches: pathRefHookBranchKinds(t, rig.mailbox)}, rig.mailbox
}

// TestExecutionPathMailboxRefusedDeletesEndAsThroughTheTransport: a mailbox
// whose reference-transaction hook refuses every prepared transaction that
// deletes a coordination branch gives a sweep through its path the same
// exit, placement, W244 and coordination branches left behind, by kind, as a
// sweep through its file:// URL; the task runs on the worker and the refused
// deletes leave branches behind.
func TestExecutionPathMailboxRefusedDeletesEndAsThroughTheTransport(t *testing.T) {
	outcomes := map[string]pathRefHookOutcome{}
	for _, spelling := range pathMailboxSpellings {
		outcomes[spelling.name], _ = runPathRefHookSweep(t, spelling, func(string) string { return pathRefHookRefusingScript })
	}
	path, transport := outcomes[pathMailboxPathSpellingName], outcomes[pathMailboxFileURLSpelling]
	assert.Equal(t, transport, path)
	assert.Equal(t, executionNode, path.node, "the task ran on the worker")
	assert.NotEmpty(t, path.branches, "the refused deletes left coordination branches behind")
}

// pathRefHookLines are the kinds of line a recording hook was handed: the
// transaction's state, whether the old and the new value are the zero id,
// and the ref's kind.
func pathRefHookLines(t *testing.T, record string) []string {
	t.Helper()
	content, err := os.ReadFile(record)
	require.NoError(t, err)
	mark := func(oid string) string {
		if strings.Trim(oid, "0") == "" {
			return pathRefHookZeroMark
		}
		return pathRefHookObjectMark
	}
	var lines []string
	for line := range strings.Lines(string(content)) {
		fields := strings.Fields(line)
		require.Len(t, fields, 4, "a hook line is a state, two values and a ref: %q", line)
		lines = append(lines, strings.Join([]string{fields[0], mark(fields[1]), mark(fields[2]), pathRefHookKind(fields[3])}, " "))
	}
	slices.Sort(lines)
	return slices.Compact(lines)
}

// TestExecutionPathMailboxRefHookSeesWhatAPushHandsIt: a mailbox's
// reference-transaction hook that records what it is handed records the
// same kinds of line, by state, zero or object old and new value and ref
// kind, for a sweep through the mailbox's path as for one through its
// file:// URL, and both sweeps end with exit 0 and their task on the worker.
func TestExecutionPathMailboxRefHookSeesWhatAPushHandsIt(t *testing.T) {
	lines := map[string][]string{}
	for _, spelling := range pathMailboxSpellings {
		record := filepath.Join(t.TempDir(), "transactions")
		outcome, _ := runPathRefHookSweep(t, spelling, func(string) string {
			return fmt.Sprintf(pathRefHookRecordingFormat, record)
		})
		require.Equal(t, 0, outcome.code, spelling.name)
		assert.Equal(t, executionNode, outcome.node, "%s: the task ran on the worker", spelling.name)
		lines[spelling.name] = pathRefHookLines(t, record)
	}
	assert.NotEmpty(t, lines[pathMailboxPathSpellingName])
	assert.Equal(t, lines[pathMailboxFileURLSpelling], lines[pathMailboxPathSpellingName])
}

// pathPackedRefsLockName is the lock git takes on packed-refs for every
// transaction that deletes a ref, and for no other.
const pathPackedRefsLockName = "packed-refs.lock"

// TestExecutionPathMailboxLockedDeletesEndAsThroughTheTransport: a mailbox
// whose packed-refs another writer holds locked refuses every delete and
// takes every other write. A sweep through its path writes in place, is
// refused its deletes as receive-pack refuses them, and ends with the same
// exit, placement, W244 and coordination branches left behind, by kind, as a
// sweep through its file:// URL; the task runs on the worker, W244 is
// reported, and the lock is the other writer's still.
func TestExecutionPathMailboxLockedDeletesEndAsThroughTheTransport(t *testing.T) {
	outcomes := map[string]pathRefHookOutcome{}
	for _, spelling := range pathMailboxSpellings {
		var lock string
		outcomes[spelling.name], _ = runPathMailboxSweep(t, spelling, func(mailbox string) {
			lock = filepath.Join(mailbox, pathPackedRefsLockName)
			require.NoError(t, os.WriteFile(lock, nil, pathRefHookMode))
		})
		assert.FileExists(t, lock, "%s: the other writer's lock stays", spelling.name)
	}
	path, transport := outcomes[pathMailboxPathSpellingName], outcomes[pathMailboxFileURLSpelling]
	assert.Equal(t, transport, path)
	assert.Equal(t, executionNode, path.node, "the task ran on the worker")
	assert.True(t, path.retained, "the refused deletes were reported")
	assert.NotEmpty(t, path.branches, "the refused deletes left coordination branches behind")
}
