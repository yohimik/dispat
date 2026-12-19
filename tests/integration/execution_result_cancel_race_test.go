// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57: a real worker must acknowledge a first-node Cancel that
// wins while its already-finished build Result is being prepared for return.

import (
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const executionCancelRaceReleaseWait = 60 * time.Second

func TestExecutionWorkerAcknowledgesWithdrawalThatBeatsItsResult(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the durable distributed backend and Git fault wrapper are unavailable on Windows")
	}
	executionWithdrawalBeatsResult(t, executionCompilationModeName)
}

// executionWithdrawalBeatsResult interrupts a release in one distribution mode while the peer's finished Result is held.
func executionWithdrawalBeatsResult(t *testing.T, mode string) {
	t.Helper()
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.LogLevel = "debug"
		cfg.Scripts["build"] = models.Script{executionRecordingScript}
		cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
		cfg.Execution.Timeouts = &models.ExecutionTimeoutsConfig{
			Preflight: 10, Task: 30, Cancel: 5,
		}
	})
	canonicalPushReject, resultGate := harness.NewGitFaultChain(t,
		harness.GitFault{Pattern: "*push*refs/heads/dispat-task-*", Code: 128},
		harness.GitFault{Pattern: "*dispat transport result unpack-objects*", Nth: 1, Hold: true})
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 60, canonicalPushReject.Env()...)
	defer func() {
		resultGate.Resume()
		served := worker.stop(t)
		t.Logf("worker stdout:\n%s\nstderr:\n%s", served.Stdout, served.Stderr)
	}()
	release := rig.repo.StartReleaseEnv(rig.env(), append(append([]string{"release"}, executionModeArgs(mode)...),
		"--return-endpoint", rig.returnURL)...)
	held := false
	for until := time.After(30 * time.Second); !held; {
		held = resultGate.IsHeld()
		if held {
			break
		}
		select {
		case <-until:
			resultGate.Resume()
			result := release.WaitFor(executionCancelRaceReleaseWait)
			t.Fatalf("the Result preparation was not held; matches=%d stdout:\n%s\nstderr:\n%s",
				resultGate.Matches(), result.Stdout, result.Stderr)
		case <-time.After(25 * time.Millisecond):
		}
	}
	branch := executionAwaitBranch(t, rig, "build")
	chain := executionChain(t, rig.mailbox, branch)
	require.Contains(t, chain, "choreography-claim")
	require.NotContains(t, chain, "choreography-result", "the held Result must not have landed")
	release.Signal(syscall.SIGINT)
	executionAwaitMessage(t, rig.mailbox, branch, "cancel")
	resultGate.Resume()
	result := release.WaitFor(executionCancelRaceReleaseWait)
	t.Logf("signed Result/Cancel race ledger: %+v", executionLateJoinLedgerEvents(t, rig.mailbox))
	t.Logf("canonical task chain: %s", executionChain(t, rig.mailbox, branch))
	require.NotEqual(t, 0, result.Code, "the interrupted release cannot publish: %s", result.Stdout)
	requireChoreographyTaskChain(t, rig.mailbox, rig.branches(),
		"choreography-claim", "cancel", "ack", "choreography-decision")
	require.Equal(t, 1, len(rig.runs()), "the build ran once and was not reoffered")
	require.Empty(t, executionReleaseTags(rig))
	if mode == executionInterpretationModeName {
		require.NotEmpty(t, executionProtocolRefs(t, rig.mailbox, interpretationCompletedBranchPrefix),
			"the immutable completed branch survives the later signed Cancel")
	} else {
		require.NotEmpty(t, executionSagaWorkerOutcomeTips(t, rig.mailbox, executionSagaSuccessfulStatus),
			"the immutable computed Result branch survives the later signed Cancel")
	}
	require.False(t, remoteHoldsLock(t, rig.origin),
		"settled cancellation must release its lock\nstdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	require.Zero(t, canonicalPushReject.Matches(), "a worker attempted a canonical task push")
}
