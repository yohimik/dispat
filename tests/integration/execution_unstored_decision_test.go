package integration

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	// unstoredDecisionTaskListing is a listing of a task branch by the first
	// node: the replay check that opens a decision, the fence of a refusal,
	// the receipt lookup that judges a failed decision, and the reads of
	// finality.
	unstoredDecisionTaskListing = "*ls-remote --heads*refs/heads/dispat-task-*"
	// unstoredDecisionDroppedListings are the listings of a task branch the
	// sweep drops, one per release, after the graph push: the budget rig's
	// first node makes about 20 in a run without faults.
	unstoredDecisionDroppedListings = 20
	unstoredDecisionDroppedCode     = 128
	unstoredDecisionNodeSlots       = 3
	unstoredDecisionBuildWindow     = time.Second
	// unstoredDecisionLockCheck is the first node's check of its release
	// lock, made before each of its writes.
	unstoredDecisionLockCheck = "*ls-remote --tags*refs/tags/dispat-release-lock*"
	// unstoredDecisionPreparationCheck is the check of the lock after the
	// graph push that comes before the build's inputs are prepared: the
	// ledger then holds the run's initialization and execution start only.
	unstoredDecisionPreparationCheck = 2
	unstoredDecisionFatalBinding     = "fatal choreography input binding"
	unstoredDecisionStopText         = "has no durable receipt after persistence error"
	unstoredDecisionReleasedTag      = "core@0.1.0"
	// refusedDecisionMessage is the first node's warning when its store
	// refuses the decision on a node's claim the first time.
	refusedDecisionMessage = "the store refused the decision on a node's claim; " +
		"the node submits it again, and the run stops if the store still refuses it after the span"
	// unstoredDecisionFirstTag and unstoredDecisionSecondTag are the tags
	// of the first two packages the budget rig releases, and
	// unstoredDecisionReleaseTags all three.
	unstoredDecisionFirstTag  = "alpha@0.1.0"
	unstoredDecisionSecondTag = "beta@0.1.0"
	// unstoredDecisionAfterFirstTag arms the hold of the first listing of the
	// last package's task branch once the first package's tag is written.
	unstoredDecisionAfterFirstTag = "*tag*" + unstoredDecisionFirstTag + "*"
	// unstoredDecisionLastTask is the task of the last package the budget
	// rig builds: while the second package builds, its claims are refused
	// for the budget without a listing, so the first listing of its branch
	// after the first tag opens a decision on a claim, never a result. It
	// comes as the second build ends, while the first node publishes the
	// second package.
	unstoredDecisionLastTask = "gamma:1:"
	// unstoredDecisionSpanBuildWindow is how long each build of the span
	// rig takes: long enough that the first package is published and tagged
	// while the second still builds.
	unstoredDecisionSpanBuildWindow = 4 * time.Second
	// unstoredDecisionPublishedLine and unstoredDecisionPushLine mark, in
	// the first node's debug log, a package's publication and a push of
	// the run's branches: the push after the second package's publication
	// carries its local outcome, so the store refuses no write but the held
	// claim's decision once it is blocked.
	unstoredDecisionPublishedLine = `"message":"published"`
	unstoredDecisionPushLine      = `"args":["push","--atomic"`
)

// unstoredDecisionReleaseTags are the tags of the budget rig's packages.
var unstoredDecisionReleaseTags = []string{unstoredDecisionFirstTag, unstoredDecisionSecondTag, "gamma@0.1.0"}

// unstoredDecisionStoppedTags are the tags the stopped run leaves in its
// checkout only.
var unstoredDecisionStoppedTags = []string{unstoredDecisionFirstTag, unstoredDecisionSecondTag}

// unstoredDecisionOlderPathCauses are the errors with which a dropped
// listing may already end a release on main, through paths older than the
// judgment of a refused decision: the first node's own claim, the finality
// of a task, and a listing of the graph's own that leaves the graph's
// transaction pending. Which listing meets which path moves with the timing
// of a run, so a release that fails is judged by its cause, not by the
// listing's number.
var unstoredDecisionOlderPathCauses = []string{
	"first-local claim for task",
	"task finality could not be persisted",
	"unresolved task and capacity CAS blocks another transition",
}

// isUnstoredDecisionOlderPathEnd reports whether a failed release's output
// names one of the older paths that end it on main.
func isUnstoredDecisionOlderPathEnd(stdout string) bool {
	return slices.ContainsFunc(unstoredDecisionOlderPathCauses, func(cause string) bool {
		return strings.Contains(stdout, cause)
	})
}

// newUnstoredDecisionBudgetRig is three independent packages whose builds
// only the node runs, a run-wide build budget of one and a node with three
// slots, so the node's second and third claims are refused for capacity
// while the first build runs.
func newUnstoredDecisionBudgetRig(t *testing.T) (*executionRig, []*executionWorker) {
	t.Helper()
	pinned := map[string]*models.RunOnly{}
	for _, name := range executionPlacementPackages {
		pinned[name] = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
	}
	rig := newExecutionPlacementRig(t, executionPlacementPackages, executionTimedBuild(unstoredDecisionBuildWindow),
		func(cfg *models.File) { cfg.Concurrency = []int{1, 1} }, pinPackages(pinned))
	return rig, rig.startWorkers([]string{executionNode}, unstoredDecisionNodeSlots)
}

// TestExecutionDroppedTaskListingNeverEndsTheRunAsAnUnstoredDecision: one
// listing of a task branch by the first node fails, as a mailbox that drops
// one connection does, at each of the first listings after the graph push in
// turn, while the node's claims are refused for capacity. No store refuses
// anything, so the run never ends as a decision its store refused: the
// refusal whose fence could not be read is answered as unsettled, the node
// submits it again, and the release completes with all three tags unless the
// dropped listing ends it through a path that ends it on main already.
func TestExecutionDroppedTaskListingNeverEndsTheRunAsAnUnstoredDecision(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for listing := 1; listing <= unstoredDecisionDroppedListings; listing++ {
		t.Run(fmt.Sprintf("listing %d", listing), func(t *testing.T) {
			rig, workers := newUnstoredDecisionBudgetRig(t)
			dropped := harness.NewGitFault(t, harness.GitFault{Pattern: unstoredDecisionTaskListing,
				ArmAfter: objectWriterGraphPattern, Nth: listing, Code: unstoredDecisionDroppedCode})
			res := rig.repo.StartReleaseEnv(rig.env(dropped.Env()...), "release", "--return-endpoint", rig.returnURL,
				"--log-level", "debug").WaitFor(objectWriterRunWait)
			stopAll(t, workers)

			assert.NotContains(t, res.Stdout, objectWriterUnstoredDecisionMessage,
				"a dropped listing is not a store that refuses a decision\nstdout:\n%s", res.Stdout)
			assert.NotContains(t, res.Stdout, refusedDecisionMessage, "no store refused a decision")
			if res.Code != 0 && isUnstoredDecisionOlderPathEnd(res.Stdout) {
				t.Logf("listing %d ended the release through a path older than the judgment", listing)
				return
			}
			require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			assert.ElementsMatch(t, []string{"alpha@0.1.0", "beta@0.1.0", "gamma@0.1.0"}, rig.repo.TagList())
		})
	}
}

// TestExecutionUnstorablePreparationStopsTheRun: the first node's object
// store stops taking objects before the build's inputs are prepared. The
// node's claim of the build then meets a refused write before it can be
// accepted: the refusal of a claim whose task is not ready, or the stop that
// a failed input binding writes, as the order of the two nodes has it. The
// run ends as when the decision itself cannot be stored, where before the
// claim stayed unsettled poll after poll: the first node warns of the first
// refusal, stops at the node's first submission after the store has refused
// it for the span, logs the stop once with the task, the node and the store's reason, exits 1 with the
// claim's "no durable receipt" stop, runs no stage, publishes nothing and
// keeps its lock. The first node is a build whose span is
// harness.RefusedDecisionSpan.
func TestExecutionUnstorablePreparationStopsTheRun(t *testing.T) {
	rig := newObjectWriterWorkerRig(t)
	rig.repo.UseBinary(harness.BuildVariant(t, harness.RefusedDecisionSpanLDFlag))
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0)
	gitDir := filepath.Join(rig.repo.Root, ".git")
	gate := harness.NewGitFault(t, harness.GitFault{Pattern: unstoredDecisionLockCheck,
		ArmAfter: objectWriterGraphPattern, Nth: unstoredDecisionPreparationCheck, Hold: true})
	t.Cleanup(gate.Resume)
	run := rig.repo.StartReleaseEnv(rig.env(gate.Env()...), "release", "--return-endpoint", rig.returnURL,
		"--log-level", "debug")
	isHeld := assert.Eventually(t, gate.IsHeld, objectWriterHoldWait, objectWriterHoldPoll)
	stdout, _ := run.CapturedOutput()
	require.True(t, isHeld, "stdout:\n%s", stdout)
	require.NotContains(t, stdout, objectWriterPreparedMessage, "the store is blocked before the build is prepared")
	unblock := blockObjectStore(t, gitDir)
	gate.Resume()
	blocked := time.Now()
	res := run.WaitFor(objectWriterRunWait)
	t.Logf("the first node exited %s after its store was blocked", time.Since(blocked))
	stopAll(t, []*executionWorker{worker})
	unblock()

	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	var stops []harness.Event
	for _, event := range executionEvents(res) {
		if event.Str("message") == objectWriterUnstoredDecisionMessage {
			stops = append(stops, event)
		}
	}
	require.Len(t, stops, 1, "the stop is logged once\nstdout:\n%s", res.Stdout)
	assert.Equal(t, "error", stops[0].Str("level"))
	assert.Equal(t, objectWriterWorkerTask, stops[0].Str("task"))
	assert.Equal(t, executionNode, stops[0].Str("worker"))
	t.Logf("the refused write was the fatal binding's stop: %t",
		strings.Contains(stops[0].Str("error"), unstoredDecisionFatalBinding))
	assert.Regexp(t, objectWriterFailure, stops[0].Str("error"), "the store's reason")
	assert.Contains(t, res.Stdout, unstoredDecisionStopText)
	assertRefusedOnceBeforeTheStop(t, res, rig.repo.Root)
	assertWorkerClaimNeverAccepted(t, rig)
	assert.Empty(t, executionReleasedPackages(res), "nothing was published")
	assert.True(t, remoteHoldsLock(t, rig.origin), "the release keeps its lock for reconciliation")
	assertNoTemporaryObjects(t, gitDir)
}

// TestExecutionUnstorableWorkerClaimDecisionRecoversFromAFreshClone: the
// recovery the docs give after a run that stopped on a decision its store
// refused. With the store taking objects again, the node stopped and its
// folder under node-state removed, and the release lock deleted, a release
// from a fresh clone of the repository, on the same account as the first
// run and with the node serving again, completes and tags the version.
func TestExecutionUnstorableWorkerClaimDecisionRecoversFromAFreshClone(t *testing.T) {
	scenario := startObjectWriterWorkerClaim(t, harness.RefusedDecisionSpanLDFlag)
	rig := scenario.rig
	first := scenario.run.WaitFor(objectWriterRunWait)
	stopAll(t, []*executionWorker{scenario.worker})
	require.Equal(t, 1, first.Code, "stdout:\n%s\nstderr:\n%s", first.Stdout, first.Stderr)
	require.Contains(t, first.Stdout, objectWriterUnstoredDecisionMessage)
	scenario.unblock()
	if strings.TrimSpace(bareGit(t, rig.origin, "for-each-ref", "refs/heads/"+harness.DefaultBranch)) == "" {
		rig.repo.Git("push", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
	}

	removeNodeSlots(t, scenario.worker.stateDir, executionNode)
	rig.repo.Git("push", "origin", "--delete", lockTag)
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0, executionNodeHomeEnv(t, scenario.worker.stateDir)...)
	clone := harness.Clone(t, rig.origin)
	res := clone.CommandEnv(rig.env(), "release", "--return-endpoint", rig.returnURL)
	stopAll(t, []*executionWorker{worker})

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.Contains(t, clone.TagList(), unstoredDecisionReleasedTag)
	assert.Equal(t, 1, executionBuildCount(rig, "core"), "the build ran once, in the new run: %v", rig.runs())
	assert.False(t, remoteHoldsLock(t, rig.origin), "the new run released its lock")
}

// TestExecutionUnstorableWorkerClaimDecisionRecoveryPushesTheStoppedTags:
// step 4 of the documented recovery. A release that does not push its tags
// publishes its first two packages and tags them in its checkout; then its
// store stops taking objects at a claim of the last package, and the run
// stops on that claim, whose decision the store refuses for the span,
// keeping its lock. With the store taking objects again, the node's
// node-state folder removed, the stopped checkout's package tags pushed and
// the lock deleted, a release from a fresh clone releases only the package
// left and builds the first two no more.
func TestExecutionUnstorableWorkerClaimDecisionRecoveryPushesTheStoppedTags(t *testing.T) {
	skipDistributedModeOnWindows(t)
	rig, workers := newUnstoredDecisionSpanBudgetRig(t)
	gate := harness.NewGitFault(t, harness.GitFault{Pattern: objectWriterClaimLookup(unstoredDecisionLastTask),
		ArmAfter: unstoredDecisionAfterFirstTag, Nth: 1, Hold: true})
	t.Cleanup(gate.Resume)
	run := rig.repo.StartReleaseEnv(rig.env(gate.Env()...), "release", "--return-endpoint", rig.returnURL,
		"--log-level", "debug")
	isHeld := assert.Eventually(t, gate.IsHeld, objectWriterHoldWait, objectWriterHoldPoll)
	stdout, _ := run.CapturedOutput()
	require.True(t, isHeld, "stdout:\n%s", stdout)
	isQuiet := assert.Eventually(t, func() bool {
		out, _ := run.CapturedOutput()
		return isPushedAfterPublication(out, unstoredDecisionSecondTag)
	}, objectWriterHoldWait, objectWriterHoldPoll)
	stdout, _ = run.CapturedOutput()
	require.True(t, isQuiet, "stdout:\n%s", stdout)
	unblock := blockObjectStore(t, filepath.Join(rig.repo.Root, ".git"))
	gate.Resume()
	first := run.WaitFor(objectWriterRunWait)
	stopAll(t, workers)
	unblock()

	require.Equal(t, 1, first.Code, "stdout:\n%s\nstderr:\n%s", first.Stdout, first.Stderr)
	require.Contains(t, first.Stdout, objectWriterUnstoredDecisionMessage, "the run stopped on a refused decision")
	require.Equal(t, unstoredDecisionStoppedTags, packageTags(rig.repo.TagList()), "the first two packages were tagged")
	require.True(t, remoteHoldsLock(t, rig.origin), "the stopped run kept its lock")
	rig.repo.Git("push", "origin", "HEAD:refs/heads/"+harness.DefaultBranch)
	for _, tag := range unstoredDecisionStoppedTags {
		rig.repo.Git("push", "origin", "refs/tags/"+tag)
	}
	removeNodeSlots(t, workers[0].stateDir, executionNode)
	rig.repo.Git("push", "origin", "--delete", lockTag)
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox, func(settings *models.ExecutionConfig) {
		settings.Name = executionNode
		settings.Concurrency = models.Int(unstoredDecisionNodeSlots)
	}), 0, executionNodeHomeEnv(t, workers[0].stateDir)...)
	clone := harness.Clone(t, rig.origin)
	res := clone.CommandEnv(rig.env(), "release", "--return-endpoint", rig.returnURL)
	stopAll(t, []*executionWorker{worker})

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	assert.ElementsMatch(t, executionPlacementPackages[len(unstoredDecisionStoppedTags):], executionReleasedPackages(res),
		"only the package left is released")
	assert.ElementsMatch(t, unstoredDecisionReleaseTags, packageTags(clone.TagList()))
	for _, name := range executionPlacementPackages[:len(unstoredDecisionStoppedTags)] {
		assert.Equal(t, 1, executionBuildCount(rig, name), "%s was built once: %v", name, rig.runs())
	}
}

// isPushedAfterPublication reports whether a debug log shows a push of the
// run's branches after the publication of the package tagged tag.
func isPushedAfterPublication(log, tag string) bool {
	lines := strings.Split(log, "\n")
	published := slices.IndexFunc(lines, func(line string) bool {
		return strings.Contains(line, unstoredDecisionPublishedLine) && strings.Contains(line, `"tag":"`+tag+`"`)
	})
	if published < 0 {
		return false
	}
	return slices.ContainsFunc(lines[published+1:], func(line string) bool {
		return strings.Contains(line, unstoredDecisionPushLine)
	})
}

// newUnstoredDecisionSpanBudgetRig is newUnstoredDecisionBudgetRig on a
// build whose span is harness.RefusedDecisionSpan, whose first node does not
// push its tags.
func newUnstoredDecisionSpanBudgetRig(t *testing.T) (*executionRig, []*executionWorker) {
	t.Helper()
	pinned := map[string]*models.RunOnly{}
	for _, name := range executionPlacementPackages {
		pinned[name] = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
	}
	rig := newExecutionPlacementRig(t, executionPlacementPackages, executionTimedBuild(unstoredDecisionSpanBuildWindow),
		func(cfg *models.File) { cfg.Concurrency = []int{1, 1} }, pinPackages(pinned))
	rig.repo.UseBinary(harness.BuildVariant(t, harness.RefusedDecisionSpanLDFlag))
	return rig, rig.startWorkers([]string{executionNode}, unstoredDecisionNodeSlots)
}

// packageTags are the package version tags among tags.
func packageTags(tags []string) []string {
	var versions []string
	for _, tag := range tags {
		if strings.Contains(tag, "@") {
			versions = append(versions, tag)
		}
	}
	return versions
}
