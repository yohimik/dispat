// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// A distributed `dispat run` with more ready packages than the root
// `concurrency` budget. The budget bounds how many tasks run at once; it
// must not bound which packages the orchestrator watches, or a peer that
// claimed a ready package the orchestrator was not yet watching holds its
// node until the run is killed, and with every peer slot held that way the
// packages the orchestrator does watch are never claimed.

import (
	"runtime"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	executionSweepBudgetPackages      = 16
	executionSweepBudgetRoot          = 3
	executionSweepBudgetPeerSlots     = 1
	executionSweepBudgetRepetitions   = 6
	executionSweepBudgetTinyGoScale   = 5
	executionSweepBudgetPackagePrefix = "p"
	// executionSweepBudgetRunBound is far below the stall it guards: an
	// affected run never ends on its own, and a healthy one takes a few
	// seconds.
	executionSweepBudgetRunBound = 45 * time.Second
)

// executionSweepBudgetModes alternates the two ways peers pick work; both
// reached the stall.
var executionSweepBudgetModes = []string{"compilation", "interpretation"}

func newExecutionSweepBudgetRig(t *testing.T) *executionRig {
	t.Helper()
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	names := packageNames(executionSweepBudgetPackages, executionSweepBudgetPackagePrefix)
	cfg := libsConfig(echoBuild, executionSweepBudgetRoot)
	cfg.Scripts["tests"] = models.Script{executionRecordingScript}
	cfg.Execution = &models.ExecutionConfig{
		SecretEnv: executionSecretEnv,
		Workers: []models.ExecutionWorkerConfig{
			{Name: executionNode, Endpoint: "file://" + mailbox},
			{Name: executionSecondNode, Endpoint: "file://" + mailbox},
		},
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30},
	}
	executionSweepPinnedToWorkers(&cfg)
	seedIndependentPackages(repo, names)
	repo.WriteConfigModel(cfg)
	repo.Commit("chore: configure the budget sweep fixture")
	return newExecutionRigOver(t, repo, mailbox)
}

func resolveExecutionSweepBudgetRunBound() time.Duration {
	if harness.IsTinyGo() {
		return executionSweepBudgetRunBound * executionSweepBudgetTinyGoScale
	}
	return executionSweepBudgetRunBound
}

// TestExecutionRunSweepBeyondTheRootBudgetDrains: sixteen independent
// packages, a root budget of three and two choreographers with one slot each
// finish every time, in both selection modes, each run well inside its
// bound, with every package run once on a choreographer.
func TestExecutionRunSweepBeyondTheRootBudgetDrains(t *testing.T) {
	for repetition := range executionSweepBudgetRepetitions {
		mode := executionSweepBudgetModes[repetition%len(executionSweepBudgetModes)]
		if mode != "compilation" && runtime.GOOS == "windows" {
			continue
		}
		rig := newExecutionSweepBudgetRig(t)
		workers := rig.startWorkers([]string{executionNode, executionSecondNode}, executionSweepBudgetPeerSlots)
		stopped := false
		t.Cleanup(func() {
			if !stopped {
				for _, worker := range workers {
					worker.proc.Signal(syscall.SIGINT)
				}
			}
		})

		res := rig.repo.StartReleaseEnv(rig.env(), "run", "tests", "--since", "all",
			"--distribution-mode", mode, "--return-endpoint", rig.returnURL).
			WaitFor(resolveExecutionSweepBudgetRunBound())

		require.Equal(t, 0, res.Code, "repetition %d (%s)\nstdout:\n%s\nstderr:\n%s",
			repetition, mode, res.Stdout, res.Stderr)
		finished, isFinished := executionLine(res, "run finished")
		require.True(t, isFinished, "stdout:\n%s", res.Stdout)
		assert.EqualValues(t, executionSweepBudgetPackages, finished["ran"], "repetition %d (%s)", repetition, mode)
		placed := rig.nodesByPackage()
		assert.Len(t, placed, executionSweepBudgetPackages, "every package ran: %v", rig.runs())
		for name, node := range placed {
			assert.Contains(t, []string{executionNode, executionSecondNode}, node, "%s ran on a choreographer", name)
		}
		stopAll(t, workers)
		stopped = true
	}
}
