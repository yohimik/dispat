//go:build !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// The crashes below kill a held Git wrapper by process ID with a signal,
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

const (
	// settlementTransactionPush is a ledger push that moves two task refs or
	// more: the settlement transaction of `core`, which carries the
	// preparations of `api` and `web`. Every other push of the sweep moves
	// one task ref.
	settlementTransactionPush = "*push*--force-with-lease=refs/heads/dispat-task-*" +
		"--force-with-lease=refs/heads/dispat-task-*--force-with-lease=refs/heads/dispat-ledger-*"
	settlementTransactionListing = "*ls-remote*"
	settlementTransactionAnyPush = "*push*"
	settlementTransactionWait    = 30 * time.Second
	settlementTransactionPoll    = 25 * time.Millisecond
	settlementTransactionScript  = `printf 'settlement-start %s\n' "$DISPAT_PACKAGE" >> "$DISPAT_IT_EXECUTION_LOG"`
)

// settlementTransactionCrash is where the first node dies around the
// settlement transaction of `core`, and the fault that stops it there.
type settlementTransactionCrash struct {
	name string
	// isLanded says whether the transaction's push lands before the crash.
	isLanded bool
	faults   func(t *testing.T) (env []string, held *harness.GitFault)
}

// TestChoreographyCompiledSweepSettlesAPackageAndPreparesItsConsumersOnce:
// the first node dies while the transaction that settles `core` and prepares
// `api` and `web` is held (no reader sees any of its events), after its push
// landed but before the node indexed it, and after it was indexed but before
// a consumer was claimed. Recovery closes the interrupted run, as it does
// for any crash: the ledger it closes holds the settlement and each
// preparation exactly once when the push landed and none of them when it did
// not, and no command runs twice.
func TestChoreographyCompiledSweepSettlesAPackageAndPreparesItsConsumersOnce(t *testing.T) {
	for _, crash := range []settlementTransactionCrash{
		{name: "push held", faults: func(t *testing.T) ([]string, *harness.GitFault) {
			fault := harness.NewGitFault(t, harness.GitFault{Pattern: settlementTransactionPush, Nth: 1, Hold: true})
			return fault.Env(), fault
		}},
		{name: "landed not indexed", isLanded: true, faults: func(t *testing.T) ([]string, *harness.GitFault) {
			lost, listing := harness.NewGitFaultChain(t,
				harness.GitFault{Pattern: settlementTransactionPush, Nth: 1, After: true, Code: 128},
				harness.GitFault{ArmAfter: settlementTransactionPush, Pattern: settlementTransactionListing,
					Nth: 1, Hold: true})
			return lost.Env(), listing
		}},
		{name: "indexed not claimed", isLanded: true, faults: func(t *testing.T) ([]string, *harness.GitFault) {
			fault := harness.NewGitFault(t, harness.GitFault{ArmAfter: settlementTransactionPush,
				Pattern: settlementTransactionAnyPush, Nth: 1, Hold: true})
			return fault.Env(), fault
		}},
	} {
		t.Run(crash.name, func(t *testing.T) {
			runSettlementTransactionCrash(t, crash)
		})
	}
}

func runSettlementTransactionCrash(t *testing.T, crash settlementTransactionCrash) {
	rig := newExecutionSweepRig(t, settlementTransactionScript, func(cfg *models.File) {
		cfg.Execution.Workers = cfg.Execution.Workers[:1]
		cfg.Execution.Timeouts = &models.ExecutionTimeoutsConfig{Preflight: 10, Task: 30, Cancel: 5}
	})
	firstHome, peerHome := t.TempDir(), t.TempDir()
	peer := rig.startWorker(executionWorkerConfig(rig.mailbox), 60,
		"HOME="+peerHome, "XDG_CONFIG_HOME="+filepath.Join(peerHome, "config"))
	peerStopped := false
	defer func() {
		if !peerStopped {
			peer.stop(t)
		}
	}()
	faultEnv, held := crash.faults(t)
	env := append(rig.env("HOME="+firstHome, "XDG_CONFIG_HOME="+filepath.Join(firstHome, "config")), faultEnv...)
	first := rig.repo.StartReleaseEnv(env, "run", "tests", "--since", "all", "--return-endpoint", rig.returnURL)
	deadline := time.After(settlementTransactionWait)
	for !held.IsHeld() {
		select {
		case <-deadline:
			held.Resume()
			result := first.Wait()
			t.Fatalf("the crash point was not reached; matches=%d stdout:\n%s\nstderr:\n%s",
				held.Matches(), result.Stdout, result.Stderr)
		case <-time.After(settlementTransactionPoll):
		}
	}
	settled, prepared := settlementTransactionCounts(t, rig)
	if crash.isLanded {
		require.Equal(t, 1, settled, "the transaction landed")
		require.Equal(t, 2, prepared, "the transaction prepares both consumers")
	} else {
		require.Zero(t, settled, "no reader sees an event of a held transaction")
		require.Zero(t, prepared, "no reader sees an event of a held transaction")
	}
	first.Signal(syscall.SIGKILL)
	require.NoError(t, syscall.Kill(held.HeldPID(), syscall.SIGKILL))
	firstResult := first.Wait()
	require.NotEqual(t, 0, firstResult.Code)
	second := rig.repo.CommandEnv(rig.env("HOME="+firstHome,
		"XDG_CONFIG_HOME="+filepath.Join(firstHome, "config")),
		"run", "tests", "--since", "HEAD", "--return-endpoint", rig.returnURL)
	require.Equal(t, 0, second.Code, "recovery stdout:\n%s\nrecovery stderr:\n%s", second.Stdout, second.Stderr)
	peerStopped = true
	peerResult := peer.stop(t)
	content, err := os.ReadFile(rig.builds)
	require.NoError(t, err)
	settled, prepared = settlementTransactionCounts(t, rig)
	kinds := map[string][]string{}
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		kinds[event.Task] = append(kinds[event.Task], event.Kind)
	}
	diagnostics := []any{"ledger %v\nbuilds:\n%s\nfirst stderr:\n%s\nrecovery stderr:\n%s\npeer stderr:\n%s",
		kinds, content, firstResult.Stderr, second.Stderr, peerResult.Stderr}
	if crash.isLanded {
		require.Equal(t, 1, settled, diagnostics...)
		require.Equal(t, 2, prepared, diagnostics...)
	} else {
		require.Zero(t, settled, diagnostics...)
		require.Zero(t, prepared, diagnostics...)
	}
	for _, name := range executionSweepPackages {
		require.LessOrEqual(t, strings.Count(string(content), "settlement-start "+name+"\n"), 1, diagnostics...)
	}
	require.Equal(t, 1, strings.Count(string(content), "settlement-start core\n"), diagnostics...)
	requireCrashRecoveredOnce(t, rig)
}

// requireCrashRecoveredOnce asserts what recovery after a crash at any point
// of the two settlement transactions leaves on the closed run's ledger, task
// by task: at most one acceptance of a Result, one terminal and one package
// settlement, and at most one continuation claim naming a settlement. It
// logs core's events, which differ by crash point.
func requireCrashRecoveredOnce(t *testing.T, rig *executionRig) {
	t.Helper()
	counts := map[string]map[string]int{}
	named := map[string]int{}
	core := []string{}
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		if counts[event.Task] == nil {
			counts[event.Task] = map[string]int{}
		}
		counts[event.Task][event.Kind]++
		if event.Kind == "claim-accepted" && event.SettlementLedgerOID != "" {
			named[event.SettlementLedgerOID]++
		}
		if event.Task == "core:run" {
			core = append(core, event.Kind)
		}
	}
	for task, kinds := range counts {
		for _, kind := range []string{"result-accepted", "terminal", "task-package-settled"} {
			require.LessOrEqual(t, kinds[kind], 1, "%s %s", task, kind)
		}
	}
	for settlement, claims := range named {
		require.Equal(t, 1, claims, "claims naming %s", settlement)
	}
	t.Logf("core:run events after recovery: %v; continuation claims: %d", core, len(named))
}

// settlementTransactionCounts counts the settlements of `core` and the
// preparations of its consumers on the run's ledger.
func settlementTransactionCounts(t *testing.T, rig *executionRig) (int, int) {
	t.Helper()
	settled, prepared := 0, 0
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		if event.Task == "core:run" && event.Kind == "task-package-settled" {
			settled++
		}
		if (event.Task == "api:run" || event.Task == "web:run") && event.Kind == "frame-ready" {
			prepared++
		}
	}
	return settled, prepared
}
