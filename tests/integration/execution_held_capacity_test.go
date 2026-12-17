// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, distributed execution: a node killed while it held a task keeps
// that slot after it restarts, names the run that holds it each time it
// cannot take ready work, and gets the slot back by the documented recovery.

import (
	"fmt"
	"os"
	"path/filepath"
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
	heldCapacityStartWarning    = "unsettled node slots retain capacity until signed Git finality is readable"
	heldCapacityClaimWarning    = "claim not proposed: recovered node capacity is still held by an unsettled task of an earlier run"
	heldCapacityRunField        = "heldRun"
	heldCapacityTaskField       = "heldTask"
	heldCapacityMailboxField    = "heldRunMailbox"
	heldCapacityVerifyField     = "verify"
	heldCapacityTask            = "core:1:"
	heldCapacityNodeStateDir    = "node-state"
	heldCapacitySlotsFile       = "slots.json"
	heldCapacityTaskSeconds     = 4
	heldCapacityCancelSeconds   = 2
	heldCapacityWarningWait     = 60 * time.Second
	heldCapacityWarningPoll     = 100 * time.Millisecond
	heldCapacityWorkerIdle      = 120
	heldCapacityLongBuildSuffix = " && sleep 600"
	heldCapacityOtherMember     = "the run admitted this node as another member, so this node takes no task of it"
	heldCapacityUnserved        = "the mailbox could not be served"
	heldCapacityReleaseWait     = 60 * time.Second
	// heldCapacityAdmissionSeconds is the waiting release's admission
	// deadline: short, so a build no node can take fails soon.
	heldCapacityAdmissionSeconds = 3
	heldCapacityNoClaimKind      = "no-claim-expired"
	heldCapacityDrainKind        = "member-draining"
	// heldCapacityUnsentVerify is the advice of the warning a recovered node
	// logs when it cannot reach the first node of a run that admitted it as
	// another member.
	heldCapacityUnsentVerify = "the node's state folder, capacity or platform changed since the run admitted it, " +
		"as after its node-state folder was removed; this node could not leave the run as that member, so the run " +
		"waits for it until it is interrupted"
	heldCapacityLaterLabel = "late"
)

// heldCapacityRig is one single-package release whose build runs on the
// worker; a long build is the task the killed node is left holding.
func heldCapacityRig(t *testing.T, isLongBuild bool) *executionRig {
	t.Helper()
	return newExecutionRig(t, func(cfg *models.File) {
		script := executionRecordingScript
		if isLongBuild {
			script += heldCapacityLongBuildSuffix
		}
		cfg.Scripts["build"] = models.Script{script}
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
		cfg.Execution.Timeouts = &models.ExecutionTimeoutsConfig{Preflight: 30,
			Task: heldCapacityTaskSeconds, Cancel: heldCapacityCancelSeconds}
	})
}

// startWorkerOver starts a node that serves mailbox with the state folder,
// and so the node-slot journal, an earlier process of the same node left.
func startWorkerOver(t *testing.T, rig *executionRig, state string) *executionWorker {
	t.Helper()
	root := writeNodeConfig(t, executionWorkerConfig(rig.mailbox))
	env := append([]string{executionSecretEnv + "=" + executionSecret,
		executionBuildLogEnv + "=" + rig.builds}, executionNodeHomeEnv(t, state)...)
	proc := rig.repo.StartCommandEnv(env, "choreographer", "--root", root, "--state-dir", state,
		"--idle-timeout", fmt.Sprint(resolveWorkerIdleBackstop(heldCapacityWorkerIdle)))
	return &executionWorker{t: t, proc: proc, stateDir: state, root: root}
}

// heldCapacityKill runs rig's release and kills its node while the node's
// build command runs, and answers the release's run id.
func heldCapacityKill(t *testing.T, rig *executionRig, worker *executionWorker) string {
	t.Helper()
	started := rig.repo.StartReleaseEnv(rig.env(), "release", "--return-endpoint", rig.returnURL)
	executionAwaitProbe(t, rig, executionNode)
	worker.proc.Signal(syscall.SIGKILL)
	res := started.Wait()
	require.Equal(t, 1, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	fixed, isFixed := executionLine(res, "plan fixed")
	require.True(t, isFixed, "stdout:\n%s", res.Stdout)
	_ = worker.proc.Wait()
	return fixed.Str("run")
}

// heldCapacityWarningLine waits for the node to log that held capacity kept
// it from proposing ready work, and returns that line. When it never does,
// the node's and the waiting release's output so far say why.
func heldCapacityWarningLine(t *testing.T, worker *executionWorker, waiting *harness.Proc) harness.Event {
	t.Helper()
	var line harness.Event
	isNamed := assert.Eventually(t, func() bool {
		stdout, stderr := worker.proc.CapturedOutput()
		for _, event := range executionEvents(harness.RunResult{Stdout: stdout, Stderr: stderr}) {
			if event.Str("message") == heldCapacityClaimWarning {
				line = event
				return true
			}
		}
		return false
	}, heldCapacityWarningWait, heldCapacityWarningPoll, "the restarted node never named its held capacity")
	if !isNamed {
		nodeOut, nodeErr := worker.proc.CapturedOutput()
		releaseOut, releaseErr := waiting.CapturedOutput()
		require.FailNow(t, "the restarted node never named its held capacity", "node:\n%s\n%s\nrelease:\n%s\n%s",
			nodeOut, nodeErr, releaseOut, releaseErr)
	}
	return line
}

// removeNodeSlots removes the folder whose slots.json names the node, as the
// guide's second recovery does for a held run whose mailbox is gone.
func removeNodeSlots(t *testing.T, state, node string) {
	t.Helper()
	journals, err := filepath.Glob(filepath.Join(state, "home", "config", "dispat", heldCapacityNodeStateDir,
		"*", heldCapacitySlotsFile))
	require.NoError(t, err)
	removed := 0
	for _, journal := range journals {
		content, err := os.ReadFile(journal)
		require.NoError(t, err)
		if strings.Contains(string(content), `"node":"`+node+`"`) {
			require.NoError(t, os.RemoveAll(filepath.Dir(journal)))
			removed++
		}
	}
	require.Equal(t, 1, removed, "one slot folder names %s: %v", node, journals)
}

// TestExecutionKilledNodeNamesHeldCapacityUntilItsSlotFolderIsRemoved: a
// node killed during its build keeps that slot charged after it restarts. With
// the held run's coordination repository gone nothing can settle the task, so
// each pass that finds ready work it cannot take names the held run, task and
// mailbox, and the run waiting for it gets no claim. Removing the node's slot
// folder, as the distributed execution guide's recovery says, frees the node
// for the next release.
func TestExecutionKilledNodeNamesHeldCapacityUntilItsSlotFolderIsRemoved(t *testing.T) {
	skipDistributedModeOnWindows(t)
	held := heldCapacityRig(t, true)
	first := held.startWorker(executionWorkerConfig(held.mailbox), heldCapacityWorkerIdle)
	heldRun := heldCapacityKill(t, held, first)
	require.NoError(t, os.RemoveAll(held.mailbox), "the held run's coordination repository is gone")

	blocked := heldCapacityRig(t, false)
	restarted := startWorkerOver(t, blocked, first.stateDir)
	waiting := blocked.repo.StartReleaseEnv(blocked.env(), "release", "--return-endpoint", blocked.returnURL)
	warning := heldCapacityWarningLine(t, restarted, waiting)
	waiting.Signal(syscall.SIGINT)
	interrupted := waiting.Wait()
	served := stopAll(t, []*executionWorker{restarted})[0]

	require.Contains(t, served.Stdout+served.Stderr, heldCapacityStartWarning)
	require.Equal(t, heldRun, warning.Str(heldCapacityRunField))
	require.Equal(t, heldCapacityTask, warning.Str(heldCapacityTaskField))
	require.Equal(t, "file://"+held.mailbox, warning.Str(heldCapacityMailboxField))
	require.NotEmpty(t, warning.Str(heldCapacityVerifyField))
	require.NotZero(t, interrupted.Code, "stdout:\n%s", interrupted.Stdout)
	require.Zero(t, executionBuildCount(blocked, "core"), "the held slot took no new work: %v", blocked.runs())

	removeNodeSlots(t, first.stateDir, executionNode)
	freed := heldCapacityRig(t, false)
	recovered := startWorkerOver(t, freed, first.stateDir)
	res := freed.release()
	after := stopAll(t, []*executionWorker{recovered})[0]

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s\nnode:\n%s", res.Stdout, res.Stderr, after.Stdout)
	require.Equal(t, 1, executionBuildCount(freed, "core"), "%v", freed.runs())
	require.Equal(t, executionNode, freed.nodesByPackage()["core"])
	require.Equal(t, []string{"core@0.1.0"}, freed.repo.TagList())
	require.NotContains(t, after.Stdout+after.Stderr, heldCapacityClaimWarning)
}

// TestExecutionRecoveredNodeServesTheNextReleaseFromTheSameCheckout: after
// the guide's second recovery (stop the node, remove its node-state folder,
// start it again), the node serves a new release started from the same
// checkout and coordination repository as the run that waited for its held
// slot. That run admitted the node under its old capacity authority and was
// interrupted, so it has ended: the node sets its leftover notice aside
// without a warning and serves the new run's notice beside it instead of
// failing every poll on the old one.
func TestExecutionRecoveredNodeServesTheNextReleaseFromTheSameCheckout(t *testing.T) {
	skipDistributedModeOnWindows(t)
	held := heldCapacityRig(t, true)
	first := held.startWorker(executionWorkerConfig(held.mailbox), heldCapacityWorkerIdle)
	heldCapacityKill(t, held, first)
	require.NoError(t, os.RemoveAll(held.mailbox), "the held run's coordination repository is gone")

	waited := heldCapacityRig(t, false)
	restarted := startWorkerOver(t, waited, first.stateDir)
	waiting := waited.repo.StartReleaseEnv(waited.env(), "release", "--return-endpoint", waited.returnURL)
	heldCapacityWarningLine(t, restarted, waiting)
	waiting.Signal(syscall.SIGINT)
	require.NotZero(t, waiting.Wait().Code, "the run that waited for the held slot was interrupted")
	stopAll(t, []*executionWorker{restarted})

	removeNodeSlots(t, first.stateDir, executionNode)
	recovered := startWorkerOver(t, waited, first.stateDir)
	res := waited.repo.StartReleaseEnv(waited.env(), "release", "--return-endpoint", waited.returnURL).
		WaitFor(heldCapacityReleaseWait)
	after := stopAll(t, []*executionWorker{recovered})[0]
	node := after.Stdout + after.Stderr

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s\nnode:\n%s", res.Stdout, res.Stderr, node)
	require.Equal(t, []string{"core@0.1.0"}, waited.repo.TagList())
	require.Equal(t, executionNode, waited.nodesByPackage()["core"])
	require.NotContains(t, node, heldCapacityOtherMember,
		"the interrupted run has ended, so its notice is set aside quietly:\n%s", node)
	require.NotContains(t, node, heldCapacityUnserved, "no poll failed on the interrupted run's notice")
}

// TestExecutionRecoveredNodeLetsTheWaitingReleaseEnd: a release waits for a
// node whose slot a killed run still holds; the node is killed and recovered
// as the guide's second recovery says while that release still waits. The recovered
// node leaves the waiting release as the member it admitted, so the release
// ends at its admission deadline with the signed no-claim failure instead of
// waiting with no end, and the next release from the same checkout runs and
// publishes as usual.
func TestExecutionRecoveredNodeLetsTheWaitingReleaseEnd(t *testing.T) {
	skipDistributedModeOnWindows(t)
	held := heldCapacityRig(t, true)
	first := held.startWorker(executionWorkerConfig(held.mailbox), heldCapacityWorkerIdle)
	heldCapacityKill(t, held, first)
	require.NoError(t, os.RemoveAll(held.mailbox), "the held run's coordination repository is gone")

	waited := newExecutionRig(t, func(cfg *models.File) {
		cfg.Scripts["build"] = models.Script{executionRecordingScript}
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
		cfg.Execution.Timeouts = &models.ExecutionTimeoutsConfig{Preflight: 30,
			Admission: heldCapacityAdmissionSeconds, Task: heldCapacityTaskSeconds, Cancel: heldCapacityCancelSeconds}
	})
	restarted := startWorkerOver(t, waited, first.stateDir)
	waiting := waited.repo.StartReleaseEnv(waited.env(), "release", "--return-endpoint", waited.returnURL)
	heldCapacityWarningLine(t, restarted, waiting)
	// Killed, the node does not drain itself from the waiting release, which
	// therefore still counts it.
	restarted.proc.Signal(syscall.SIGKILL)
	_ = restarted.proc.Wait()

	removeNodeSlots(t, first.stateDir, executionNode)
	recovered := startWorkerOver(t, waited, first.stateDir)
	ended := waiting.WaitFor(heldCapacityReleaseWait)
	require.NotZero(t, ended.Code, "the waiting release fails its unclaimable build\nstdout:\n%s", ended.Stdout)
	require.Empty(t, waited.repo.TagList(), "nothing was published")
	require.Zero(t, executionBuildCount(waited, "core"), "%v", waited.runs())
	counts, _ := pinnedLedgerCounts(t, waited.mailbox)
	require.Equal(t, 1, counts[heldCapacityNoClaimKind], "the build ended with the signed no-claim failure: %+v", counts)
	require.Equal(t, 1, counts[heldCapacityDrainKind], "the recovered node left as the admitted member: %+v", counts)

	res := waited.repo.StartReleaseEnv(waited.env(), "release", "--return-endpoint", waited.returnURL).
		WaitFor(heldCapacityReleaseWait)
	after := stopAll(t, []*executionWorker{recovered})[0]
	node := after.Stdout + after.Stderr
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s\nnode:\n%s", res.Stdout, res.Stderr, node)
	require.Equal(t, []string{"core@0.1.0"}, waited.repo.TagList())
	require.Equal(t, executionNode, waited.nodesByPackage()["core"])
	require.Equal(t, 1, strings.Count(node, heldCapacityOtherMember),
		"the node says once that it left the waiting release:\n%s", node)
}

// TestExecutionRecoveredNodeWarnsOnceWhenTheWaitingReleaseIsGone: a release
// waits for a node whose slot a killed run still holds, and that release is
// then killed itself, so its run never ends and its first node no longer
// answers. The node is killed and recovered as the guide's second recovery
// says. It cannot leave the abandoned run as the member that run admitted,
// says so once with the advice that the run waits for it, and still serves a
// new release from another repository on the same coordination repository,
// which publishes.
func TestExecutionRecoveredNodeWarnsOnceWhenTheWaitingReleaseIsGone(t *testing.T) {
	skipDistributedModeOnWindows(t)
	held := heldCapacityRig(t, true)
	first := held.startWorker(executionWorkerConfig(held.mailbox), heldCapacityWorkerIdle)
	heldCapacityKill(t, held, first)
	require.NoError(t, os.RemoveAll(held.mailbox), "the held run's coordination repository is gone")

	waited := heldCapacityRig(t, false)
	restarted := startWorkerOver(t, waited, first.stateDir)
	waiting := waited.repo.StartReleaseEnv(waited.env(), "release", "--return-endpoint", waited.returnURL)
	heldCapacityWarningLine(t, restarted, waiting)
	waiting.Signal(syscall.SIGKILL)
	_ = waiting.Wait()
	restarted.proc.Signal(syscall.SIGKILL)
	_ = restarted.proc.Wait()

	removeNodeSlots(t, first.stateDir, executionNode)
	later := newExecutionRepositoryOn(t, waited.mailbox, heldCapacityLaterLabel)
	recovered := startWorkerOver(t, later, first.stateDir)
	res := later.repo.StartReleaseEnv(later.env(), "release", "--return-endpoint", later.returnURL).
		WaitFor(heldCapacityReleaseWait)
	after := stopAll(t, []*executionWorker{recovered})[0]
	node := after.Stdout + after.Stderr

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s\nnode:\n%s", res.Stdout, res.Stderr, node)
	require.Equal(t, []string{heldCapacityLaterLabel + "@0.1.0"}, later.repo.TagList())
	require.Equal(t, executionNode, later.nodesByPackage()[heldCapacityLaterLabel])
	require.Zero(t, waited.repo.TagCount("core@"), "the killed release published nothing: %v", waited.repo.TagList())
	var warnings []harness.Event
	for _, event := range executionEvents(after) {
		if event.Str("message") == heldCapacityOtherMember {
			warnings = append(warnings, event)
		}
	}
	require.Len(t, warnings, 1, "the node says once that it could not leave the abandoned run:\n%s", node)
	require.Equal(t, heldCapacityUnsentVerify, warnings[0].Str(heldCapacityVerifyField))
	require.NotContains(t, node, heldCapacityUnserved, "no poll failed on the abandoned run's notice")
}
