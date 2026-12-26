package integration

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	decisionBoundStopMessage   = "no decision on a task could be stored within execution.timeouts.decision; the run stops"
	decisionBoundOpenedMessage = "a decision on a task could not be stored; " +
		"the run stops if none is stored within execution.timeouts.decision"
	decisionBoundRunEndedMessage = "a proposal was not decided because the run has ended"
	decisionBoundErrorPrefix     = "execution: no decision on task"
	decisionBoundSealRetained    = "active claim must settle before run seal"
	// decisionBoundShort is the bound, in seconds, of the scenarios that
	// reach it inside the node's 30-second report window.
	decisionBoundShort = 5
	// decisionBoundBeyondReport is above the node's 30-second report window
	// for a result without outputs, so the node gives up first.
	decisionBoundBeyondReport = 40
	// decisionBoundOutage is a bound that a short outage stays well inside.
	decisionBoundOutage = 10
	// decisionBoundOutageListings is how many listings of the task branch
	// fail in a row, about one poll each.
	decisionBoundOutageListings = 3
	// decisionBoundTaskSeconds keeps the task deadline far beyond every
	// bound, so the bound and not the deadline ends a run.
	decisionBoundTaskSeconds = 300
	// decisionBoundCloseSlack is how long after the bound the release may
	// take to exit: the stop and the close. It is shorter than
	// objectWriterCancelSeconds, so a bound read from the cancel timeout
	// fails.
	decisionBoundCloseSlack = 10 * time.Second
	decisionBoundRunWait    = 240 * time.Second
	decisionBoundBuild      = 25 * time.Second
	decisionBoundSlots      = 3
	decisionBoundFaultTask  = "beta:1:"
	decisionBoundResultCode = "E229"
	decisionBoundOneRun     = 1
)

// decisionBoundModes are the three distribution modes.
var decisionBoundModes = []string{executionCompilationModeName, executionInterpretationModeName,
	hybridDistributionModeName}

// newDecisionBoundRig is the one-package rig whose build only the node runs,
// with execution.timeouts.decision set to bound seconds.
func newDecisionBoundRig(t *testing.T, bound int, build string) *executionRig {
	t.Helper()
	return newExecutionRig(t, func(cfg *models.File) {
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
		cfg.Scripts["build"] = models.Script{build}
		cfg.Execution.Timeouts.Task = decisionBoundTaskSeconds
		cfg.Execution.Timeouts.Cancel = objectWriterCancelSeconds
		cfg.Execution.Timeouts.Decision = bound
	})
}

// failedListings fails every listing of task's branch from the graph's push
// on, or the first through of them when through is positive.
func failedListings(t *testing.T, task string, through int) *harness.GitFault {
	t.Helper()
	return harness.NewGitFault(t, harness.GitFault{Pattern: objectWriterClaimLookup(task),
		ArmAfter: objectWriterGraphPattern, Nth: 1, Onward: true, Through: through, Code: unstoredDecisionDroppedCode})
}

// releaseWithFaults runs the release in mode with the faults' environment and
// waits for it.
func releaseWithFaults(rig *executionRig, mode string, faults ...string) harness.RunResult {
	args := append(append([]string{"release"}, executionModeArgs(mode)...),
		"--return-endpoint", rig.returnURL, "--log-level", "debug")
	return rig.repo.StartReleaseEnv(rig.env(faults...), args...).WaitFor(decisionBoundRunWait)
}

// assertDecisionBoundStop: the release exited 1 with the bound's stop logged
// once at error, naming task, the node, the store, the time waited and the
// last cause, after a warning when the wait opened, and published nothing.
func assertDecisionBoundStop(t *testing.T, res harness.RunResult, task string) {
	t.Helper()
	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	var stops, opened []harness.Event
	for _, event := range executionEvents(res) {
		switch event.Str("message") {
		case decisionBoundStopMessage:
			stops = append(stops, event)
		case decisionBoundOpenedMessage:
			opened = append(opened, event)
		}
	}
	require.Len(t, stops, 1, "the stop is logged once\nstdout:\n%s", res.Stdout)
	assert.Equal(t, "error", stops[0].Str("level"))
	assert.Equal(t, task, stops[0].Str("task"))
	assert.Equal(t, executionNode, stops[0].Str("worker"))
	assert.NotEmpty(t, stops[0].Str("store"))
	assert.Contains(t, stops[0], "waited", "the time waited")
	assert.NotEmpty(t, stops[0].Str("error"), "the last cause")
	require.NotEmpty(t, opened, "the wait's opening is logged")
	assert.Contains(t, res.Stdout+res.Stderr, decisionBoundErrorPrefix)
	assert.NotContains(t, res.Stdout, objectWriterUnstoredDecisionMessage, "one stop, one error")
	assert.Empty(t, executionReleasedPackages(res), "nothing was published")
}

// TestExecutionUnstorableDecisionEndsTheRunAtTheBound: every listing of the
// build's task branch fails, so the first node can never decide the node's
// claim, and no store refuses a write. In each mode the claim stays
// undecided until execution.timeouts.decision has passed since the first
// failure, and the run then ends at once: exit 1, no command started, no
// acceptance in the ledger. No other claim is open and the store takes the
// seal, so the run is sealed and its lock given back.
func TestExecutionUnstorableDecisionEndsTheRunAtTheBound(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range decisionBoundModes {
		t.Run(mode, func(t *testing.T) {
			rig := newDecisionBoundRig(t, decisionBoundShort, executionRecordingScript)
			worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0)
			listings := failedListings(t, objectWriterWorkerTask, 0)

			began := time.Now()
			res := releaseWithFaults(rig, mode, listings.Env()...)
			elapsed := time.Since(began)
			t.Logf("%s: the release exited %d after %s", mode, res.Code, elapsed)
			stopAll(t, []*executionWorker{worker})

			assertDecisionBoundStop(t, res, objectWriterWorkerTask)
			assert.GreaterOrEqual(t, elapsed, decisionBoundShort*time.Second, "the run waited for the bound")
			assert.Less(t, elapsed, decisionBoundShort*time.Second+decisionBoundCloseSlack,
				"the run ended at the bound")
			assert.Zero(t, executionBuildCount(rig, "core"), "no command started: %v", rig.runs())
			assertWorkerClaimNeverAccepted(t, rig)
			assert.False(t, remoteHoldsLock(t, rig.origin), "the sealed run gave its lock back")
		})
	}
}

// TestExecutionUnsettledResultEndsTheRunAfterTheNodeGivesUp: the first
// node's object store stops taking objects while the node's build runs, so
// its Result cannot be stored. The bound is above the node's 30-second report
// window: the node gives up first (E229) and submits nothing more, and the
// first node still ends the run at the bound, on its own clock, long before
// the task's deadline. The blocked store cannot seal the run, so the lock is
// kept.
func TestExecutionUnsettledResultEndsTheRunAfterTheNodeGivesUp(t *testing.T) {
	skipDistributedModeOnWindows(t)
	rig := newDecisionBoundRig(t, decisionBoundBeyondReport, undecidedDecisionResultBuildScript)
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0)
	run := rig.repo.StartReleaseEnv(rig.env(), append(append([]string{"release"},
		executionModeArgs(executionCompilationModeName)...), "--return-endpoint", rig.returnURL,
		"--log-level", "debug")...)
	isStarted := assert.Eventually(t, func() bool {
		stdout, _ := worker.proc.CapturedOutput()
		return strings.Contains(stdout, undecidedDecisionStageStartedMessage)
	}, objectWriterHoldWait, objectWriterHoldPoll)
	require.True(t, isStarted, "the node's build started")
	unblock := blockObjectStore(t, filepath.Join(rig.repo.Root, ".git"))
	blocked := time.Now()
	res := run.WaitFor(decisionBoundRunWait)
	elapsed := time.Since(blocked)
	t.Logf("the release exited %d %s after the store was blocked", res.Code, elapsed)
	replies := stopAll(t, []*executionWorker{worker})
	unblock()

	assertDecisionBoundStop(t, res, objectWriterWorkerTask)
	assert.Contains(t, replies[0].Stdout+replies[0].Stderr, decisionBoundResultCode, "the node gave up first")
	assert.GreaterOrEqual(t, elapsed, decisionBoundBeyondReport*time.Second-decisionBoundCloseSlack/2,
		"the run waited for the bound")
	assert.Less(t, elapsed, decisionBoundBeyondReport*time.Second+decisionBoundCloseSlack,
		"the bound, not the task's deadline, ended the run")
	assert.Equal(t, decisionBoundOneRun, executionBuildCount(rig, "core"), "the build ran once: %v", rig.runs())
	assert.True(t, remoteHoldsLock(t, rig.origin), "a store that cannot seal the run keeps the lock")
}

// TestExecutionDecisionBoundWithAnotherClaimRunning: three packages build on
// one node, and only the listings of beta's task branch fail. At the bound
// the run stops while alpha's and gamma's accepted claims are still running:
// it cannot be sealed, so it keeps its lock and its run identity (W244). The
// recovery the documentation gives then releases again from a fresh clone:
// the node stopped and its node-state folder removed once the builds ended,
// the lock deleted, the node started again.
func TestExecutionDecisionBoundWithAnotherClaimRunning(t *testing.T) {
	skipDistributedModeOnWindows(t)
	pinned := map[string]*models.RunOnly{}
	for _, name := range executionPlacementPackages {
		pinned[name] = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
	}
	rig := newExecutionPlacementRig(t, executionPlacementPackages, executionTimedBuild(decisionBoundBuild),
		func(cfg *models.File) {
			cfg.Execution.Timeouts.Decision = decisionBoundShort
			cfg.Execution.Timeouts.Task = decisionBoundTaskSeconds
			cfg.Execution.Timeouts.Cancel = objectWriterCancelSeconds
		}, pinPackages(pinned))
	workers := rig.startWorkers([]string{executionNode}, decisionBoundSlots)
	listings := failedListings(t, decisionBoundFaultTask, 0)

	began := time.Now()
	res := releaseWithFaults(rig, executionCompilationModeName, listings.Env()...)
	t.Logf("the release exited %d after %s", res.Code, time.Since(began))

	assertDecisionBoundStop(t, res, decisionBoundFaultTask)
	assert.Less(t, time.Since(began), decisionBoundBuild, "the stop did not wait for the running builds")
	assert.Contains(t, res.Stdout+res.Stderr, decisionBoundSealRetained)
	require.True(t, remoteHoldsLock(t, rig.origin), "a run with an accepted claim open keeps its lock")

	// The documented recovery.
	stopAll(t, workers)
	time.Sleep(time.Until(began.Add(decisionBoundBuild + decisionBoundCloseSlack/2)))
	removeNodeSlots(t, workers[0].stateDir, executionNode)
	rig.repo.Git("push", "origin", "--delete", lockTag)
	if strings.TrimSpace(bareGit(t, rig.origin, "for-each-ref", "refs/heads/"+harness.DefaultBranch)) == "" {
		rig.repo.Git("push", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
	}
	restarted := workers[0].restart(t, rig.repo, 0, executionBuildLogEnv+"="+rig.builds)
	clone := harness.Clone(t, rig.origin)
	again := clone.CommandEnv(rig.env(), "release", "--return-endpoint", rig.returnURL)
	stopAll(t, []*executionWorker{restarted})

	require.Equal(t, 0, again.Code, "stdout:\n%s\nstderr:\n%s", again.Stdout, again.Stderr)
	for _, name := range executionPlacementPackages {
		assert.Contains(t, clone.TagList(), name+"@0.1.0")
	}
	assert.False(t, remoteHoldsLock(t, rig.origin), "the new run released its lock")
}

// TestExecutionReleaseAgainAfterASealedDecisionStop: after the bound's stop
// sealed the run and gave its lock back, the node still serves the stopped
// run. Stopped and started again, as the documentation says, it serves the
// next release from the same checkout, which completes.
func TestExecutionReleaseAgainAfterASealedDecisionStop(t *testing.T) {
	skipDistributedModeOnWindows(t)
	rig := newDecisionBoundRig(t, decisionBoundShort, executionRecordingScript)
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0)
	listings := failedListings(t, objectWriterWorkerTask, 0)
	res := releaseWithFaults(rig, executionCompilationModeName, listings.Env()...)
	assertDecisionBoundStop(t, res, objectWriterWorkerTask)
	require.False(t, remoteHoldsLock(t, rig.origin), "the sealed run gave its lock back")

	stopAll(t, []*executionWorker{worker})
	restarted := worker.restart(t, rig.repo, 0, executionBuildLogEnv+"="+rig.builds)
	again := releaseWithFaults(rig, executionCompilationModeName)
	stopAll(t, []*executionWorker{restarted})

	require.Equal(t, 0, again.Code, "stdout:\n%s\nstderr:\n%s", again.Stdout, again.Stderr)
	assert.Contains(t, rig.repo.TagList(), unstoredDecisionReleasedTag)
	assert.Equal(t, decisionBoundOneRun, executionBuildCount(rig, "core"), "the build ran once: %v", rig.runs())
	assert.False(t, remoteHoldsLock(t, rig.origin))
}

// TestExecutionShortStoreOutageDoesNotEndTheRun: in each mode the listings
// of the build's task branch fail a few times in a row, a few seconds in
// all, well inside the bound: the claim is decided once they answer, no stop
// is logged, and the release completes with the build run once.
func TestExecutionShortStoreOutageDoesNotEndTheRun(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range decisionBoundModes {
		t.Run(mode, func(t *testing.T) {
			rig := newDecisionBoundRig(t, decisionBoundOutage, executionRecordingScript)
			worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0)
			listings := failedListings(t, objectWriterWorkerTask, decisionBoundOutageListings)

			res := releaseWithFaults(rig, mode, listings.Env()...)
			stopAll(t, []*executionWorker{worker})

			require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			assert.Positive(t, listings.Matches(), "the listings failed")
			assert.Contains(t, res.Stdout, decisionBoundOpenedMessage, "the outage opened a wait")
			assert.NotContains(t, res.Stdout, decisionBoundStopMessage)
			assert.NotContains(t, res.Stdout, decisionBoundRunEndedMessage)
			assert.Contains(t, rig.repo.TagList(), unstoredDecisionReleasedTag)
			assert.Equal(t, decisionBoundOneRun, executionBuildCount(rig, "core"), "the build ran once: %v", rig.runs())
		})
	}
}

const (
	undecidedDecisionStageStartedMessage = "stage started"
	undecidedDecisionResultBuildScript   = executionRecordingScript + " && sleep 2"
)
