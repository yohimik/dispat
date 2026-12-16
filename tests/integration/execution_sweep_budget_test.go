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
	"fmt"
	"os"
	"path/filepath"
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

// The held-window fixture: the orchestrator runs `a1` and the heavy `a2`,
// choreographers run `z1`..`z3`, and the root budget is a2's weight.
const (
	executionSweepWindowGatedPackage    = "a1"
	executionSweepWindowHeavyPackage    = "a2"
	executionSweepWindowPeerPrefix      = "z"
	executionSweepWindowPeerPackages    = 3
	executionSweepWindowPeerSlots       = 2
	executionSweepWindowOrchestratorCap = 3
	// executionSweepWindowPeerDoneCount is how many peer packages must have
	// finished, holding their budget, before the orchestrator's gate opens.
	executionSweepWindowPeerDoneCount  = 2
	executionSweepWindowPeerWait       = 30 * time.Second
	executionSweepWindowMarkerPoll     = 50 * time.Millisecond
	executionSweepWindowGateIterations = 1200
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

// executionSweepWindowScript records every run; a1 waits for the gate, and
// every peer package leaves a marker once it has run.
func executionSweepWindowScript(gate, markers string) string {
	return executionRecordingScript + fmt.Sprintf(` && case "$DISPAT_PACKAGE" in
		%s) i=0; while [ ! -f %q ] && [ "$i" -lt %d ]; do i=$((i + 1)); sleep .05; done; test -f %q ;;
		%s*) printf done > %q/"$DISPAT_PACKAGE" ;;
		esac`, executionSweepWindowGatedPackage, gate, executionSweepWindowGateIterations, gate,
		executionSweepWindowPeerPrefix, markers)
}

// executionSweepWindowPeersDone waits until at least count peer packages
// left their marker.
func executionSweepWindowPeersDone(markers string, count int, limit time.Duration) bool {
	deadline := time.Now().Add(limit)
	for time.Now().Before(deadline) {
		entries, err := os.ReadDir(markers)
		if err == nil && len(entries) >= count {
			return true
		}
		time.Sleep(executionSweepWindowMarkerPoll)
	}
	return false
}

// TestExecutionRunSweepSettlesPeerClaimsOutsideTheBudgetWindow: the packages
// a budgeted observer window would watch first are the orchestrator's, and the
// peers can claim only packages that sort after them. While the gated `a1`
// runs, the peers claim and finish `z1` and `z2`; once it ends they claim
// `z3`, so the whole root budget is held by finished peer tasks before `a2`,
// which needs all of it, can be claimed. Watching only a budget's worth of
// packages would leave those claims unsettled forever, deterministically;
// watching every package of the signed graph settles them and the run ends.
func TestExecutionRunSweepSettlesPeerClaimsOutsideTheBudgetWindow(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the distributed durable node-slot backend is not available on Windows")
	}
	for _, mode := range executionSweepBudgetModes {
		t.Run(mode, func(t *testing.T) {
			latch := t.TempDir()
			gate := filepath.Join(latch, "gate")
			markers := filepath.Join(latch, "peers")
			require.NoError(t, os.Mkdir(markers, 0o755))
			peers := make([]string, executionSweepWindowPeerPackages)
			for i := range peers {
				peers[i] = fmt.Sprintf("%s%d", executionSweepWindowPeerPrefix, i+1)
			}
			names := append([]string{executionSweepWindowGatedPackage, executionSweepWindowHeavyPackage}, peers...)
			placements := map[string]*models.RunOnly{
				executionSweepWindowGatedPackage: placedOn(models.RunOnlyOrchestrator, models.RunOnlyOrchestrator),
				executionSweepWindowHeavyPackage: placedOn(models.RunOnlyOrchestrator, models.RunOnlyOrchestrator),
			}
			for _, name := range peers {
				placements[name] = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
			}
			rig := newExecutionPlacementRig(t, names, recordingBuild, pinPackages(placements), func(cfg *models.File) {
				cfg.Scripts["tests"] = models.Script{executionSweepWindowScript(gate, markers)}
				cfg.Concurrency = []int{executionSweepBudgetRoot}
				cfg.Execution.Concurrency = models.Int(executionSweepWindowOrchestratorCap)
				cfg.Execution.Workers = append(cfg.Execution.Workers, models.ExecutionWorkerConfig{
					Name: executionSecondNode, Endpoint: cfg.Execution.Workers[0].Endpoint})
				heavy := cfg.Packages[executionSweepWindowHeavyPackage]
				heavy.Concurrency = []int{executionSweepBudgetRoot}
				cfg.Packages[executionSweepWindowHeavyPackage] = heavy
			})
			workers := rig.startWorkers([]string{executionNode, executionSecondNode}, executionSweepWindowPeerSlots)
			defer stopAll(t, workers)

			proc := rig.repo.StartReleaseEnv(rig.env(), "run", "tests", "--since", "all",
				"--distribution-mode", mode, "--return-endpoint", rig.returnURL)
			peersDone := executionSweepWindowPeersDone(markers, executionSweepWindowPeerDoneCount,
				executionSweepWindowPeerWait)
			require.NoError(t, os.WriteFile(gate, nil, 0o600))
			res := proc.WaitFor(resolveExecutionSweepBudgetRunBound())

			require.True(t, peersDone, "the peers ran %d packages beside the gated one: %v",
				executionSweepWindowPeerDoneCount, rig.runs())
			require.Equal(t, 0, res.Code, "%s\nstdout:\n%s\nstderr:\n%s", mode, res.Stdout, res.Stderr)
			placed := rig.nodesByPackage()
			assert.Len(t, placed, len(names), "every package ran: %v", rig.runs())
			for _, name := range peers {
				assert.Contains(t, []string{executionNode, executionSecondNode}, placed[name], "%s ran on a choreographer", name)
			}
		})
	}
}
