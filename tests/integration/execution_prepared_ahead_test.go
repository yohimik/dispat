// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, the hand-off: the first node prepares a ready task's inputs before
// a node proposes it, so the first proposal of a task is accepted instead of
// being refused while its preparation event is signed.

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	executionPreparedAheadTaskCount = 6
	// executionPreparedAheadReleaseCount is the independent packages the
	// release case publishes.
	executionPreparedAheadReleaseCount = 3
	// executionPreparedAheadClaimsPerPackage is a package's build and the
	// first node's stage after it.
	executionPreparedAheadClaimsPerPackage = 2
	// executionPreparedAheadOneSlot and executionPreparedAheadTwoSlots are
	// the worker's slots in the release cases.
	executionPreparedAheadOneSlot      = 1
	executionPreparedAheadTwoSlots     = 2
	executionPreparedAheadFailScript   = `[ "$DISPAT_PACKAGE" != core ]`
	executionPreparedAheadMessage      = "a ready task's inputs were prepared before its first proposal"
	executionPreparationStartedMessage = "the first node prepares ready tasks ahead once no native writer can " +
		"still write what they read"
	executionPreparationHeldField = "heldByWriters"
	// executionPreparedAheadIncludedPattern is a commit.include pattern, which
	// the ahead preparation takes to name the whole repository.
	executionPreparedAheadIncludedPattern = "*.lock"
	// executionPreparedAheadIncludedFolder is a commit.include folder that
	// holds no package's folder.
	executionPreparedAheadIncludedFolder = "shared"
	// executionPreparedAheadIncludedFile is a commit.include file inside
	// another package's folder.
	executionPreparedAheadIncludedFile = "packages/lib1/generated.lock"
	// executionPreparedAheadGateCount is the tasks of the gated sweep, and
	// executionPreparedAheadGatedTask the one behind the gate.
	executionPreparedAheadGateCount = 3
	executionPreparedAheadGatedTask = "app:run"
	// executionPreparedAheadOrdinaryGateCount is the gated sweep's tasks no
	// continuation can claim: core and solo, ready at the start.
	executionPreparedAheadOrdinaryGateCount = 2
	executionPreparedAheadGateWait          = 30 * time.Second
	executionPreparedAheadGatePoll          = 50 * time.Millisecond
	executionPreparedAheadGateFileMode      = 0o600
	// executionPreparedAheadNestedPath is a package folder inside lib0's.
	executionPreparedAheadNestedPath = "packages/lib0/plugin"
)

// executionPreparedAheadRun runs a compilation sweep of independent tasks on
// the named one-slot workers and returns the signed ledger counts and the
// claim proposals the workers logged.
func executionPreparedAheadRun(t *testing.T, workers []string) (map[string]int, harness.RunResult,
	executionPreparedAheadProposals) {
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
	var proposals executionPreparedAheadProposals
	for _, reply := range replies {
		proposals.add(reply)
	}
	counts, _ := pinnedLedgerCounts(t, rig.mailbox)
	return counts, res, proposals
}

// executionPreparedAheadProposals counts how the workers claimed their
// tasks: ordinary proposals, and continuations the first node granted with
// the Result before them. Either is a task's one proposal.
type executionPreparedAheadProposals struct {
	ordinary, continuations int
}

func (p *executionPreparedAheadProposals) add(reply harness.RunResult) {
	log := reply.Stdout + reply.Stderr
	p.ordinary += strings.Count(log, pinnedClaimProposedMessage)
	p.ordinary += strings.Count(log, executionHeldAheadClaimProposedMessage)
	p.continuations += strings.Count(log, leaseHandoverGrantedOutcome)
}

func (p executionPreparedAheadProposals) total() int {
	return p.ordinary + p.continuations
}

// TestExecutionPreparedAheadClaimsEachTaskWithOneProposal: in a compilation
// sweep of six independent tasks, one one-slot worker claims each task with
// one proposal, an ordinary one or the continuation that travels with its
// previous task's Result, and every proposal is accepted; with two one-slot workers the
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
		require.GreaterOrEqual(t, proposals.total(), counts[pickupFailoverClaimKind],
			"every claim was proposed: %+v %+v", proposals, counts)
		require.GreaterOrEqual(t, proposals.ordinary, 1, "the first task has no Result to travel with")
		// A proposal the first node's own events made stale, or a
		// continuation refused after the answer hold, costs another one.
		timing := harness.TimingBounds(t)
		require.Equal(timing, counts[pickupFailoverClaimKind], proposals.total(),
			"every task is claimed with one proposal, accepted: %+v %+v", proposals, counts)
		require.Zero(timing, counts[pinnedClaimRefusedKind])
	})
	t.Run("two nodes", func(t *testing.T) {
		counts, res, proposals := executionPreparedAheadRun(t, []string{executionNode, executionSecondNode})
		require.Equal(t, executionPreparedAheadTaskCount, counts[pickupFailoverClaimKind])
		require.Equal(t, executionPreparedAheadTaskCount, counts[pinnedFrameReadyKind])
		t.Logf("%+v proposals for %d claims", proposals, counts[pickupFailoverClaimKind])
		require.Equal(t, executionPreparedAheadTaskCount,
			strings.Count(res.Stdout+res.Stderr, executionPreparedAheadMessage), "every task is prepared ahead")
	})
}

// executionPreparedAheadRelease runs a compilation release of independent
// packages whose builds run on one one-slot worker, with adjust applied to the
// configuration first, and returns the release, the worker's output and the
// signed ledger counts.
func executionPreparedAheadRelease(t *testing.T, adjust func(*models.File)) (harness.RunResult, harness.RunResult,
	map[string]int) {
	t.Helper()
	return executionPreparedAheadReleaseOn(t, executionPreparedAheadReleaseRun{adjust: adjust,
		slots: executionPreparedAheadOneSlot})
}

// executionPreparedAheadReleaseRun is how a prepared-ahead release runs:
// the configuration change and the worker's slots.
type executionPreparedAheadReleaseRun struct {
	adjust func(*models.File)
	slots  int
}

// executionPreparedAheadReleaseOn runs the prepared-ahead release as run
// says.
func executionPreparedAheadReleaseOn(t *testing.T, run executionPreparedAheadReleaseRun) (harness.RunResult,
	harness.RunResult, map[string]int) {
	t.Helper()
	adjust := run.adjust
	names := packageNames(executionPreparedAheadReleaseCount, "lib")
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	cfg := libsConfig(echoBuild, executionPreparedAheadReleaseCount)
	cfg.LogLevel = "debug"
	cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyOrchestrator}
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
		Workers:  []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30}}
	if adjust != nil {
		adjust(&cfg)
	}
	seedIndependentPackages(repo, names)
	repo.WriteFile(".gitignore", "/coverage/\n")
	repo.WriteConfigModel(cfg)
	repo.Commit("chore: configure the prepared-ahead release")
	rig := newExecutionRigOver(t, repo, mailbox)
	node := executionWorkerConfig(rig.mailbox, func(settings *models.ExecutionConfig) {
		settings.Concurrency = models.Int(run.slots)
	})
	node.LogLevel = "debug"
	worker := rig.startWorker(node, 0)
	res := rig.repo.CommandEnv(rig.env(), "release", "--return-endpoint", rig.returnURL,
		"--distribution-mode", "compilation")
	reply := worker.stop(t)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	require.Len(t, rig.repo.TagList(), executionPreparedAheadReleaseCount, "every package released")
	counts, _ := pinnedLedgerCounts(t, rig.mailbox)
	return res, reply, counts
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
	res, reply, counts := executionPreparedAheadRelease(t, nil)
	require.Equal(t, executionPreparedAheadReleaseCount,
		strings.Count(res.Stdout+res.Stderr, executionPreparedAheadMessage), "every build is prepared ahead")
	var proposals executionPreparedAheadProposals
	proposals.add(reply)
	require.Equal(t, executionPreparedAheadClaimsPerPackage*executionPreparedAheadReleaseCount,
		counts[pickupFailoverClaimKind], "each build and the stage after it is claimed once: %+v", counts)
	require.GreaterOrEqual(t, proposals.total(), executionPreparedAheadReleaseCount,
		"every build was proposed: %+v", proposals)
	// The first node's version, publication and record events move the
	// ledger while the worker proposes, and a slow machine lets them make a
	// proposal stale, which costs another one.
	timing := harness.TimingBounds(t)
	require.Equal(timing, executionPreparedAheadReleaseCount, proposals.total(),
		"the worker claims each build with one proposal: %+v %+v", proposals, counts)
	require.Zero(timing, counts[pinnedClaimRefusedKind], "no proposal is refused")
}

// TestExecutionReleaseBuildCarriesTheNextBuild: in a compilation release of
// independent packages, a build's package settlement makes ready only its
// package's next stage, which the first node runs; that stage does not
// count as the one task made ready, so the worker's continuation of the
// finished build names its share, the next ready build, and the first node
// admits it in the settlement transaction. The one-slot worker may also
// claim a build ahead. Each build gets one proposal in the timing gate,
// none is refused, and every package releases. The two-slot case continues
// to require a continuation.
func TestExecutionReleaseBuildCarriesTheNextBuild(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the durable distributed node-slot backend is unavailable on Windows")
	}
	for _, slots := range []int{executionPreparedAheadOneSlot, executionPreparedAheadTwoSlots} {
		t.Run(fmt.Sprintf("%d slots", slots), func(t *testing.T) {
			var reply harness.RunResult
			var counts map[string]int
			isOneSlot := slots == executionPreparedAheadOneSlot
			if isOneSlot {
				reply, counts = executionReleaseWithPickupRoutes(t)
			} else {
				_, reply, counts = executionPreparedAheadReleaseOn(t, executionPreparedAheadReleaseRun{slots: slots})
			}
			var proposals executionPreparedAheadProposals
			proposals.add(reply)
			t.Logf("%+v proposals, ledger %+v", proposals, counts)
			require.Equal(t, executionPreparedAheadClaimsPerPackage*executionPreparedAheadReleaseCount,
				counts[pickupFailoverClaimKind], "each build and the stage after it is claimed once")
			// A continuation goes out only while every slot is in use and is
			// granted only before the answer hold ends; one that is refused,
			// or a slot that frees meanwhile, costs another proposal.
			timing := harness.TimingBounds(t)
			require.Equal(timing, executionPreparedAheadReleaseCount, proposals.total(),
				"each build is claimed with one proposal")
			if !isOneSlot {
				require.NotZero(timing, proposals.continuations, "a finished build carries the next one")
			}
			require.Zero(timing, counts[pinnedClaimRefusedKind], "no proposal is refused")
		})
	}
}

// executionPreparedAheadHeldBuilds is how many tasks the first node's start
// line says native writers hold back from ahead preparation.
func executionPreparedAheadHeldBuilds(t *testing.T, res harness.RunResult) int {
	t.Helper()
	started, ok := executionLine(res, executionPreparationStartedMessage)
	require.True(t, ok, "the first node logs how it prepares ready tasks\nstdout:\n%s", res.Stdout)
	held, ok := started[executionPreparationHeldField].(float64)
	require.True(t, ok, "%+v", started)
	return int(held)
}

// TestExecutionPreparedAheadWaitsForWritersOfTheIncludedPaths: a build's
// inputs are also compared over the commit.include paths, less the folders
// of the packages it was not built from (§28.6). In a compilation release of
// independent packages, an included file inside another package's folder is
// written by that package's version, publication and record steps: the first
// node's start line counts builds held back from ahead preparation, and every
// package is still released. An included pattern, taken to name the whole
// repository, and an included folder beside the packages hold no build back,
// since the other packages' steps write only their own folders: every build
// is prepared ahead and proposed once.
func TestExecutionPreparedAheadWaitsForWritersOfTheIncludedPaths(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the durable distributed node-slot backend is unavailable on Windows")
	}
	cases := []struct {
		name    string
		include string
		isHeld  bool
	}{
		{name: "a file inside another package's folder", include: executionPreparedAheadIncludedFile, isHeld: true},
		{name: "a pattern", include: executionPreparedAheadIncludedPattern, isHeld: false},
		{name: "a folder beside the packages", include: executionPreparedAheadIncludedFolder, isHeld: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, reply, counts := executionPreparedAheadRelease(t, func(cfg *models.File) {
				cfg.Commit = &models.CommitConfig{Include: []string{tc.include}}
			})
			prepared := strings.Count(res.Stdout+res.Stderr, executionPreparedAheadMessage)
			var proposals executionPreparedAheadProposals
			proposals.add(reply)
			held := executionPreparedAheadHeldBuilds(t, res)
			t.Logf("held %d, prepared ahead %d, proposals %+v, ledger %+v", held, prepared, proposals, counts)
			if !tc.isHeld {
				require.Zero(t, held, "no build is held back")
				require.Equal(t, executionPreparedAheadReleaseCount, prepared, "every build is prepared ahead")
				require.GreaterOrEqual(t, proposals.total(), executionPreparedAheadReleaseCount,
					"every build was proposed: %+v", proposals)
				require.Equal(harness.TimingBounds(t), executionPreparedAheadReleaseCount, proposals.total(),
					"the worker claims each build with one proposal: %+v", proposals)
				return
			}
			require.NotZero(t, held, "builds are held back by the other packages' steps")
		})
	}
}

// executionPreparedAheadTaskPrepared reports whether the first node's output
// says it prepared task ahead.
func executionPreparedAheadTaskPrepared(started *harness.Proc, task string) bool {
	stdout, stderr := started.CapturedOutput()
	for _, event := range executionEvents(harness.RunResult{Stdout: stdout, Stderr: stderr}) {
		if event.Str("message") == executionPreparedAheadMessage && event.Str("task") == task {
			return true
		}
	}
	return false
}

// TestExecutionPreparedAheadReachesAConsumerPastAPackageWithoutTheScript: in
// a compilation sweep, `mid` has no script of the swept name, so it is a gate
// with no task of its own between `core` and `app`. The one one-slot worker
// runs `core`, then `solo`, which waits until the test releases it. While
// `solo` runs, `core`'s end makes `app` ready through the gate, and the first
// node prepares it before the worker could propose it: the worker claims
// each of its three tasks with one proposal, `app` possibly with the
// continuation that travels with `solo`'s Result, and none is refused.
func TestExecutionPreparedAheadReachesAConsumerPastAPackageWithoutTheScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the durable distributed node-slot backend is unavailable on Windows")
	}
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	release := filepath.Join(t.TempDir(), "solo-may-end")
	cfg := libsConfig(echoBuild, executionPreparedAheadGateCount)
	cfg.LogLevel = "debug"
	tests := executionRecordingScript + ` && { [ "$DISPAT_PACKAGE" != solo ] || { ` +
		lockLossWait("[ -f "+harness.ShQuote(release)+" ]") + "; }; }"
	cfg.Spaces = map[string]models.SpaceConfig{
		"libs": {Path: models.PathList{"packages/libs"}, Flow: buildPublish(),
			Scripts: map[string]models.Script{"tests": {tests}}},
		"gates": {Path: models.PathList{"packages/gates"}, Flow: buildPublish()},
	}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "mid", Provider: "core"},
		{Consumer: "app", Provider: "mid"}}
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
		Workers:  []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30}}
	executionSweepPinnedToWorkers(&cfg)
	for _, name := range []string{"core", "app", "solo"} {
		repo.SeedPackage("packages/libs", name)
	}
	repo.SeedPackage("packages/gates", "mid")
	repo.WriteFile(".gitignore", "/coverage/\n")
	repo.WriteConfigModel(cfg)
	repo.Commit("feat(core,mid,app,solo): bootstrap a chain through a gate")
	rig := newExecutionRigOver(t, repo, mailbox)
	node := executionWorkerConfig(rig.mailbox, func(settings *models.ExecutionConfig) {
		settings.Concurrency = models.Int(1)
	})
	node.LogLevel = "debug"
	worker := rig.startWorker(node, 0)

	started := rig.repo.StartReleaseEnv(rig.env(), "run", "tests", "--since", "all",
		"--return-endpoint", rig.returnURL, "--distribution-mode", "compilation")
	isPreparedWhileBusy := assert.Eventually(t, func() bool {
		return executionPreparedAheadTaskPrepared(started, executionPreparedAheadGatedTask)
	}, executionPreparedAheadGateWait, executionPreparedAheadGatePoll, "app is prepared while solo still runs")
	require.NoError(t, os.WriteFile(release, nil, executionPreparedAheadGateFileMode))
	res := started.Wait()

	reply := worker.stop(t)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	require.True(t, isPreparedWhileBusy)
	require.Equal(t, map[string]string{"core": executionNode, "app": executionNode, "solo": executionNode},
		rig.nodesByPackage(), "mid has nothing to run")
	var proposals executionPreparedAheadProposals
	proposals.add(reply)
	counts, _ := pinnedLedgerCounts(t, rig.mailbox)
	require.GreaterOrEqual(t, proposals.total(), executionPreparedAheadGateCount,
		"every task was proposed: %+v %+v", proposals, counts)
	require.GreaterOrEqual(t, proposals.ordinary, executionPreparedAheadOrdinaryGateCount,
		"core starts the run and solo is ready before core ends, so both are ordinary proposals")
	timing := harness.TimingBounds(t)
	require.Equal(timing, executionPreparedAheadGateCount, proposals.total(),
		"the worker claims each task with one proposal: %+v %+v", proposals, counts)
	require.Zero(timing, counts[pinnedClaimRefusedKind], "no proposal is refused")
}

// TestExecutionPreparedAheadHoldsBuildsBackAcrossNestedFolders: a package's
// folder can hold another package's folder, and a package at the repository
// root holds every folder. Its inputs are compared over its folder, so the
// version, publication and record steps of a package inside it write what
// its build reads, and its own steps write what the inner package's build
// reads. In a compilation release of such a layout the first node's start
// line counts builds held back from ahead preparation, and the release
// publishes every package, as it does on one machine.
func TestExecutionPreparedAheadHoldsBuildsBackAcrossNestedFolders(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the durable distributed node-slot backend is unavailable on Windows")
	}
	cases := []struct {
		name   string
		layout func(*harness.Repo, *models.File)
		tags   []string
	}{
		{name: "a repository package beside a space", tags: []string{"app@0.1.0", "lib0@0.1.0", "lib1@0.1.0"},
			layout: func(repo *harness.Repo, cfg *models.File) {
				cfg.Packages = rootPackageConfig(".").Packages
				repo.WriteFile("README.md", "the repository\n")
			}},
		{name: "a package nested in another's folder", tags: []string{"lib0@0.1.0", "lib1@0.1.0", "plugin@0.1.0"},
			layout: func(repo *harness.Repo, cfg *models.File) {
				cfg.Packages = map[string]models.PackageConfig{
					"plugin": {Path: executionPreparedAheadNestedPath, Flow: buildPublish()}}
				repo.SeedPackage("packages/lib0", "plugin")
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			repo := harness.New(t)
			mailbox := executionMailbox(t)
			cfg := libsConfig(echoBuild, executionPreparedAheadReleaseCount)
			cfg.LogLevel = "debug"
			cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyOrchestrator}
			cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
				Workers:  []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
				Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30}}
			repo.WriteFile(".gitignore", "/coverage/\n")
			repo.SeedPackage("packages", "lib0")
			repo.SeedPackage("packages", "lib1")
			tc.layout(repo, &cfg)
			repo.WriteConfigModel(cfg)
			repo.Commit("feat: bootstrap packages in nested folders")
			rig := newExecutionRigOver(t, repo, mailbox)
			worker := rig.startWorker(executionWorkerConfig(rig.mailbox, func(settings *models.ExecutionConfig) {
				settings.Concurrency = models.Int(1)
			}), 0)

			res := rig.repo.CommandEnv(rig.env(), "release", "--return-endpoint", rig.returnURL,
				"--distribution-mode", "compilation")

			worker.stop(t)
			require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			require.Equal(t, tc.tags, repo.TagList())
			require.NotZero(t, executionPreparedAheadHeldBuilds(t, res),
				"the steps of the outer package and of the inner one write what the other's build reads")
		})
	}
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
