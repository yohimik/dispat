// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// A distributed `dispat run` sweep's cost per task must not grow with the
// number of tasks (SPEC §28.7). At a few hundred packages it used to: every
// task's documents passed the reply ceiling at about 430 packages and nothing
// was built, and before that each of the first node's Git processes grew
// slower with the run while some of them ran once per feed read. The sizes
// that showed it run for minutes; this scenario runs two sizes that fit the
// suite and asserts the per-task counters stay flat between them.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	executionSweepScaleSmallPackages = 24
	executionSweepScaleLargePackages = 96
	executionSweepScaleRoot          = 3
	executionSweepScalePeerSlots     = 1
	executionSweepScalePackagePrefix = "s"
	// executionSweepScaleRunBound is the hard limit of one sweep; 96 tasks
	// took 25-35 s on a loaded four-CPU VM.
	executionSweepScaleRunBound  = 120 * time.Second
	executionSweepScaleTinyGoMul = 5
	// executionSweepScaleMinimumTasksPerSecond is the throughput floor of the
	// large sweep, about a sixth of what it measured (3.1 tasks/s at 128).
	executionSweepScaleMinimumTasksPerSecond = 0.5
	// executionSweepScaleGitPerTaskBound bounds the first node's own Git
	// processes per task; 143-145 measured at 64 to 256 tasks, 205 on main.
	executionSweepScaleGitPerTaskBound = 260
	// executionSweepScaleGrowthRatio is how much more Git per task the large
	// sweep may start than the small one; the startup share only shrinks.
	executionSweepScaleGrowthRatio = 1.25
	// executionSweepScaleListingPerTaskBound bounds the first node's ls-remote
	// listings per task: 31-32 measured, 59-66 while it listed its own ledger
	// before every feed read.
	executionSweepScaleListingPerTaskBound = 45
	executionSweepScaleTraceFile           = "coordinator-git-trace.json"
)

type executionSweepScaleMeasure struct {
	tasks          int
	seconds        float64
	gitPerTask     float64
	listingPerTask float64
}

// countFirstNodeGit reads a trace2 event file and counts the Git processes
// the first node itself started, and the ls-remote listings among them.
func countFirstNodeGit(t *testing.T, trace string) (processes, listings int) {
	t.Helper()
	data, err := os.ReadFile(trace)
	require.NoError(t, err)
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var event struct {
			Event string   `json:"event"`
			SID   string   `json:"sid"`
			Argv  []string `json:"argv"`
		}
		if json.Unmarshal([]byte(line), &event) != nil || event.Event != "start" || strings.Contains(event.SID, "/") {
			continue
		}
		processes++
		for _, arg := range event.Argv {
			if arg == "ls-remote" {
				listings++
				break
			}
		}
	}
	return processes, listings
}

func measureExecutionSweepScale(t *testing.T, packages int) executionSweepScaleMeasure {
	t.Helper()
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	cfg := libsConfig(echoBuild, executionSweepScaleRoot)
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
	seedIndependentPackages(repo, packageNames(packages, executionSweepScalePackagePrefix))
	repo.WriteConfigModel(cfg)
	repo.Commit("chore: configure the scale sweep fixture")
	rig := newExecutionRigOver(t, repo, mailbox)
	workers := rig.startWorkers([]string{executionNode, executionSecondNode}, executionSweepScalePeerSlots)
	defer stopAll(t, workers)

	trace := filepath.Join(t.TempDir(), executionSweepScaleTraceFile)
	bound := executionSweepScaleRunBound
	if harness.IsTinyGo() {
		bound *= executionSweepScaleTinyGoMul
	}
	started := time.Now()
	res := rig.repo.StartReleaseEnv(rig.env("GIT_TRACE2_EVENT="+trace), "run", "tests", "--since", "all",
		"--distribution-mode", "compilation", "--return-endpoint", rig.returnURL).WaitFor(bound)
	elapsed := time.Since(started).Seconds()
	require.Equal(t, 0, res.Code, "%d packages\nstdout:\n%s\nstderr:\n%s", packages, res.Stdout, res.Stderr)
	finished, isFinished := executionLine(res, "run finished")
	require.True(t, isFinished, "stdout:\n%s", res.Stdout)
	require.EqualValues(t, packages, finished["ran"])
	require.Len(t, rig.nodesByPackage(), packages, "every package ran once on a node")
	processes, listings := countFirstNodeGit(t, trace)
	return executionSweepScaleMeasure{tasks: packages, seconds: elapsed,
		gitPerTask: float64(processes) / float64(packages), listingPerTask: float64(listings) / float64(packages)}
}

// TestExecutionRunSweepCostPerTaskStaysFlat: a sweep of 96 zero-length
// packages on two one-slot nodes finishes above a throughput floor, and the
// first node's Git processes and ls-remote listings per task are no larger
// than in a sweep of 24.
func TestExecutionRunSweepCostPerTaskStaysFlat(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the distributed durable node-slot backend is not available on Windows")
	}
	small := measureExecutionSweepScale(t, executionSweepScaleSmallPackages)
	large := measureExecutionSweepScale(t, executionSweepScaleLargePackages)
	t.Logf("small %+v large %+v", small, large)
	if !harness.IsTinyGo() {
		require.GreaterOrEqual(t, float64(large.tasks)/large.seconds, executionSweepScaleMinimumTasksPerSecond)
	}
	require.LessOrEqual(t, large.gitPerTask, float64(executionSweepScaleGitPerTaskBound))
	require.LessOrEqual(t, large.listingPerTask, float64(executionSweepScaleListingPerTaskBound))
	require.LessOrEqual(t, large.gitPerTask, small.gitPerTask*executionSweepScaleGrowthRatio)
	require.LessOrEqual(t, large.listingPerTask, small.listingPerTask*executionSweepScaleGrowthRatio)
}
