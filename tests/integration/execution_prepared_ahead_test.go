// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, the hand-off: the first node prepares a ready task's inputs before
// a node proposes it, so the first proposal of a task is accepted instead of
// being refused while its preparation event is signed.

import (
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	executionPreparedAheadTaskCount = 6
	// executionPreparedAheadTwoNodeBound is the most proposals per accepted
	// claim two nodes may make. A task prepared only when first proposed
	// costs at least two proposals, its first refused as not ready.
	executionPreparedAheadTwoNodeBound = 2.0
	executionPreparedAheadFailScript   = `[ "$DISPAT_PACKAGE" != core ]`
)

// executionPreparedAheadRun runs a compilation sweep of independent tasks on
// the named one-slot workers and returns the signed ledger counts and the
// number of claim proposals the workers logged.
func executionPreparedAheadRun(t *testing.T, workers []string) (map[string]int, int) {
	t.Helper()
	names := packageNames(executionPreparedAheadTaskCount, "lib")
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	cfg := libsConfig(echoBuild, executionPreparedAheadTaskCount)
	cfg.Scripts["tests"] = models.Script{"true"}
	cfg.LogLevel = "debug"
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30}}
	for _, name := range workers {
		cfg.Execution.Workers = append(cfg.Execution.Workers,
			models.ExecutionWorkerConfig{Name: name, Endpoint: "file://" + mailbox})
	}
	executionSweepPinnedToWorkers(&cfg)
	seedIndependentPackages(repo, names)
	repo.WriteFile(".gitignore", "/coverage/\n")
	repo.WriteConfigModel(cfg)
	repo.Commit("chore: configure the prepared-ahead sweep")
	rig := newExecutionRigOver(t, repo, mailbox)
	nodes := make([]*executionWorker, 0, len(workers))
	for _, name := range workers {
		node := executionWorkerConfig(rig.mailbox, func(settings *models.ExecutionConfig) {
			settings.Name = name
			settings.Concurrency = models.Int(1)
		})
		node.LogLevel = "debug"
		nodes = append(nodes, rig.startWorker(node, 0))
	}
	res := rig.sweep(nil, "--distribution-mode", "compilation")
	replies := stopAll(t, nodes)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	proposals := 0
	for _, reply := range replies {
		proposals += strings.Count(reply.Stdout+reply.Stderr, pinnedClaimProposedMessage)
	}
	counts, _ := pinnedLedgerCounts(t, rig.mailbox)
	return counts, proposals
}

// TestExecutionPreparedAheadClaimsEachTaskWithOneProposal: in a compilation
// sweep of six independent tasks, one one-slot worker proposes each task
// once and every proposal is accepted, and two one-slot workers stay below
// two proposals per accepted claim; every task still has exactly one signed
// preparation event.
func TestExecutionPreparedAheadClaimsEachTaskWithOneProposal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the durable distributed node-slot backend is unavailable on Windows")
	}
	t.Run("one node", func(t *testing.T) {
		counts, proposals := executionPreparedAheadRun(t, []string{executionNode})
		require.Equal(t, executionPreparedAheadTaskCount, counts[pickupFailoverClaimKind])
		require.Equal(t, executionPreparedAheadTaskCount, counts[pinnedFrameReadyKind])
		require.Equal(t, counts[pickupFailoverClaimKind], proposals, "every proposal is accepted: %+v", counts)
		require.Zero(t, counts[pinnedClaimRefusedKind])
	})
	t.Run("two nodes", func(t *testing.T) {
		counts, proposals := executionPreparedAheadRun(t, []string{executionNode, executionSecondNode})
		require.Equal(t, executionPreparedAheadTaskCount, counts[pickupFailoverClaimKind])
		require.Equal(t, executionPreparedAheadTaskCount, counts[pinnedFrameReadyKind])
		perClaim := float64(proposals) / float64(counts[pickupFailoverClaimKind])
		t.Logf("%d proposals for %d claims", proposals, counts[pickupFailoverClaimKind])
		require.Less(t, perClaim, executionPreparedAheadTwoNodeBound)
	})
}

// TestExecutionPreparedAheadSignsNothingForATaskThatNeverBecomesReady: when a
// sweep's provider fails, the first node signs no preparation event for its
// consumers, which never become ready.
func TestExecutionPreparedAheadSignsNothingForATaskThatNeverBecomesReady(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the durable distributed node-slot backend is unavailable on Windows")
	}
	rig := newExecutionSweepRig(t, executionPreparedAheadFailScript, func(cfg *models.File) {
		executionSweepPinnedToWorkers(cfg)
		cfg.Execution.Workers = cfg.Execution.Workers[:1]
	})
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 60)
	res := rig.sweep(nil, "--distribution-mode", "compilation")
	worker.stop(t)
	require.NotEqual(t, 0, res.Code, "the provider fails the sweep")
	_, events := pinnedLedgerCounts(t, rig.mailbox)
	prepared := map[string]bool{}
	for _, event := range events {
		if event.Kind == pinnedFrameReadyKind {
			prepared[event.Task] = true
		}
	}
	require.True(t, prepared["core:run"], "the ready provider is prepared: %+v", events)
	require.False(t, prepared["api:run"], "a consumer of the failed provider is never prepared: %+v", events)
	require.False(t, prepared["web:run"], "a consumer of the failed provider is never prepared: %+v", events)
}
