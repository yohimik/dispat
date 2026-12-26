// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57: the Git calls of a compilation run that the fault tables of
// execution_faults_test.go do not reach, failed one at a time on the machine
// that issues them.
//
// The rows were read off one compilation release traced on both machines.
// Each states what the run owes its operator afterwards: whether it ends,
// what it published, whether the release lock and the run locator stay for
// an exact reconciliation, and that no build ran twice. A call that fails once
// costs a retry; a call that can never succeed either refuses the run before
// any build or leaves it retained, never half published.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	// compilationFaultTaskSeconds bounds an accepted attempt whose Result can
	// never arrive, and compilationFaultCancelSeconds the signed Cancel that
	// follows it, so the rows about an unreported Result end in seconds.
	compilationFaultTaskSeconds   = 8
	compilationFaultCancelSeconds = 5
	// compilationFaultAdmissionSeconds bounds how long tasks wait for an
	// admitted node that can never claim them.
	compilationFaultAdmissionSeconds = 8
	compilationFaultDrainingKind     = "member-draining"
	compilationFaultNoClaimKind      = "no-claim-expired"
	// compilationFaultLockLostCode is the diagnostic of a run that cannot
	// show it still owns its release lock.
	compilationFaultLockLostCode = "E336"
)

// compilationFaultOutcome is what a row obliges the run to leave behind.
type compilationFaultOutcome int

const (
	// compilationFaultRecovered: the call is retried, every package is
	// published, and each was built exactly once.
	compilationFaultRecovered compilationFaultOutcome = iota
	// compilationFaultRetained: the run cannot prove every accepted attempt
	// settled, so it publishes nothing and keeps its lock, its signed refs
	// and its run locator for an exact reconciliation.
	compilationFaultRetained
	// compilationFaultRefused: the run stops before any build, publishes
	// nothing and gives its lock back.
	compilationFaultRefused
	// compilationFaultDrained: the only node signs its own drain, every task
	// expires unclaimed, and the run gives its lock back.
	compilationFaultDrained
)

// compilationFaultRow is one faulted call: on which machine, which call,
// and what the run owes afterwards.
type compilationFaultRow struct {
	isFirstNode bool
	fault       harness.GitFault
	outcome     compilationFaultOutcome
	// diagnostic is a code the first node must report, when the row has one.
	diagnostic string
	// maxBuilds bounds how many builds may have run in a retained row: a
	// build that ran before its Result was lost is not run again.
	maxBuilds int
}

// newCompilationFaultRig is the four-package workspace with every build
// pinned to one node and short bounds on a lost Result and on admission.
func newCompilationFaultRig(t *testing.T) *executionRig {
	t.Helper()
	return newExecutionWorkspace(t, recordingBuild, executionOneWorker, func(cfg *models.File) {
		cfg.Execution.Timeouts.Task = compilationFaultTaskSeconds
		cfg.Execution.Timeouts.Cancel = compilationFaultCancelSeconds
		cfg.Execution.Timeouts.Admission = compilationFaultAdmissionSeconds
	})
}

// TestExecutionCompilationGitFaults: the Git calls of a compilation run
// that the older tables leave out, each failed on the machine that makes it.
//
// A pending pick-up ref or a Result output ref the node cannot write once is
// written again: the release completes and no package is built twice. One
// that can never be written leaves the run retained: nothing is published,
// the lock, the signed refs and the run locator stay, and a build whose
// Result was lost is not run again. A node that can never read the signed
// task graph drains itself and every task expires unclaimed. On the first
// node, a ledger that cannot be initialized refuses the run before any
// build; a task push of unknown outcome, a release lock that can no longer
// be read back and a ledger head that can no longer be read leave it
// retained.
func TestExecutionCompilationGitFaults(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for name, row := range map[string]compilationFaultRow{
		"a pending pick-up ref cannot be written once": {
			fault:   harness.GitFault{Pattern: "*push*refs/heads/dispat-pending-*", Nth: 1},
			outcome: compilationFaultRecovered,
		},
		"a Result output ref cannot be written once": {
			fault:   harness.GitFault{Pattern: "*push*refs/heads/dispat-output-*", Nth: 1},
			outcome: compilationFaultRecovered,
		},
		"no pending pick-up ref can be written": {
			fault:   harness.GitFault{Pattern: "*push*refs/heads/dispat-pending-*", Nth: 1, Onward: true},
			outcome: compilationFaultRetained, diagnostic: executionRetainedCode,
		},
		"no Result output ref can be written": {
			fault:   harness.GitFault{Pattern: "*push*refs/heads/dispat-output-*", Nth: 1, Onward: true},
			outcome: compilationFaultRetained, diagnostic: executionRetainedCode, maxBuilds: 1,
		},
		"the signed task graph can never be fetched": {
			fault:   harness.GitFault{Pattern: "*fetch*refs/heads/dispat-graph-*", Nth: 1, Onward: true},
			outcome: compilationFaultDrained,
		},
		"the ledger cannot be initialized": {
			// The first atomic ledger push writes the root; the second is
			// the initialization the run cannot start without.
			isFirstNode: true,
			fault:       harness.GitFault{Pattern: "*push --atomic*refs/heads/dispat-ledger-*", Nth: 2, Onward: true},
			outcome:     compilationFaultRefused, diagnostic: executionRefusalCode,
		},
		"a task push has an unknown outcome": {
			isFirstNode: true,
			fault:       harness.GitFault{Pattern: "*push --atomic*refs/heads/dispat-task-*", Nth: 3, Onward: true},
			outcome:     compilationFaultRetained, diagnostic: executionRetainedCode,
			maxBuilds: len(executionWorkspacePackages),
		},
		"the release lock can no longer be read back": {
			isFirstNode: true,
			fault:       harness.GitFault{Pattern: "*ls-remote --tags*refs/tags/dispat-release-lock", Nth: 3, Onward: true},
			outcome:     compilationFaultRetained, diagnostic: compilationFaultLockLostCode,
			maxBuilds: len(executionWorkspacePackages),
		},
		"the ledger head can no longer be read": {
			isFirstNode: true,
			fault:       harness.GitFault{Pattern: "*ls-remote --heads*refs/heads/dispat-ledger-*", Nth: 3, Onward: true},
			outcome:     compilationFaultRetained, diagnostic: executionRetainedCode,
			maxBuilds: len(executionWorkspacePackages),
		},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newCompilationFaultRig(t)
			fault := harness.NewGitFault(t, row.fault)
			var workerEnv, firstEnv []string
			if row.isFirstNode {
				firstEnv = fault.Env()
			} else {
				workerEnv = fault.Env()
			}
			worker := rig.startWorker(executionWorkerConfig(rig.mailbox,
				func(settings *models.ExecutionConfig) { settings.Concurrency = models.Int(4) }), 0, workerEnv...)

			res := rig.release(firstEnv...)
			stopAll(t, []*executionWorker{worker})

			require.Positive(t, fault.Matches(), "the fault reached the call it names")
			compilationFaultRequireOutcome(t, rig, res, row)
		})
	}
}

// compilationFaultRequireOutcome checks what one row obliges the run to
// leave behind.
func compilationFaultRequireOutcome(t *testing.T, rig *executionRig, res harness.RunResult, row compilationFaultRow) {
	t.Helper()
	for _, pkg := range executionWorkspacePackages {
		assert.LessOrEqual(t, executionBuildCount(rig, pkg), 1, "%s was built at most once: %v", pkg, rig.runs())
	}
	if row.diagnostic != "" {
		assert.True(t, harness.IsCodePresent(executionEvents(res), row.diagnostic),
			"the first node reports %s\nstdout:\n%s", row.diagnostic, res.Stdout)
	}
	if row.outcome == compilationFaultRecovered {
		require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
		assert.ElementsMatch(t, executionWorkspacePackages, executionReleasedPackages(res), "every package was published")
		for _, pkg := range executionWorkspacePackages {
			assert.Equal(t, 1, executionBuildCount(rig, pkg), "%s was built exactly once: %v", pkg, rig.runs())
		}
		assert.False(t, remoteHoldsLock(t, rig.origin), "the completed run gave its lock back")
		return
	}
	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Empty(t, executionReleasedPackages(res), "nothing was published")
	_, locatorErr := os.Stat(filepath.Join(restartReturnRuns(rig), restartActiveRunName))
	switch row.outcome {
	case compilationFaultRetained:
		assert.LessOrEqual(t, len(rig.runs()), row.maxBuilds, "no build started that the row does not allow: %v", rig.runs())
		assert.True(t, remoteHoldsLock(t, rig.origin), "the unsettled run keeps its release lock")
		assert.NoError(t, locatorErr, "the run locator stays for exact reconciliation")
		assert.NotEmpty(t, executionProtocolRefs(t, rig.mailbox, "dispat-ledger-"), "the signed ledger stays")
		assert.NotEmpty(t, executionProtocolRefs(t, rig.mailbox, "dispat-task-"), "the signed task refs stay")
	case compilationFaultRefused:
		assert.Empty(t, rig.runs(), "no build ran")
		assert.False(t, remoteHoldsLock(t, rig.origin), "the refused run gave its lock back")
	case compilationFaultDrained:
		assert.Empty(t, rig.runs(), "no build ran")
		assert.False(t, remoteHoldsLock(t, rig.origin), "the run gave its lock back")
		drained, expired := false, map[string]bool{}
		for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
			if event.Kind == compilationFaultDrainingKind && event.Node == executionNode {
				drained = true
			}
			if event.Kind == compilationFaultNoClaimKind {
				expired[event.Package] = true
			}
		}
		assert.True(t, drained, "the node that cannot read the graph signed its own drain")
		for _, pkg := range executionWorkspacePackages {
			assert.True(t, expired[pkg], "%s expired unclaimed", pkg)
		}
	}
}
