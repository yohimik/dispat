// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, distribution modes: CCME §28.8 vectors 38 and 43 (first-node
// restart) in every mode. The first node is killed outright after a peer's
// claim was accepted, which is the one crash its durable run locator exists
// for, and the same command is run again from the same checkout.

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	restartStartedLine      = "restart-start core\n"
	restartFinishedLine     = "restart-finished core\n"
	restartStartWait        = 25 * time.Second
	restartStartPoll        = 50 * time.Millisecond
	restartActiveRunName    = "active-run"
	restartCommandStartOnce = 1
	restartUnsealedRunError = "prior release has no normal signed run seal"
	// restartScript starts, records its start, and runs far longer than
	// the scenario, so a finished line can only come from a second start.
	restartScript = `printf 'restart-start %s\n' "$DISPAT_PACKAGE" >> "$DISPAT_IT_EXECUTION_LOG";
sleep 60;
printf 'restart-finished %s\n' "$DISPAT_PACKAGE" >> "$DISPAT_IT_EXECUTION_LOG"`
)

// restartReturnRuns is where a first node keeps its durable run locator.
func restartReturnRuns(rig *executionRig) string {
	return filepath.Join(rig.repo.Root, ".git", "dispat", "return-runs")
}

// restartFirstNodeEnv keeps the first node's account root across the kill,
// so its node-slot authority is the same process identity's on restart.
func restartFirstNodeEnv(t *testing.T) []string {
	t.Helper()
	home := t.TempDir()
	return []string{"HOME=" + home, "XDG_CONFIG_HOME=" + filepath.Join(home, "config")}
}

// restartKillAfterClaim waits until the peer's command started under an
// accepted claim for the task, then kills the first node with SIGKILL and
// returns the accepted claim.
func restartKillAfterClaim(t *testing.T, rig *executionRig, started *harness.Proc, task string) executionLateJoinLedgerEvent {
	t.Helper()
	deadline := time.After(restartStartWait)
	for {
		content, err := os.ReadFile(rig.builds)
		if err == nil && strings.Contains(string(content), restartStartedLine) {
			break
		}
		select {
		case <-deadline:
			res := started.Wait()
			t.Fatalf("the peer command did not start before the crash; stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
		case <-time.After(restartStartPoll):
		}
	}
	claim := executionLateJoinLedgerEvent{}
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		if event.Kind == executionLateJoinClaimKind && event.Task == task {
			claim = event
		}
	}
	require.Equal(t, executionNode, claim.Node, "the peer command started under an accepted claim")
	started.Signal(syscall.SIGKILL)
	require.NotEqual(t, 0, started.Wait().Code)
	_, err := os.Stat(filepath.Join(restartReturnRuns(rig), restartActiveRunName))
	require.NoError(t, err, "the killed first node kept its active run locator")
	return claim
}

// restartCommandStarts counts how often the long command started.
func restartCommandStarts(t *testing.T, rig *executionRig) (started, finished int) {
	t.Helper()
	content, err := os.ReadFile(rig.builds)
	require.NoError(t, err)
	return strings.Count(string(content), restartStartedLine), strings.Count(string(content), restartFinishedLine)
}

// TestExecutionFirstNodeRestartRefusesUnsealedReleaseInEachMode: in every
// mode, a release whose first node is killed after a peer's build claim was
// accepted is not resumed or repeated by the next release from the same
// checkout. That release reconciles the retained run first, refuses because
// the prior run has no normal seal, starts no new run and no command, tags
// nothing, and keeps the release lock and the run locator for the operator.
func TestExecutionFirstNodeRestartRefusesUnsealedReleaseInEachMode(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range executionAllModeNames {
		t.Run(mode, func(t *testing.T) {
			executionFirstNodeRestartRefusesUnsealedRelease(t, mode)
		})
	}
}

// executionFirstNodeRestartRefusesUnsealedRelease kills the first node of a
// release in one distribution mode after the peer's build claim was accepted
// and releases again from the same checkout. Both nodes name the mailbox as
// spelled, by its file:// URL when no spelling is given.
func executionFirstNodeRestartRefusesUnsealedRelease(t *testing.T, mode string, spelled ...pathMailboxSpelling) {
	t.Helper()
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.Execution.Timeouts = &models.ExecutionTimeoutsConfig{Preflight: 10, Task: 120, Cancel: 5}
		cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyOrchestrator}
		cfg.Scripts["build"] = models.Script{restartScript}
	}, spellRigMailbox(spelled...))
	peer := rig.startWorker(executionWorkerConfig(rig.mailbox, spellNodeMailbox(rig.mailbox, spelled...)), 90)
	// The peer still runs the accepted command and cannot report it to
	// a first node that is gone; a bounded report wait would only
	// lengthen the scenario, so it ends the way its first node did.
	defer func() {
		peer.proc.Signal(syscall.SIGKILL)
		peer.proc.Wait()
	}()
	env := restartFirstNodeEnv(t)
	args := append(append([]string{"release"}, executionModeArgs(mode)...), "--return-endpoint", rig.returnURL)
	restartKillAfterClaim(t, rig, rig.repo.StartReleaseEnv(rig.env(env...), args...), "core:1:")

	second := rig.repo.CommandEnv(rig.env(env...), args...)

	require.NotEqual(t, 0, second.Code, "stdout:\n%s\nstderr:\n%s", second.Stdout, second.Stderr)
	require.Contains(t, second.Stdout+second.Stderr, restartUnsealedRunError)
	started, finished := restartCommandStarts(t, rig)
	require.Equal(t, restartCommandStartOnce, started, "no command started again")
	require.Zero(t, finished)
	for _, tag := range rig.repo.TagList() {
		require.NotContains(t, tag, "@", "no package version was tagged")
	}
	require.True(t, remoteHoldsLock(t, rig.origin), "the release lock stays for the operator")
	_, err := os.Stat(filepath.Join(restartReturnRuns(rig), restartActiveRunName))
	require.NoError(t, err, "the run locator stays for the operator")
	require.Len(t, executionProtocolRefs(t, rig.mailbox, "dispat-ledger-"), 1, "no new run was started")
}

// TestExecutionFirstNodeRestartSettlesClaimedSweepInEachMode: in
// interpretation and in hybrid, a sweep whose first node is killed while a
// peer runs an accepted task is reconciled by the next sweep from the same
// checkout before it starts a run of its own: the restored first node signs
// Cancel, the peer stops the command and acknowledges, the task gets its
// terminal decision, the command never runs a second time, and the run
// locator is retired.
func TestExecutionFirstNodeRestartSettlesClaimedSweepInEachMode(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range executionModeNamesAfterCompilation {
		t.Run(mode, func(t *testing.T) {
			choreographySweepRestoresReturnChannelForClaimedPeer(t, mode)
		})
	}
}

// TestExecutionFirstNodeRestartRetiresCompletedReleaseInEachMode: in
// interpretation and in hybrid, a completed release whose first node died
// before it retired its run locator is verified and retired by the next
// release from the same checkout, whether its exact lock is still on the
// remote or already gone: the build does not run again, the version is not
// published again, and the lock and locator are gone afterwards.
func TestExecutionFirstNodeRestartRetiresCompletedReleaseInEachMode(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range executionModeNamesAfterCompilation {
		t.Run(mode, func(t *testing.T) {
			choreographyReleaseReconcilesCompletedGeneration(t, mode)
		})
	}
}
