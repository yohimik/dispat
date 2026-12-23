//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// A first node killed inside an in-place ref transaction of a path mailbox.
//
// Through a mailbox named by its path no `git push` starts: the first node
// moves the mailbox's refs through one `git update-ref --stdin` it keeps open
// and ends once it has been idle for two seconds. The stand-in git holds the
// first such process started after the Result arrived, which is the one that
// carries the transaction accepting the Result and deciding its attempt, so
// the first node is killed with that transaction sent and never prepared.
// The kill needs signals, which Windows does not have, and so does the
// distributed node-slot backend.

import (
	"fmt"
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
	// pathCrashResultArrived is the git process that unpacks a Result the
	// return channel received.
	pathCrashResultArrived = "*dispat transport choreography-result unpack-objects*"
	// pathCrashTransactionFormat is the in-place ref transaction process of
	// the mailbox at a path.
	pathCrashTransactionFormat = "*-C %s update-ref --stdin*"
	// pathCrashScript records the start and then keeps the first node's
	// mailbox idle for longer than its transaction process lives, so the
	// Result's transaction starts a process of its own.
	pathCrashScript   = `printf 'result-start %s\n' "$DISPAT_PACKAGE" >> "$DISPAT_IT_EXECUTION_LOG"; sleep 5`
	pathCrashHoldWait = 60 * time.Second
	pathCrashPoll     = 25 * time.Millisecond
)

// TestChoreographyPathMailboxSettlesAHeldResultTransactionOnce: with the
// mailbox named by its path, the first node is killed while the in-place
// transaction that accepts the peer's signed Result and decides its attempt
// is held before git reads it. No reader sees either event, because the
// transaction was never prepared. The next sweep from the same checkout
// cancels and settles the attempt once through the mailbox in place: the
// command does not run again, the ledger holds one terminal and no
// acceptance, and the run locator is retired.
func TestChoreographyPathMailboxSettlesAHeldResultTransactionOnce(t *testing.T) {
	path := findPathMailboxSpelling(t, pathMailboxPathSpellingName)
	rig := newExecutionSweepRig(t, pathCrashScript, func(cfg *models.File) {
		cfg.Execution.Workers = cfg.Execution.Workers[:1]
		cfg.Execution.Timeouts = &models.ExecutionTimeoutsConfig{Preflight: 10, Task: 30, Cancel: 5}
		cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyOrchestrator}
	}, spellRigMailbox(path))
	resolved, err := filepath.EvalSymlinks(rig.mailbox)
	require.NoError(t, err)
	firstHome, peerHome := t.TempDir(), t.TempDir()
	peer := rig.startWorker(executionWorkerConfig(rig.mailbox, spellNodeMailbox(rig.mailbox, path)), 60,
		"HOME="+peerHome, "XDG_CONFIG_HOME="+filepath.Join(peerHome, "config"))
	peerStopped := false
	defer func() {
		if !peerStopped {
			peer.stop(t)
		}
	}()
	gate := harness.NewGitFault(t, harness.GitFault{ArmAfter: pathCrashResultArrived,
		Pattern: fmt.Sprintf(pathCrashTransactionFormat, resolved), Nth: 1, Hold: true})
	env := append(rig.env("HOME="+firstHome, "XDG_CONFIG_HOME="+filepath.Join(firstHome, "config")), gate.Env()...)
	first := rig.repo.StartReleaseEnv(env, "run", "tests", "--since", "all", "--return-endpoint", rig.returnURL)
	for until := time.After(pathCrashHoldWait); !gate.IsHeld(); {
		select {
		case <-until:
			gate.Resume()
			result := first.Wait()
			t.Fatalf("the Result's transaction was not held; matches=%d stdout:\n%s\nstderr:\n%s",
				gate.Matches(), result.Stdout, result.Stderr)
		case <-time.After(pathCrashPoll):
		}
	}
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		if event.Task == "core:run" && (event.Kind == "result-accepted" || event.Kind == "terminal") {
			gate.Resume()
			result := first.Wait()
			t.Fatalf("a reader saw %s while its transaction was held; stdout:\n%s\nstderr:\n%s",
				event.Kind, result.Stdout, result.Stderr)
		}
	}
	first.Signal(syscall.SIGKILL)
	require.NoError(t, syscall.Kill(gate.HeldPID(), syscall.SIGKILL))
	firstResult := first.Wait()
	require.NotEqual(t, 0, firstResult.Code)
	base := filepath.Join(rig.repo.Root, ".git", "dispat", "return-runs")
	_, err = os.Stat(filepath.Join(base, "active-run"))
	require.NoError(t, err, "the killed first node kept its run locator")

	second := rig.repo.CommandEnv(rig.env("HOME="+firstHome, "XDG_CONFIG_HOME="+filepath.Join(firstHome, "config")),
		"run", "tests", "--since", "HEAD", "--return-endpoint", rig.returnURL)

	require.Equal(t, 0, second.Code, "recovery stdout:\n%s\nrecovery stderr:\n%s", second.Stdout, second.Stderr)
	peerStopped = true
	peerResult := peer.stop(t)
	content, err := os.ReadFile(rig.builds)
	require.NoError(t, err, "first stderr:\n%s\nrecovery stderr:\n%s\npeer stderr:\n%s",
		firstResult.Stderr, second.Stderr, peerResult.Stderr)
	require.Equal(t, 1, strings.Count(string(content), "result-start core\n"), "the command ran once")
	kinds := []string{}
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		if event.Task == "core:run" {
			kinds = append(kinds, event.Kind)
		}
	}
	require.Equal(t, 1, countLedgerKinds(kinds, "terminal"), "recovery signs core's finality once: %v", kinds)
	require.Zero(t, countLedgerKinds(kinds, "result-accepted"),
		"a Result whose transaction was never prepared was never accepted: %v", kinds)
	_, err = os.Stat(filepath.Join(base, "active-run"))
	require.ErrorIs(t, err, os.ErrNotExist)
	requireCrashRecoveredOnce(t, rig)
}
