// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57: CCME §28.8 vector 64. The first node pushes the inert task refs
// and the slot roots while the probe replies are awaited (§28.2, §28.4); the
// signed roster, the graph root and every notice follow a passed preflight.
// A preflight refused after those refs landed leaves nothing behind, and the
// next run starts without reconciliation.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	refsAheadTaskPrefix        = "dispat-task-"
	refsAheadSlotPrefix        = "dispat-slot-"
	refsAheadLedgerPrefix      = "dispat-ledger-"
	refsAheadGraphPrefix       = "dispat-graph-"
	refsAheadLedgerDocument    = "dispat/choreography-ledger.json"
	refsAheadReconcileText     = "exact reconciliation is required"
	refsAheadLockAttemptPrefix = "dispat-release-lock-attempt-"
	refsAheadAwaitLimit        = 30 * time.Second
	refsAheadAwaitInterval     = 20 * time.Millisecond
	refsAheadSilentPreflight   = 5
	refsAheadAnsweredPreflight = 30
	refsAheadRoleField         = "role"
	refsAheadNodeField         = "node"
	refsAheadOrchestratorRole  = "orchestrator"
	refsAheadProbeKind         = "-probe-"
	refsAheadWorkerPrefix      = "dispat-worker-"
	// refsAheadLedgerCreateHook refuses every push that creates or moves a
	// ledger or a graph root: phase B's create.
	refsAheadLedgerCreateHook = `#!/bin/sh
set -eu
while read -r old new ref; do
 case "$ref" in
 refs/heads/dispat-ledger-*|refs/heads/dispat-graph-*)
  printf 'rejecting the ledger create\n' >&2
  exit 1 ;;
 esac
done
`
	// refsAheadLedgerAdvanceHook refuses every push that moves an existing
	// ledger, and lets its create through.
	refsAheadLedgerAdvanceHook = `#!/bin/sh
set -eu
while read -r old new ref; do
 case "$ref" in
 refs/heads/dispat-ledger-*)
  case "$old" in
  *[!0]*) printf 'rejecting a ledger advance\n' >&2; exit 1 ;;
  esac ;;
 esac
done
`
)

// executionAwaitInertRefs waits until the run has pushed its task ref and a
// slot root, and fails where the roster or the graph root got there first.
func executionAwaitInertRefs(t *testing.T, rig *executionRig) {
	t.Helper()
	require.Eventually(t, func() bool {
		return len(executionProtocolRefs(t, rig.mailbox, refsAheadTaskPrefix)) > 0 &&
			len(executionProtocolRefs(t, rig.mailbox, refsAheadSlotPrefix)) > 0
	}, refsAheadAwaitLimit, refsAheadAwaitInterval, "the inert refs reach the mailbox while the reply is awaited")
	executionRequireNoPhaseB(t, rig)
}

// executionRequireNoPhaseB fails where the mailbox holds a ledger or a graph
// root.
func executionRequireNoPhaseB(t *testing.T, rig *executionRig) {
	t.Helper()
	require.Empty(t, executionProtocolRefs(t, rig.mailbox, refsAheadLedgerPrefix), "no roster before preflight passed")
	require.Empty(t, executionProtocolRefs(t, rig.mailbox, refsAheadGraphPrefix), "no graph root before preflight passed")
}

// executionAnswerProbe plays the node on the probe branch: a claim and a
// report, changed as the scenario says.
func executionAnswerProbe(t *testing.T, rig *executionRig, branch string, change func(map[string]any)) {
	t.Helper()
	writer := newExecutionFakeOrchestrator(t, rig.mailbox)
	assignment := executionMessage(t, rig.mailbox, branch, "assignment")
	offered := executionTipOID(t, rig.mailbox, branch)
	claim := writer.commit(executionMessageOptions{secret: executionSecret, kind: "claim", isSigned: true},
		executionDocument(t, executionClaim(assignment, offered)), offered)
	bareGit(t, rig.mailbox, "update-ref", "refs/heads/"+branch, claim)
	reply := executionReply(assignment, offered)
	report, isReport := reply["report"].(map[string]any)
	require.True(t, isReport)
	if change != nil {
		change(report)
	}
	result := writer.commit(executionMessageOptions{secret: executionSecret, kind: "result", isSigned: true},
		executionDocument(t, reply), claim)
	bareGit(t, rig.mailbox, "update-ref", "refs/heads/"+branch, result)
}

// executionRequireCleanNextRun releases the same repository again with a
// real node: it starts without reconciliation and completes.
func executionRequireCleanNextRun(t *testing.T, rig *executionRig) {
	t.Helper()
	executionReleaseAgain(t, rig)
	assert.Equal(t, []string{"core@0.1.0"}, rig.repo.TagList())
}

// executionReleaseAgain is the next release of executionRequireCleanNextRun,
// without its check of the checkout's tags.
func executionReleaseAgain(t *testing.T, rig *executionRig) {
	t.Helper()
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0)
	res := rig.release()
	worker.proc.Signal(syscall.SIGINT)
	worker.proc.Wait()
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.NotContains(t, res.Stdout+res.Stderr, refsAheadReconcileText, "the next run needs no reconciliation")
}

// TestExecutionPreflightRefusedAfterInertRefsLeavesNothing: vector 64, first
// half, for each way preflight is refused once the inert refs have landed.
func TestExecutionPreflightRefusedAfterInertRefsLeavesNothing(t *testing.T) {
	for name, tc := range map[string]struct {
		preflight   int
		change      func(map[string]any)
		isSilent    bool
		isInterrupt bool
		says        string
	}{
		"a node reporting a capacity of 0": {preflight: refsAheadAnsweredPreflight,
			change: func(report map[string]any) { report["capacity"] = 0 }, says: "capacity"},
		"a node that never answers": {preflight: refsAheadSilentPreflight, isSilent: true,
			says: "did not pass preflight"},
		"an interrupt while the reply is awaited": {preflight: refsAheadAnsweredPreflight, isInterrupt: true},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newExecutionRig(t, func(cfg *models.File) {
				cfg.Execution.Timeouts = &models.ExecutionTimeoutsConfig{Preflight: tc.preflight}
			})
			started := rig.repo.StartReleaseEnv(rig.env(), "release", "--return-endpoint", rig.returnURL)
			branch := executionAwaitBranch(t, rig, "probe")
			executionAwaitInertRefs(t, rig)
			switch {
			case tc.isInterrupt:
				started.Signal(syscall.SIGINT)
			case !tc.isSilent:
				executionAnswerProbe(t, rig, branch, tc.change)
			}

			res := started.Wait()

			require.NotEqual(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			if tc.says != "" {
				requireExecutionRefusal(t, res, executionRefusalCode, executionConfigurationCategory)
				assert.Contains(t, diagnosticText(res), tc.says)
			}
			assert.Equal(t, 0, buildRuns(rig.repo), "no stage of any package ran")
			assert.Empty(t, rig.repo.TagList(), "nothing was tagged")
			assert.False(t, remoteHoldsLock(t, rig.origin), "the lock was given back")
			assert.Empty(t, rig.branches(), "the close deleted the probe and every inert ref")
			executionRequireCleanNextRun(t, rig)
		})
	}
}

// TestExecutionInertRefsPrecedeTheLastProbeReply: vector 64, second half.
// The inert refs exist before the node answers its probe; the roster signed
// after the passed preflight names exactly the first node and that node.
func TestExecutionInertRefsPrecedeTheLastProbeReply(t *testing.T) {
	rig := newExecutionRig(t)
	started := rig.repo.StartReleaseEnv(rig.env(), "release", "--return-endpoint", rig.returnURL)
	branch := executionAwaitBranch(t, rig, "probe")
	executionAwaitInertRefs(t, rig)
	executionAnswerProbe(t, rig, branch, nil)

	res := started.Wait()

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	ledgers := executionProtocolRefs(t, rig.mailbox, refsAheadLedgerPrefix)
	require.Len(t, ledgers, 1)
	assert.ElementsMatch(t, []string{executionFirstNodeName(t, res), executionNode},
		executionRosterNames(t, rig.mailbox, ledgers[0]), "the roster names exactly the nodes that passed")
}

// executionRosterNames reads the signed roster off a ledger's root.
func executionRosterNames(t *testing.T, mailbox, ledger string) []string {
	t.Helper()
	for _, commit := range strings.Fields(bareGit(t, mailbox, "rev-list", "--first-parent", "--reverse",
		"refs/heads/"+ledger)) {
		entries := strings.Fields(bareGit(t, mailbox, "ls-tree", "-r", "--name-only", commit))
		if !slices.Contains(entries, refsAheadLedgerDocument) {
			continue
		}
		var root struct {
			Roster *struct {
				Nodes []struct {
					Name string `json:"name"`
				} `json:"nodes"`
			} `json:"roster"`
		}
		require.NoError(t, json.Unmarshal([]byte(bareGit(t, mailbox, "cat-file", "blob",
			commit+":"+refsAheadLedgerDocument)), &root))
		if root.Roster == nil {
			continue
		}
		names := make([]string, 0, len(root.Roster.Nodes))
		for _, node := range root.Roster.Nodes {
			names = append(names, node.Name)
		}
		return names
	}
	t.Fatalf("ledger %s has no signed roster", ledger)
	return nil
}

// executionFirstNodeName is the name the first node logs itself under.
func executionFirstNodeName(t *testing.T, res harness.RunResult) string {
	t.Helper()
	for _, event := range executionEvents(res) {
		if event.Str(refsAheadRoleField) == refsAheadOrchestratorRole && event.Str(refsAheadNodeField) != "" {
			return event.Str(refsAheadNodeField)
		}
	}
	t.Fatalf("the first node never logged its name\nstdout:\n%s", res.Stdout)
	return ""
}

// TestExecutionFirstNodeKilledAfterInertRefsStartsTheNextRun: a first node
// killed once the inert refs landed and before any reply leaves them, with
// its probe, and no ledger or graph root. The next release in the checkout,
// with no step taken by hand, finds the killed run's admission inert,
// settles its lock, deletes its authenticated probe and completes beside the
// killed run's inert refs, which stay for the operator, as the
// documentation's recovery text says.
func TestExecutionFirstNodeKilledAfterInertRefsStartsTheNextRun(t *testing.T) {
	rig := newExecutionRig(t)
	started := rig.repo.StartReleaseEnv(rig.env(), "release", "--return-endpoint", rig.returnURL)
	probe := executionAwaitBranch(t, rig, "probe")
	executionAwaitInertRefs(t, rig)

	started.Signal(syscall.SIGKILL)
	killed := started.Wait()

	require.NotEqual(t, 0, killed.Code)
	executionRequireNoPhaseB(t, rig)
	inert := append(executionProtocolRefs(t, rig.mailbox, refsAheadTaskPrefix),
		executionProtocolRefs(t, rig.mailbox, refsAheadSlotPrefix)...)
	executionReleaseAgain(t, rig)
	// The killed run's local lock attempt tag stays in the checkout, as it
	// does after any kill; the release itself is tagged.
	tags := rig.repo.TagList()
	assert.Contains(t, tags, "core@0.1.0")
	for _, tag := range tags {
		assert.True(t, tag == "core@0.1.0" || strings.HasPrefix(tag, refsAheadLockAttemptPrefix), "unexpected tag %s", tag)
	}
	assert.False(t, remoteHoldsLock(t, rig.origin), "the next run returned the lock")
	assert.NotContains(t, rig.branches(), "refs/heads/"+probe, "the next run deleted the killed run's probe")
	for _, branch := range inert {
		assert.Contains(t, rig.branches(), "refs/heads/"+branch, "the killed run's inert refs are left for the operator")
	}
}

// executionAwaitProbeOf waits for the probe branch of node.
func executionAwaitProbeOf(t *testing.T, rig *executionRig, node string) string {
	t.Helper()
	var probe string
	require.Eventually(t, func() bool {
		for _, ref := range rig.branches() {
			name := strings.TrimPrefix(ref, "refs/heads/")
			if strings.HasPrefix(name, refsAheadWorkerPrefix+node+"-") && strings.Contains(name, refsAheadProbeKind) {
				probe = name
				return true
			}
		}
		return false
	}, refsAheadAwaitLimit, refsAheadAwaitInterval, "the probe of %s reaches the mailbox", node)
	return probe
}

// TestExecutionTwoNodePreflightAfterInertRefs: vector 64 with two probed
// nodes. The inert refs land while both replies are awaited. Where one node
// reports a capacity of 0 or never answers, the run writes no roster, graph
// root or notice, runs nothing and deletes both probes and every inert ref,
// and the next run with both nodes completes. Where both pass, the roster
// names exactly the first node and the two nodes.
func TestExecutionTwoNodePreflightAfterInertRefs(t *testing.T) {
	for name, tc := range map[string]struct {
		preflight int
		second    func(map[string]any)
		isSilent  bool
		isPassed  bool
		says      string
	}{
		"both nodes pass": {preflight: refsAheadAnsweredPreflight, isPassed: true},
		"the second reports a capacity of 0": {preflight: refsAheadAnsweredPreflight,
			second: func(report map[string]any) { report["capacity"] = 0 }, says: "capacity"},
		"the second never answers": {preflight: refsAheadSilentPreflight, isSilent: true,
			says: "did not pass preflight"},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newExecutionRig(t, func(cfg *models.File) {
				cfg.Execution.Workers = append(cfg.Execution.Workers, models.ExecutionWorkerConfig{
					Name: executionSecondNode, Endpoint: cfg.Execution.Workers[0].Endpoint})
				cfg.Execution.Timeouts = &models.ExecutionTimeoutsConfig{Preflight: tc.preflight}
			})
			started := rig.repo.StartReleaseEnv(rig.env(), "release", "--return-endpoint", rig.returnURL)
			first := executionAwaitProbeOf(t, rig, executionNode)
			second := executionAwaitProbeOf(t, rig, executionSecondNode)
			executionAwaitInertRefs(t, rig)
			executionAnswerProbe(t, rig, first, nil)
			if !tc.isSilent {
				executionAnswerProbe(t, rig, second, tc.second)
			}

			res := started.Wait()

			if tc.isPassed {
				require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
				ledgers := executionProtocolRefs(t, rig.mailbox, refsAheadLedgerPrefix)
				require.Len(t, ledgers, 1)
				assert.ElementsMatch(t, []string{executionFirstNodeName(t, res), executionNode, executionSecondNode},
					executionRosterNames(t, rig.mailbox, ledgers[0]), "the roster names exactly the nodes that passed")
				return
			}
			require.NotEqual(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			requireExecutionRefusal(t, res, executionRefusalCode, executionConfigurationCategory)
			assert.Contains(t, diagnosticText(res), tc.says)
			assert.Equal(t, 0, buildRuns(rig.repo), "no stage of any package ran")
			assert.Empty(t, rig.repo.TagList(), "nothing was tagged")
			assert.False(t, remoteHoldsLock(t, rig.origin), "the lock was given back")
			assert.Empty(t, rig.branches(), "the close deleted both probes and every inert ref")
			workers := rig.startWorkers([]string{executionNode, executionSecondNode}, 1)
			again := rig.release()
			stopAll(t, workers)
			require.Equal(t, 0, again.Code, "stdout:\n%s\nstderr:\n%s", again.Stdout, again.Stderr)
			assert.NotContains(t, again.Stdout+again.Stderr, refsAheadReconcileText, "the next run needs no reconciliation")
			assert.Equal(t, []string{"core@0.1.0"}, rig.repo.TagList())
		})
	}
}

// TestExecutionRefusedLedgerCreateLeavesNothing: a mailbox that refuses the
// create of the ledger and the graph root after a passed preflight applied
// nothing of it. The run is refused, reads back that no ledger exists, and
// deletes its probe and every inert ref with no W244, so the next run starts
// without reconciliation (§28.4, vector 64).
func TestExecutionRefusedLedgerCreateLeavesNothing(t *testing.T) {
	rig := newExecutionRig(t)
	hook := filepath.Join(rig.mailbox, "hooks", "pre-receive")
	require.NoError(t, os.WriteFile(hook, []byte(refsAheadLedgerCreateHook), 0o755))
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0)

	res := rig.release()

	stopAll(t, []*executionWorker{worker})
	require.NotEqual(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.False(t, harness.IsCodePresent(executionEvents(res), executionRetainedCode),
		"no ref is retained\nstdout:\n%s", res.Stdout)
	assert.Equal(t, 0, buildRuns(rig.repo), "no stage of any package ran")
	assert.Empty(t, rig.repo.TagList(), "nothing was tagged")
	assert.False(t, remoteHoldsLock(t, rig.origin), "the lock was given back")
	assert.Empty(t, rig.branches(), "the close deleted the probe and every inert ref")
	require.NoError(t, os.Remove(hook))
	executionRequireCleanNextRun(t, rig)
}

// TestExecutionRefusedLedgerAdvanceKeepsTheRefs: once the ledger exists, a
// claim may exist, so a run refused after it keeps every ref and reports
// W244 for exact recovery.
func TestExecutionRefusedLedgerAdvanceKeepsTheRefs(t *testing.T) {
	rig := newExecutionRig(t)
	hook := filepath.Join(rig.mailbox, "hooks", "pre-receive")
	require.NoError(t, os.WriteFile(hook, []byte(refsAheadLedgerAdvanceHook), 0o755))
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0)

	res := rig.release()

	stopAll(t, []*executionWorker{worker})
	require.NotEqual(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.True(t, harness.IsCodePresent(executionEvents(res), executionRetainedCode),
		"the refs are retained\nstdout:\n%s", res.Stdout)
	assert.Len(t, executionProtocolRefs(t, rig.mailbox, refsAheadLedgerPrefix), 1, "the ledger is kept")
	assert.NotEmpty(t, executionProtocolRefs(t, rig.mailbox, refsAheadTaskPrefix), "the task refs are kept")
	assert.Empty(t, rig.repo.TagList(), "nothing was tagged")
}
