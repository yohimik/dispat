//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// The crash below kills the held Git wrapper by process ID with a signal,
// which Windows does not have; the distributed node-slot backend that the
// scenario needs is not available there either.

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

// Kill the first node while the push of the transaction that accepts a
// signed Result and decides its attempt is held. Until the push lands no
// reader sees either event (§28.4). The Result was never answered, so it was
// never accepted: recovery cancels and settles the attempt once, and the
// command does not run again.
func TestChoreographyCompiledSweepSettlesAHeldResultTransactionOnce(t *testing.T) {
	const script = `printf 'result-start %s\n' "$DISPAT_PACKAGE" >> "$DISPAT_IT_EXECUTION_LOG"`
	rig := newExecutionSweepRig(t, script, func(cfg *models.File) {
		cfg.Execution.Workers = cfg.Execution.Workers[:1]
		cfg.Execution.Timeouts = &models.ExecutionTimeoutsConfig{Preflight: 10, Task: 30, Cancel: 5}
		cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker,
			Publish: models.RunOnlyOrchestrator}
	})
	firstHome, peerHome := t.TempDir(), t.TempDir()
	peerGit := harness.NewGitFault(t, harness.GitFault{Pattern: "*push*refs/heads/dispat-task-*", Code: 128})
	peer := rig.startWorker(executionWorkerConfig(rig.mailbox), 60,
		append(peerGit.Env(), "HOME="+peerHome,
			"XDG_CONFIG_HOME="+filepath.Join(peerHome, "config"))...)
	peerStopped := false
	defer func() {
		if !peerStopped {
			peer.stop(t)
		}
	}()
	// The first task-and-ledger push after this signed receipt is the
	// transaction of ResultAccepted and its terminal. Earlier ledger traffic
	// varies as the graph and pickup protocol evolve.
	decisionGate := harness.NewGitFault(t, harness.GitFault{
		ArmAfter: "*dispat transport choreography-result unpack-objects*",
		Pattern:  "*push*refs/heads/dispat-task-*", Nth: 1, Hold: true,
	})
	env := append(rig.env("HOME="+firstHome,
		"XDG_CONFIG_HOME="+filepath.Join(firstHome, "config")), decisionGate.Env()...)
	first := rig.repo.StartReleaseEnv(env, "run", "tests", "--since", "all",
		"--return-endpoint", rig.returnURL)
	held := false
	for until := time.After(30 * time.Second); !held; {
		held = decisionGate.IsHeld()
		if held {
			break
		}
		select {
		case <-until:
			decisionGate.Resume()
			result := first.Wait()
			t.Fatalf("the terminal decision push was not held; matches=%d stdout:\n%s\nstderr:\n%s",
				decisionGate.Matches(), result.Stdout, result.Stderr)
		case <-time.After(25 * time.Millisecond):
		}
	}
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		if event.Task == "core:run" && (event.Kind == "result-accepted" || event.Kind == "terminal") {
			decisionGate.Resume()
			result := first.Wait()
			t.Fatalf("a reader saw %s while its transaction's push was held; stdout:\n%s\nstderr:\n%s",
				event.Kind, result.Stdout, result.Stderr)
		}
	}
	first.Signal(syscall.SIGKILL)
	require.NoError(t, syscall.Kill(decisionGate.HeldPID(), syscall.SIGKILL))
	firstResult := first.Wait()
	require.NotEqual(t, 0, firstResult.Code)
	base := filepath.Join(rig.repo.Root, ".git", "dispat", "return-runs")
	_, err := os.Stat(filepath.Join(base, "active-run"))
	require.NoError(t, err)
	second := rig.repo.CommandEnv(rig.env("HOME="+firstHome,
		"XDG_CONFIG_HOME="+filepath.Join(firstHome, "config")),
		"run", "tests", "--since", "HEAD", "--return-endpoint", rig.returnURL)
	require.Equal(t, 0, second.Code, "recovery stdout:\n%s\nrecovery stderr:\n%s", second.Stdout, second.Stderr)
	peerStopped = true
	peerResult := peer.stop(t)
	content, err := os.ReadFile(rig.builds)
	require.NoError(t, err, "first stdout:\n%s\nfirst stderr:\n%s\nrecovery stdout:\n%s\nrecovery stderr:\n%s\npeer stdout:\n%s\npeer stderr:\n%s\nbranches: %v",
		firstResult.Stdout, firstResult.Stderr, second.Stdout, second.Stderr,
		peerResult.Stdout, peerResult.Stderr, rig.branches())
	require.Equal(t, 1, strings.Count(string(content), "result-start core\n"))
	kinds := []string{}
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		if event.Task == "core:run" {
			kinds = append(kinds, event.Kind)
		}
	}
	require.Equal(t, 1, countLedgerKinds(kinds, "terminal"), "recovery signs core's finality once: %v", kinds)
	require.Zero(t, countLedgerKinds(kinds, "result-accepted"),
		"a Result whose transaction never landed was never accepted: %v", kinds)
	_, err = os.Stat(filepath.Join(base, "active-run"))
	require.ErrorIs(t, err, os.ErrNotExist)
	require.Zero(t, peerGit.Matches())
	requireCrashRecoveredOnce(t, rig)
}

func countLedgerKinds(kinds []string, kind string) int {
	count := 0
	for _, candidate := range kinds {
		if candidate == kind {
			count++
		}
	}
	return count
}
