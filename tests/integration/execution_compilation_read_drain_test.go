// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// A compilation node admitted to a run that it can never read: the signed
// task graph, or the signed ledger the graph is verified against and whose
// root holds the roster. Such a node can never claim a task of the run, yet
// the run counts it as eligible, so it must leave with a signed drain; one
// failed read on a healthy run must cost a retry and nothing else.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	// readDrainAdmissionSeconds bounds how long tasks wait for an admitted
	// node that can never claim them.
	readDrainAdmissionSeconds = 8
	readDrainTaskSeconds      = 8
	readDrainCancelSeconds    = 5
	// compilationFaultLedgerDrainBound is how long a run whose only node can
	// never read the run may take: the node drains after three polls, at most
	// five seconds apart, well inside the admission deadline; every task
	// fails unclaimed at that deadline, and the run closes. A run still going
	// after it waits on a node that can never claim.
	compilationFaultLedgerDrainBound = 45 * time.Second
	readDrainDrainingKind            = "member-draining"
	readDrainNoClaimKind             = "no-claim-expired"
	readDrainNoClaimMessage          = "no eligible node claimed the task before its admission deadline"
	readDrainRetryMessage            = "an admitted node could not read the run's signed graph or ledger; the next poll reads it again"
	readDrainDrainedMessage          = "the admitted node drained after repeated failure to read the run's signed graph or ledger"
	readDrainLedgerFetchPattern      = "*fetch*refs/heads/dispat-ledger-*"
	readDrainLedgerListPattern       = "*ls-remote*refs/heads/dispat-ledger-*"
	readDrainSlotListPattern         = "*ls-remote*refs/heads/dispat-slot-*"
	readDrainSlotFetchPattern        = "*fetch*refs/heads/dispat-slot-*"
	readDrainTaskListPattern         = "*ls-remote*refs/heads/dispat-task-*"
	readDrainTaskFetchPattern        = "*fetch*refs/heads/dispat-task-*"
)

// newReadDrainRig is the four-package workspace with every build pinned to
// worker nodes, short bounds on a lost Result and on admission, and the given
// number of configured workers.
func newReadDrainRig(t *testing.T, workers int) *executionRig {
	t.Helper()
	return newExecutionWorkspace(t, recordingBuild, func(cfg *models.File) {
		cfg.Execution.Workers = cfg.Execution.Workers[:workers]
		cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyBoth}
		cfg.Execution.Timeouts.Task = readDrainTaskSeconds
		cfg.Execution.Timeouts.Cancel = readDrainCancelSeconds
		cfg.Execution.Timeouts.Admission = readDrainAdmissionSeconds
	})
}

// startReadDrainWorker starts one node of the rig, named name, with the
// given environment.
func startReadDrainWorker(rig *executionRig, name string, env ...string) *executionWorker {
	return rig.startWorker(executionWorkerConfig(rig.mailbox, func(settings *models.ExecutionConfig) {
		settings.Name = name
		settings.Concurrency = models.Int(4)
	}), 0, env...)
}

// readDrainRequireDrained checks a run whose only node could never read it:
// the node signed its own drain and said why, every task failed unclaimed at
// the admission deadline with the first node's usual line, nothing was built
// or published, and the lock was given back.
func readDrainRequireDrained(t *testing.T, rig *executionRig, res harness.RunResult, node harness.RunResult) {
	t.Helper()
	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Empty(t, rig.runs(), "no build ran")
	assert.Empty(t, executionReleasedPackages(res), "nothing was published")
	assert.False(t, remoteHoldsLock(t, rig.origin), "the run gave its lock back")
	drained, expired := false, map[string]bool{}
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		if event.Kind == readDrainDrainingKind && event.Node == executionNode {
			drained = true
		}
		if event.Kind == readDrainNoClaimKind {
			expired[event.Package] = true
		}
	}
	assert.True(t, drained, "the node that cannot read the run signed its own drain")
	for _, pkg := range executionWorkspacePackages {
		assert.True(t, expired[pkg], "%s expired unclaimed", pkg)
	}
	assert.True(t, readDrainLogged(executionEvents(res), readDrainNoClaimMessage, "error"),
		"the first node says why each task failed\nstdout:\n%s", res.Stdout)
	nodeEvents := executionEvents(node)
	assert.True(t, readDrainLogged(nodeEvents, readDrainRetryMessage, "warn"),
		"the node warns on a failed read\nstdout:\n%s", node.Stdout)
	assert.True(t, readDrainLogged(nodeEvents, readDrainDrainedMessage, "error"),
		"the node says it drained\nstdout:\n%s", node.Stdout)
}

func readDrainLogged(events []harness.Event, message, level string) bool {
	for _, event := range events {
		if event["message"] == message && event["level"] == level {
			return true
		}
	}
	return false
}

// TestExecutionCompilationNodeThatCannotReadTheLedgerDrains: a node that can
// never fetch the run's signed ledger can never claim a task of it, exactly
// as a node that can never fetch the signed graph. Like that node it drains
// itself, every task fails with a signed no-claim decision at the admission
// deadline, the release exits 1 with nothing built or published, and the
// lock is given back, instead of the run waiting for the node with no end.
func TestExecutionCompilationNodeThatCannotReadTheLedgerDrains(t *testing.T) {
	skipDistributedModeOnWindows(t)
	rig := newReadDrainRig(t, 1)
	fault := harness.NewGitFault(t, harness.GitFault{Pattern: readDrainLedgerFetchPattern, Nth: 1, Onward: true})
	worker := startReadDrainWorker(rig, executionNode, fault.Env()...)

	res := rig.repo.StartReleaseEnv(rig.env(), "release", "--return-endpoint", rig.returnURL).
		WaitFor(compilationFaultLedgerDrainBound)
	nodes := stopAll(t, []*executionWorker{worker})

	require.Positive(t, fault.Matches(), "the fault reached the call it names")
	readDrainRequireDrained(t, rig, res, nodes[0])
}

// TestExecutionCompilationNodeThatCannotReadTheRunDrains: the other reads a
// node needs before it can claim, each failed for good on the only node,
// end the run the same way.
func TestExecutionCompilationNodeThatCannotReadTheRunDrains(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for name, fault := range map[string]harness.GitFault{
		"the ledger head can never be listed": {Pattern: readDrainLedgerListPattern, Nth: 1, Onward: true},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newReadDrainRig(t, 1)
			faulted := harness.NewGitFault(t, fault)
			worker := startReadDrainWorker(rig, executionNode, faulted.Env()...)

			res := rig.repo.StartReleaseEnv(rig.env(), "release", "--return-endpoint", rig.returnURL).
				WaitFor(compilationFaultLedgerDrainBound)
			nodes := stopAll(t, []*executionWorker{worker})

			require.Positive(t, faulted.Matches(), "the fault reached the call it names")
			readDrainRequireDrained(t, rig, res, nodes[0])
		})
	}
}

// TestExecutionCompilationNodeThatCannotReadTheLedgerLeavesTheRunToOthers:
// with a second node that reads the run, the node that cannot read it
// drains and the other builds every package: the release completes.
func TestExecutionCompilationNodeThatCannotReadTheLedgerLeavesTheRunToOthers(t *testing.T) {
	skipDistributedModeOnWindows(t)
	rig := newReadDrainRig(t, 2)
	fault := harness.NewGitFault(t, harness.GitFault{Pattern: readDrainLedgerFetchPattern, Nth: 1, Onward: true})
	blind := startReadDrainWorker(rig, executionNode, fault.Env()...)
	reader := startReadDrainWorker(rig, executionSecondNode)

	res := rig.repo.StartReleaseEnv(rig.env(), "release", "--return-endpoint", rig.returnURL).
		WaitFor(compilationFaultLedgerDrainBound)
	stopAll(t, []*executionWorker{blind, reader})

	require.Positive(t, fault.Matches(), "the fault reached the call it names")
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.ElementsMatch(t, executionWorkspacePackages, executionReleasedPackages(res), "every package was published")
	for pkg, node := range rig.nodesByPackage() {
		assert.Equal(t, executionSecondNode, node, "%s was built by the node that reads the run", pkg)
	}
	for _, pkg := range executionWorkspacePackages {
		assert.Equal(t, 1, executionBuildCount(rig, pkg), "%s was built exactly once: %v", pkg, rig.runs())
	}
	drained := false
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		drained = drained || event.Kind == readDrainDrainingKind && event.Node == executionNode
	}
	assert.True(t, drained, "the node that cannot read the run signed its own drain")
}

// TestExecutionCompilationOneFailedRunReadDrainsNoNode: one failed read of
// what a node needs to follow a run (its slot notice, the signed graph and
// ledger, the task roots, a claimed task), at each of its first matches, is
// read again; two failed graph reads in a row are too. The node never drains
// and the release completes with every package built once.
func TestExecutionCompilationOneFailedRunReadDrainsNoNode(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for name, fault := range map[string]harness.GitFault{
		"the first slot listing fails":           {Pattern: readDrainSlotListPattern, Nth: 1},
		"the second slot listing fails":          {Pattern: readDrainSlotListPattern, Nth: 2},
		"the third slot listing fails":           {Pattern: readDrainSlotListPattern, Nth: 3},
		"the slot fetch fails":                   {Pattern: readDrainSlotFetchPattern, Nth: 1},
		"the graph and ledger listing fails":     {Pattern: readDrainLedgerListPattern, Nth: 1},
		"the graph and ledger fetch fails":       {Pattern: readDrainLedgerFetchPattern, Nth: 1},
		"the graph and ledger fetch fails twice": {Pattern: readDrainLedgerFetchPattern, Nth: 1, Onward: true, Through: 2},
		"the task root listing fails":            {Pattern: readDrainTaskListPattern, Nth: 1},
		"the first claimed task listing fails":   {Pattern: readDrainTaskListPattern, Nth: 2},
		"the second claimed task listing fails":  {Pattern: readDrainTaskListPattern, Nth: 3},
		"the task root fetch fails":              {Pattern: readDrainTaskFetchPattern, Nth: 1},
		"the first claimed task fetch fails":     {Pattern: readDrainTaskFetchPattern, Nth: 2},
		"the second claimed task fetch fails":    {Pattern: readDrainTaskFetchPattern, Nth: 3},
	} {
		t.Run(name, func(t *testing.T) {
			rig := newReadDrainRig(t, 1)
			faulted := harness.NewGitFault(t, fault)
			worker := startReadDrainWorker(rig, executionNode, faulted.Env()...)

			res := rig.repo.StartReleaseEnv(rig.env(), "release", "--return-endpoint", rig.returnURL).
				WaitFor(compilationFaultLedgerDrainBound)
			stopAll(t, []*executionWorker{worker})

			require.GreaterOrEqual(t, faulted.Matches(), max(fault.Nth, fault.Through), "the fault failed every call it names")
			require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			assert.ElementsMatch(t, executionWorkspacePackages, executionReleasedPackages(res), "every package was published")
			for _, pkg := range executionWorkspacePackages {
				assert.Equal(t, 1, executionBuildCount(rig, pkg), "%s was built exactly once: %v", pkg, rig.runs())
			}
			for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
				assert.NotEqual(t, readDrainDrainingKind, event.Kind, "no node drained")
			}
		})
	}
}
