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
	// executionPreparedAheadReleaseCount is the independent packages the
	// release case publishes.
	executionPreparedAheadReleaseCount = 3
	executionPreparedAheadFailScript   = `[ "$DISPAT_PACKAGE" != core ]`
	executionPreparedAheadMessage      = "a ready task's inputs were prepared before its first proposal"
)

// executionPreparedAheadRun runs a compilation sweep of independent tasks on
// the named one-slot workers and returns the signed ledger counts and the
// number of claim proposals the workers logged.
func executionPreparedAheadRun(t *testing.T, workers []string) (map[string]int, harness.RunResult, int) {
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
	return counts, res, proposals
}

// TestExecutionPreparedAheadClaimsEachTaskWithOneProposal: in a compilation
// sweep of six independent tasks, one one-slot worker proposes each task
// once and every proposal is accepted; with two one-slot workers the
// orchestrator still prepares every task before its first proposal (a
// proposal can then only be refused as stale, when another node's claim or
// result moved the ledger first); every task has exactly one signed
// preparation event.
func TestExecutionPreparedAheadClaimsEachTaskWithOneProposal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the durable distributed node-slot backend is unavailable on Windows")
	}
	t.Run("one node", func(t *testing.T) {
		counts, _, proposals := executionPreparedAheadRun(t, []string{executionNode})
		require.Equal(t, executionPreparedAheadTaskCount, counts[pickupFailoverClaimKind])
		require.Equal(t, executionPreparedAheadTaskCount, counts[pinnedFrameReadyKind])
		require.Equal(t, counts[pickupFailoverClaimKind], proposals, "every proposal is accepted: %+v", counts)
		require.Zero(t, counts[pinnedClaimRefusedKind])
	})
	t.Run("two nodes", func(t *testing.T) {
		counts, res, proposals := executionPreparedAheadRun(t, []string{executionNode, executionSecondNode})
		require.Equal(t, executionPreparedAheadTaskCount, counts[pickupFailoverClaimKind])
		require.Equal(t, executionPreparedAheadTaskCount, counts[pinnedFrameReadyKind])
		t.Logf("%d proposals for %d claims", proposals, counts[pickupFailoverClaimKind])
		require.Equal(t, executionPreparedAheadTaskCount,
			strings.Count(res.Stdout+res.Stderr, executionPreparedAheadMessage), "every task is prepared ahead")
	})
}

// TestExecutionPreparedAheadPreparesIndependentReleaseBuilds: in a compilation
// release of independent packages whose builds run on one one-slot worker,
// the orchestrator prepares every build before the worker first proposes it,
// although the other packages' versions, publications and records, which
// write only their own folders, are still to run; so every build is claimed
// with one proposal.
func TestExecutionPreparedAheadPreparesIndependentReleaseBuilds(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the durable distributed node-slot backend is unavailable on Windows")
	}
	names := packageNames(executionPreparedAheadReleaseCount, "lib")
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	cfg := libsConfig(echoBuild, executionPreparedAheadReleaseCount)
	cfg.LogLevel = "debug"
	cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyOrchestrator}
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
		Workers:  []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30}}
	seedIndependentPackages(repo, names)
	repo.WriteFile(".gitignore", "/coverage/\n")
	repo.WriteConfigModel(cfg)
	repo.Commit("chore: configure the prepared-ahead release")
	rig := newExecutionRigOver(t, repo, mailbox)
	node := executionWorkerConfig(rig.mailbox, func(settings *models.ExecutionConfig) {
		settings.Concurrency = models.Int(1)
	})
	node.LogLevel = "debug"
	worker := rig.startWorker(node, 0)
	res := rig.repo.CommandEnv(rig.env(), "release", "--return-endpoint", rig.returnURL,
		"--distribution-mode", "compilation")
	reply := worker.stop(t)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	require.Len(t, rig.repo.TagList(), executionPreparedAheadReleaseCount, "every package released")
	require.Equal(t, executionPreparedAheadReleaseCount,
		strings.Count(res.Stdout+res.Stderr, executionPreparedAheadMessage), "every build is prepared ahead")
	counts, _ := pinnedLedgerCounts(t, rig.mailbox)
	require.Equal(t, executionPreparedAheadReleaseCount,
		strings.Count(reply.Stdout+reply.Stderr, pinnedClaimProposedMessage),
		"the worker proposes each build once: %+v", counts)
	require.Zero(t, counts[pinnedClaimRefusedKind], "no proposal is refused")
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
