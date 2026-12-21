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
	"strconv"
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
	// executionSweepScaleInstrumentedMul scales the hard limit for a race- or
	// coverage-instrumented dispat, which a loaded CI runner slows several
	// times: the race pass once took longer than the plain limit.
	executionSweepScaleInstrumentedMul = 4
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
	// executionMaintenancePackages is the size of the sweep whose fetches
	// TestExecutionRunSweepPacesFetchMaintenancePerRepository counts.
	executionMaintenancePackages = 12
	// executionMaintenancePaceSeconds is how often one repository's fetches
	// may run Git's automatic maintenance in one dispat process.
	executionMaintenancePaceSeconds = 60
	executionMaintenanceFetchVerb   = "fetch"
	executionMaintenanceVerb        = "maintenance"
	executionGitTraceChildSeparator = "/"
	// executionLargeDocumentEnvBytes is the size of a static environment
	// value every task of TestExecutionRunSweepCarriesTaskDocumentsAboveTheReplyCeiling
	// carries: its documents then pass the 64 KiB reply ceiling, while the
	// run's signed manifest bound (8 MiB by default) still holds them.
	executionLargeDocumentEnvBytes = 80 * 1024
	executionLargeDocumentPackages = 3
	executionLargeDocumentEnvName  = "LARGE_TASK_VALUE"
	executionLargeDocumentEnvByte  = "x"
	// executionLargeDocumentRunBound is the hard limit of that sweep: it
	// takes about two seconds, and a first node that refuses its own large
	// documents builds nothing and waits.
	executionLargeDocumentRunBound = 60 * time.Second
)

// executionGitTraceProcess is one Git process of a trace2 event file: the
// repository it ran in (its -C option) and its subcommand.
type executionGitTraceProcess struct {
	dir  string
	verb string
}

// parseExecutionGitTraceProcess reads the repository and the subcommand from
// a Git process's argv, past the -c and -C options.
func parseExecutionGitTraceProcess(argv []string) executionGitTraceProcess {
	var process executionGitTraceProcess
	for index := 1; index < len(argv); index++ {
		switch argv[index] {
		case "-c":
			index++
		case "-C":
			index++
			if index < len(argv) {
				process.dir = argv[index]
			}
		default:
			process.verb = argv[index]
			return process
		}
	}
	return process
}

// countFirstNodeFetchMaintenance reads a trace2 event file and counts, per
// repository the first node fetched into, its fetches and how many of them
// started Git's automatic maintenance as a child.
func countFirstNodeFetchMaintenance(t *testing.T, trace string) (fetches, maintained map[string]int) {
	t.Helper()
	data, err := os.ReadFile(trace)
	require.NoError(t, err)
	processes := map[string]executionGitTraceProcess{}
	children := map[string]executionGitTraceProcess{}
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var event struct {
			Event string   `json:"event"`
			SID   string   `json:"sid"`
			Argv  []string `json:"argv"`
		}
		if json.Unmarshal([]byte(line), &event) != nil || event.Event != "start" {
			continue
		}
		if strings.Contains(event.SID, executionGitTraceChildSeparator) {
			children[event.SID] = parseExecutionGitTraceProcess(event.Argv)
			continue
		}
		processes[event.SID] = parseExecutionGitTraceProcess(event.Argv)
	}
	fetches, maintained = map[string]int{}, map[string]int{}
	for _, process := range processes {
		if process.verb == executionMaintenanceFetchVerb {
			fetches[process.dir]++
		}
	}
	for sid, child := range children {
		parent, isKnown := processes[sid[:strings.LastIndex(sid, executionGitTraceChildSeparator)]]
		if isKnown && parent.verb == executionMaintenanceFetchVerb && child.verb == executionMaintenanceVerb {
			maintained[parent.dir]++
		}
	}
	return fetches, maintained
}

type executionSweepScaleMeasure struct {
	tasks          int
	seconds        float64
	gitPerTask     float64
	listingPerTask float64
	// trace is the first node's trace2 event file.
	trace string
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
	if harness.IsInstrumented() {
		bound *= executionSweepScaleInstrumentedMul
	}
	started := time.Now()
	res := rig.repo.StartReleaseEnv(rig.env("GIT_TRACE2_EVENT="+trace), "run", "tests", "--since", "all",
		"--distribution-mode", "compilation", "--return-endpoint", rig.returnURL).WaitForDiagnostic(bound, func() {
		t.Logf("the %d-package sweep did not finish within %s; %d of its tasks had run", packages, bound,
			len(rig.nodesByPackage()))
	})
	elapsed := time.Since(started).Seconds()
	require.Equal(t, 0, res.Code, "%d packages\nstdout:\n%s\nstderr:\n%s", packages, res.Stdout, res.Stderr)
	finished, isFinished := executionLine(res, "run finished")
	require.True(t, isFinished, "stdout:\n%s", res.Stdout)
	require.EqualValues(t, packages, finished["ran"])
	require.Len(t, rig.nodesByPackage(), packages, "every package ran once on a node")
	processes, listings := countFirstNodeGit(t, trace)
	return executionSweepScaleMeasure{tasks: packages, seconds: elapsed,
		gitPerTask: float64(processes) / float64(packages), listingPerTask: float64(listings) / float64(packages),
		trace: trace}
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
	// Every bound below is a cost of the first node's waiting as much as of
	// its work: a slow machine polls more often per task.
	timing := harness.TimingBounds(t)
	if !harness.IsTinyGo() {
		require.GreaterOrEqual(timing, float64(large.tasks)/large.seconds, executionSweepScaleMinimumTasksPerSecond,
			"the %d-task sweep took %.1f s", large.tasks, large.seconds)
	}
	require.LessOrEqual(timing, large.gitPerTask, float64(executionSweepScaleGitPerTaskBound),
		"Git processes per task at %d tasks", large.tasks)
	require.LessOrEqual(timing, large.listingPerTask, float64(executionSweepScaleListingPerTaskBound),
		"listings per task at %d tasks", large.tasks)
	require.LessOrEqual(timing, large.gitPerTask, small.gitPerTask*executionSweepScaleGrowthRatio,
		"Git processes per task grew from %.1f at %d tasks", small.gitPerTask, small.tasks)
	require.LessOrEqual(timing, large.listingPerTask, small.listingPerTask*executionSweepScaleGrowthRatio,
		"listings per task grew from %.1f at %d tasks", small.listingPerTask, small.tasks)
}

// TestExecutionRunSweepPacesFetchMaintenancePerRepository: the first node of a
// sweep fetches into the same repositories many times. Git's automatic
// maintenance stays attached to a fetch but runs at most once per repository
// and minute in one process, so while the sweep lasts less than a minute no
// repository the first node fetched into has more than one fetch that
// started `git maintenance run`.
func TestExecutionRunSweepPacesFetchMaintenancePerRepository(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the distributed durable node-slot backend is not available on Windows")
	}
	measure := measureExecutionSweepScale(t, executionMaintenancePackages)
	require.Less(t, measure.seconds, float64(executionMaintenancePaceSeconds), "the sweep fits in one pace interval")
	fetches, maintained := countFirstNodeFetchMaintenance(t, measure.trace)
	t.Logf("fetches %v maintained %v", fetches, maintained)
	repeated := 0
	for dir, count := range fetches {
		if count > 1 {
			repeated++
		}
		require.LessOrEqual(t, maintained[dir], 1, "%s: %d fetches", dir, count)
	}
	require.Positive(t, repeated, "the first node fetched into a repository more than once: %v", fetches)
	require.NotEmpty(t, maintained, "a first fetch keeps the automatic maintenance: %v", fetches)
}

// TestExecutionRunSweepCarriesTaskDocumentsAboveTheReplyCeiling: every task
// of a compilation sweep carries an 80 KiB static environment value, so each
// task's prepared carrier and assignment are larger than the 64 KiB reply
// ceiling. The first node reads them back under the manifest bound the run
// signed, as it wrote them: every task runs on the node with the whole value
// and the sweep succeeds.
func TestExecutionRunSweepCarriesTaskDocumentsAboveTheReplyCeiling(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the distributed durable node-slot backend is not available on Windows")
	}
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	value := strings.Repeat(executionLargeDocumentEnvByte, executionLargeDocumentEnvBytes)
	cfg := libsConfig(echoBuild, executionLargeDocumentPackages)
	cfg.Env = map[string]string{executionLargeDocumentEnvName: value}
	cfg.Scripts["tests"] = models.Script{`[ "${#` + executionLargeDocumentEnvName + `}" -eq ` +
		strconv.Itoa(executionLargeDocumentEnvBytes) + ` ] && ` + executionRecordingScript}
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
		Workers:  []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30}}
	executionSweepPinnedToWorkers(&cfg)
	names := packageNames(executionLargeDocumentPackages, executionSweepScalePackagePrefix)
	seedIndependentPackages(repo, names)
	repo.WriteConfigModel(cfg)
	repo.Commit("chore: give every task a large environment")
	rig := newExecutionRigOver(t, repo, mailbox)
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 0)

	res := rig.repo.StartReleaseEnv(rig.env(), "run", "tests", "--since", "all", "--distribution-mode",
		"compilation", "--return-endpoint", rig.returnURL).WaitFor(executionLargeDocumentRunBound)

	worker.stop(t)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	nodes := rig.nodesByPackage()
	require.Len(t, nodes, executionLargeDocumentPackages, "every task ran with the whole value: %v", nodes)
	for _, name := range names {
		require.Equal(t, executionNode, nodes[name], "%s ran on the node", name)
	}
}
