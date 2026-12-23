// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, the first pickup: how soon a run of many short tasks starts work.
//
// The first proposal of every task is refused as not ready while the first
// node signs the task's prepared inputs. A node that then proposed its next
// unprepared task walked its whole share of the frontier, one refused
// proposal per poll, before its first claim. Sixteen zero-length tasks on two
// one-slot workers show it: the nodes' trace lines count every claim
// exchange of the return channel.

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	executionFirstPickupTaskCount = 16
	// executionFirstPickupBound is the longest from the start of the sweep
	// to the start of its first task command: preflight, initialization and
	// two claim round trips, with room for a loaded machine. A node walking
	// its eight tasks one poll each took about 2.6 s more than that.
	executionFirstPickupBound = 3 * time.Second
	// executionFirstPickupProposalsBeforeClaim is the most claim proposals a
	// node may send before its first accepted claim. The first proposal of a
	// task is refused while the first node signs its prepared inputs, and a
	// proposal is refused as stale whenever the other node's proposal moved
	// the ledger first; a node retries the same task each time. Walking the
	// frontier instead cost 17 to 19 proposals here.
	executionFirstPickupProposalsBeforeClaim = 6
	// executionFirstPickupProposalsPerTask bounds the claim proposals of the
	// whole run per task, for the same refusals.
	executionFirstPickupProposalsPerTask = 5
	executionClaimPath                   = "/dispat/choreography/v1/claim"
	executionFirstPickupMark             = "pickup-start"
	// executionLongestPathChainHead heads the chain of three tasks in
	// TestExecutionNodeProposesTheTaskWithTheMostWorkBehindItFirst; its name
	// sorts after the two tasks nothing waits for.
	executionLongestPathChainHead = "z0"
	// executionChainsFirstNode sorts before both workers, so in the signed
	// membership the first node, which runs no task here, is rank 0.
	executionChainsFirstNode = "a-first"
	// executionChainsHead heads the chain of four in
	// TestExecutionExecutorsStartTheLongestChainFirst; its name sorts last.
	executionChainsHead = "z0"
	// executionChainsHoldScript holds every task long enough that both
	// workers make their first proposal while all five chain heads and free
	// tasks are still ready.
	executionChainsHoldScript = "sleep 1"
)

// The lease hand-over's outcomes in a node's log. They are read here and in
// execution_prepared_ahead_test.go, which also build on Windows, where
// execution_lease_handover_test.go does not.
const (
	leaseHandoverGrantedOutcome = `"outcome":"granted"`
	leaseHandoverRefusedOutcome = `"outcome":"refused"`
)

// The skew sweep: two long tasks whose names sort first and short tasks
// after them, on two one-slot workers. Every task records its start and end
// with nanoseconds, which the scenario reads back.
const (
	executionSkewLongCount  = 2
	executionSkewShortCount = 14
	executionSkewLongPrefix = "a"
	executionSkewShortName  = "s"
	executionSkewStartMark  = "skew-start"
	executionSkewEndMark    = "skew-end"
	// executionSkewTaskScript holds a long task 3 s and a short one 0.2 s.
	executionSkewTaskScript = `printf '%s %s %s\n' ` + executionSkewStartMark +
		` "$DISPAT_PACKAGE" "$(date +%s.%N)" >> "$DISPAT_IT_EXECUTION_LOG" && ` +
		`case "$DISPAT_PACKAGE" in ` + executionSkewLongPrefix + `*) sleep 3 ;; *) sleep 0.2 ;; esac && ` +
		`printf '%s %s %s\n' ` + executionSkewEndMark +
		` "$DISPAT_PACKAGE" "$(date +%s.%N)" >> "$DISPAT_IT_EXECUTION_LOG"`
	// executionSkewShortsEndedBound is the most short tasks that may end
	// before the second long task starts. The second worker takes the middle
	// of the queue twice, while the first worker's long task is no older than
	// its own previous task, and then the head; two more for a loaded
	// machine. A share kept for the busy first worker let nine to fourteen
	// end first.
	executionSkewShortsEndedBound = 4
	// executionSkewRefusedBound is the most continuations the first node may
	// refuse in the run. The share tolerates a feed one claim behind, so the
	// two workers rarely name one task: one to five refusals were measured.
	// A share that left out every worker without room made both name the
	// head in turn and refused nine to thirteen of fifteen.
	executionSkewRefusedBound = 7
)

// executionLongestPathPackages are the sweep's packages: two that nothing
// waits for, then a chain z0 <- z1 <- z2.
var executionLongestPathPackages = []string{"a0", "a1", executionLongestPathChainHead, "z1", "z2"}

// executionChainsPackages are three tasks nothing waits for, a chain
// m0 <- m1 and a chain z0 <- z1 <- z2 <- z3.
var executionChainsPackages = []string{"a0", "a1", "a2", "m0", "m1", executionChainsHead, "z1", "z2", "z3"}

// TestExecutionFirstPickupDoesNotWalkTheFrontier: with sixteen zero-length
// tasks on two one-slot workers, the first task command starts within
// executionFirstPickupBound of the sweep's start, no worker sends more than
// executionFirstPickupProposalsBeforeClaim claim proposals before its first
// accepted claim, and the run sends at most
// executionFirstPickupProposalsPerTask proposals per task.
func TestExecutionFirstPickupDoesNotWalkTheFrontier(t *testing.T) {
	skipWithoutNanosecondDate(t)
	names := packageNames(executionFirstPickupTaskCount, "task")
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	cfg := libsConfig(echoBuild, executionFirstPickupTaskCount)
	cfg.Scripts["tests"] = models.Script{`printf '%s %s %s\n' ` + executionFirstPickupMark +
		` "$DISPAT_PACKAGE" "$(date +%s.%N)" >> "$DISPAT_IT_EXECUTION_LOG"`}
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
	repo.WriteFile(".gitignore", "/coverage/\n")
	repo.WriteConfigModel(cfg)
	repo.Commit("chore: the first pickup fixture")
	rig := newExecutionRigOver(t, repo, mailbox)
	workers := make([]*executionWorker, 0, 2)
	for _, name := range []string{executionNode, executionSecondNode} {
		node := executionWorkerConfig(rig.mailbox, func(settings *models.ExecutionConfig) {
			settings.Name = name
			settings.Concurrency = models.Int(1)
		})
		node.LogLevel = "trace"
		workers = append(workers, rig.startWorker(node, 0))
	}

	started := time.Now()
	res := rig.sweep(nil)
	replies := stopAll(t, workers)

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	var first time.Time
	starts := 0
	for _, run := range rig.runs() {
		if run.Node != executionFirstPickupMark {
			continue
		}
		seconds, err := strconv.ParseFloat(run.Dir, 64)
		require.NoError(t, err)
		at := time.Unix(0, int64(seconds*float64(time.Second)))
		if first.IsZero() || at.Before(first) {
			first = at
		}
		starts++
	}
	require.Equal(t, executionFirstPickupTaskCount, starts, "every task ran once")
	timing := harness.TimingBounds(t)
	t.Logf("first task started %s after the sweep", first.Sub(started))
	assert.LessOrEqual(timing, first.Sub(started), executionFirstPickupBound)
	proposals := 0
	for index, reply := range replies {
		before, total := executionClaimProposals(reply)
		t.Logf("node %d: %d claim proposals before its first claim, %d in all", index, before, total)
		assert.LessOrEqual(timing, before, executionFirstPickupProposalsBeforeClaim,
			"node %d walked its frontier before its first claim", index)
		proposals += total
	}
	assert.Positive(t, proposals, "the nodes traced their claim exchanges")
	assert.LessOrEqual(timing, proposals, executionFirstPickupProposalsPerTask*executionFirstPickupTaskCount)
}

// TestExecutionSecondLongTaskStartsWhileTheFirstRuns: in a compilation
// sweep on two one-slot workers, two 3-second tasks sort before fourteen
// 0.2-second ones. The first worker runs the first long task; once the
// second worker has finished two short tasks while that long task ran, its
// share leaves the first worker out, and it starts the second long task
// before the first ends, with few continuations refused. A share taken
// among both workers kept the head for the busy one, and the second worker
// ran most short tasks first.
func TestExecutionSecondLongTaskStartsWhileTheFirstRuns(t *testing.T) {
	skipWithoutNanosecondDate(t)
	longs := packageNames(executionSkewLongCount, executionSkewLongPrefix)
	names := append(slices.Clone(longs), packageNames(executionSkewShortCount, executionSkewShortName)...)
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	cfg := libsConfig(echoBuild, len(names))
	cfg.Scripts["tests"] = models.Script{executionSkewTaskScript}
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
		Workers: []models.ExecutionWorkerConfig{
			{Name: executionNode, Endpoint: "file://" + mailbox},
			{Name: executionSecondNode, Endpoint: "file://" + mailbox},
		},
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30}}
	executionSweepPinnedToWorkers(&cfg)
	seedIndependentPackages(repo, names)
	repo.WriteFile(".gitignore", "/coverage/\n")
	repo.WriteConfigModel(cfg)
	repo.Commit("chore: the skew fixture")
	rig := newExecutionRigOver(t, repo, mailbox)
	workers := make([]*executionWorker, 0, 2)
	for _, name := range []string{executionNode, executionSecondNode} {
		workers = append(workers, rig.startWorker(executionWorkerConfig(rig.mailbox,
			func(settings *models.ExecutionConfig) {
				settings.Name = name
				settings.Concurrency = models.Int(1)
			}), 0))
	}

	res := rig.sweep(nil, "--distribution-mode", "compilation")

	replies := stopAll(t, workers)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s\nnodes:\n%s\n%s", res.Stdout, res.Stderr,
		replies[0].Stdout, replies[1].Stdout)
	starts := executionSkewTimes(t, rig.runs(), executionSkewStartMark)
	ends := executionSkewTimes(t, rig.runs(), executionSkewEndMark)
	require.Len(t, starts, len(names), "every task ran once")
	require.Len(t, ends, len(names), "every task ended once")
	first, second := longs[0], longs[1]
	if starts[second].Before(starts[first]) {
		first, second = second, first
	}
	shortsEnded := 0
	for name, end := range ends {
		if !slices.Contains(longs, name) && end.Before(starts[second]) {
			shortsEnded++
		}
	}
	nodes := replies[0].Stdout + replies[0].Stderr + replies[1].Stdout + replies[1].Stderr
	refused := strings.Count(nodes, leaseHandoverRefusedOutcome)
	t.Logf("second long task started %s after the first; %d short tasks ended before it; "+
		"%d continuations granted, %d refused", starts[second].Sub(starts[first]), shortsEnded,
		strings.Count(nodes, leaseHandoverGrantedOutcome), refused)
	assert.True(t, starts[second].Before(ends[first]), "the second long task starts while the first runs")
	assert.LessOrEqual(harness.TimingBounds(t), shortsEnded, executionSkewShortsEndedBound)
	assert.LessOrEqual(harness.TimingBounds(t), refused, executionSkewRefusedBound, "few continuations are refused")
}

// The chains-at-the-limit sweep: a chain of five and a chain of three, each
// task held executionLimitChainsHoldScript, beside six tasks nothing waits
// for. The two workers carry the chains, so the free tasks stay prepared and
// unclaimed and fill the first node's preparation limit while both run.
const (
	executionLimitChainsHoldScript = "sleep 0.3"
	// executionLimitChainsShareRefusedBound is the most continuations the
	// first node may refuse in the run: a worker whose chain ended names its
	// share of the free tasks, which a feed one claim behind can make
	// another worker's. None may name a chain's next task: where its
	// settlement did not prepare that task at the filled limit, the
	// continuation was refused not-ready, once or twice a run.
	executionLimitChainsShareRefusedBound = 1
	executionLimitChainsTaskSuffix        = ":run\""
	executionLimitChainsTaskField         = `"task":"`
)

// executionLimitChainsPackages are a chain a0 <- ... <- a4, a chain b0 <- b1
// <- b2 and six free tasks. The free tasks sort last, so the first node
// prepares the chain heads first, as the benchmark's cell names its tasks.
var executionLimitChainsPackages = []string{"a0", "a1", "a2", "a3", "a4", "b0", "b1", "b2",
	"z0", "z1", "z2", "z3", "z4", "z5"}

// executionLimitChainsSuccessors are the chain tasks a settlement makes ready.
var executionLimitChainsSuccessors = []string{"a1", "a2", "a3", "a4", "b1", "b2"}

// TestExecutionChainContinuationsAreGrantedAtThePreparationLimit: in a
// compilation sweep on two one-slot workers, the workers carry a chain of five
// and a chain of three from one task to the next by continuations while six
// free tasks, prepared and unclaimed, fill the first node's preparation limit.
// Each settlement still prepares the one task it makes ready, so no
// continuation that names a chain's next task is refused.
func TestExecutionChainContinuationsAreGrantedAtThePreparationLimit(t *testing.T) {
	skipDistributedModeOnWindows(t)
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	cfg := libsConfig(echoBuild, len(executionLimitChainsPackages))
	cfg.Scripts["tests"] = models.Script{executionRecordingScript, executionLimitChainsHoldScript}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "a1", Provider: "a0"},
		{Consumer: "a2", Provider: "a1"}, {Consumer: "a3", Provider: "a2"}, {Consumer: "a4", Provider: "a3"},
		{Consumer: "b1", Provider: "b0"}, {Consumer: "b2", Provider: "b1"}}
	// One slot on the first node, as in the benchmark's chains cell: the
	// limit is then the three slots plus one, which the free tasks fill.
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv, Concurrency: models.Int(1),
		Workers: []models.ExecutionWorkerConfig{
			{Name: executionNode, Endpoint: "file://" + mailbox},
			{Name: executionSecondNode, Endpoint: "file://" + mailbox},
		},
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30}}
	executionSweepPinnedToWorkers(&cfg)
	for _, name := range executionLimitChainsPackages {
		repo.SeedPackage("packages", name)
	}
	repo.WriteFile(".gitignore", "/coverage/\n")
	repo.WriteConfigModel(cfg)
	repo.Commit("feat(a0,a1,a2,a3,a4,b0,b1,b2,z0,z1,z2,z3,z4,z5): bootstrap free tasks and two chains")
	rig := newExecutionRigOver(t, repo, mailbox)
	workers := make([]*executionWorker, 0, 2)
	for _, name := range []string{executionNode, executionSecondNode} {
		workers = append(workers, rig.startWorker(executionWorkerConfig(rig.mailbox,
			func(settings *models.ExecutionConfig) {
				settings.Name = name
				settings.Concurrency = models.Int(1)
			}), 0))
	}

	res := rig.sweep(nil, "--distribution-mode", "compilation")

	replies := stopAll(t, workers)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s\nnodes:\n%s\n%s", res.Stdout, res.Stderr,
		replies[0].Stdout, replies[1].Stdout)
	require.Len(t, rig.runs(), len(executionLimitChainsPackages), "every task ran once")
	nodes := replies[0].Stdout + replies[0].Stderr + replies[1].Stdout + replies[1].Stderr
	refused := strings.Count(nodes, leaseHandoverRefusedOutcome)
	t.Logf("%d continuations granted, %d refused", strings.Count(nodes, leaseHandoverGrantedOutcome), refused)
	var successorsRefused []string
	for _, line := range strings.Split(nodes, "\n") {
		if !strings.Contains(line, leaseHandoverRefusedOutcome) {
			continue
		}
		t.Log(line)
		for _, successor := range executionLimitChainsSuccessors {
			if strings.Contains(line, executionLimitChainsTaskField+successor+executionLimitChainsTaskSuffix) {
				successorsRefused = append(successorsRefused, successor)
			}
		}
	}
	// The first node may hold a Result's answer only for a bounded time; a
	// settlement transaction that lands after it refuses the continuation
	// not-ready, which a slow machine makes common (§28.3).
	timing := harness.TimingBounds(t)
	assert.Empty(timing, successorsRefused, "a chain's next task is granted to its continuation")
	assert.LessOrEqual(timing, refused, executionLimitChainsShareRefusedBound)
}

// executionSkewTimes reads the time each package's command recorded with a
// mark, by package.
func executionSkewTimes(t *testing.T, runs []executionRun, mark string) map[string]time.Time {
	t.Helper()
	times := map[string]time.Time{}
	for _, run := range runs {
		if run.Node != mark {
			continue
		}
		seconds, err := strconv.ParseFloat(run.Dir, 64)
		require.NoError(t, err)
		_, isRecorded := times[run.Package]
		require.False(t, isRecorded, "%s recorded %s twice", run.Package, mark)
		times[run.Package] = time.Unix(0, int64(seconds*float64(time.Second)))
	}
	return times
}

// executionClaimProposals counts one node's claim exchanges before its first
// accepted claim and in all, from its trace lines.
func executionClaimProposals(res harness.RunResult) (int, int) {
	before, total := 0, 0
	isClaimed := false
	for _, event := range executionEvents(res) {
		switch event.Str("message") {
		case "task claimed":
			isClaimed = true
		case "return exchange":
			if event.Str("path") != executionClaimPath {
				continue
			}
			total++
			if !isClaimed {
				before++
			}
		}
	}
	return before, total
}

// TestExecutionNodeProposesTheTaskWithTheMostWorkBehindItFirst: an
// interpretation sweep signs no preparation event, so the one one-slot worker
// chooses among three tasks that are ready at once: `a0` and `a1`, which
// nothing waits for, and `z0`, which two tasks wait for in a chain. It
// proposes and claims `z0` first, although both other packages sort before
// it, and every task is claimed with one proposal.
func TestExecutionNodeProposesTheTaskWithTheMostWorkBehindItFirst(t *testing.T) {
	skipDistributedModeOnWindows(t)
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	cfg := libsConfig(echoBuild, len(executionLongestPathPackages))
	cfg.Scripts["tests"] = models.Script{executionRecordingScript}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "z1", Provider: executionLongestPathChainHead},
		{Consumer: "z2", Provider: "z1"}}
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv,
		Workers:  []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30}}
	executionSweepPinnedToWorkers(&cfg)
	for _, name := range executionLongestPathPackages {
		repo.SeedPackage("packages", name)
	}
	repo.WriteFile(".gitignore", "/coverage/\n")
	repo.WriteConfigModel(cfg)
	repo.Commit("feat(a0,a1,z0,z1,z2): bootstrap two free tasks and a chain")
	rig := newExecutionRigOver(t, repo, mailbox)
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox, func(settings *models.ExecutionConfig) {
		settings.Concurrency = models.Int(1)
	}), 0)

	res := rig.sweep(nil, "--distribution-mode", "interpretation")

	reply := worker.stop(t)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s\nnode:\n%s", res.Stdout, res.Stderr, reply.Stdout)
	claims := interpretationWorkerClaims(t, rig.mailbox)
	require.Len(t, claims, len(executionLongestPathPackages), "%+v", claims)
	order := make([]string, 0, len(claims))
	for _, claim := range claims {
		order = append(order, claim.Task)
	}
	t.Logf("claim order: %v", order)
	assert.Equal(t, executionLongestPathChainHead+":run", order[0], "the chain's head is claimed first: %v", order)
	assert.Equal(t, len(executionLongestPathPackages),
		strings.Count(reply.Stdout+reply.Stderr, pinnedClaimProposedMessage), "each task is proposed once")
}

// TestExecutionExecutorsStartTheLongestChainFirst: in an interpretation sweep
// (no preparation events, so every ready task is a candidate) on two
// one-slot workers, the first node is the first name of the signed membership
// but runs no task. The share is taken among a task's eligible executors, so
// the first worker proposes the head of the four-task chain at once: it is
// one of the first two claims. A share taken among the whole membership put
// both workers past the head, and the chain started after the free tasks.
func TestExecutionExecutorsStartTheLongestChainFirst(t *testing.T) {
	skipDistributedModeOnWindows(t)
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	cfg := libsConfig(echoBuild, len(executionChainsPackages))
	cfg.Scripts["tests"] = models.Script{executionRecordingScript, executionChainsHoldScript}
	cfg.Dependencies = []models.DependencyConfig{{Consumer: "m1", Provider: "m0"},
		{Consumer: "z1", Provider: executionChainsHead}, {Consumer: "z2", Provider: "z1"},
		{Consumer: "z3", Provider: "z2"}}
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv, Name: executionChainsFirstNode,
		Workers: []models.ExecutionWorkerConfig{
			{Name: executionNode, Endpoint: "file://" + mailbox},
			{Name: executionSecondNode, Endpoint: "file://" + mailbox},
		},
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30}}
	executionSweepPinnedToWorkers(&cfg)
	for _, name := range executionChainsPackages {
		repo.SeedPackage("packages", name)
	}
	repo.WriteFile(".gitignore", "/coverage/\n")
	repo.WriteConfigModel(cfg)
	repo.Commit("feat(a0,a1,a2,m0,m1,z0,z1,z2,z3): bootstrap free tasks and two chains")
	rig := newExecutionRigOver(t, repo, mailbox)
	workers := make([]*executionWorker, 0, 2)
	for _, name := range []string{executionNode, executionSecondNode} {
		workers = append(workers, rig.startWorker(executionWorkerConfig(rig.mailbox,
			func(settings *models.ExecutionConfig) {
				settings.Name = name
				settings.Concurrency = models.Int(1)
			}), 0))
	}

	res := rig.sweep(nil, "--distribution-mode", "interpretation")

	replies := stopAll(t, workers)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s\nnodes:\n%s\n%s", res.Stdout, res.Stderr,
		replies[0].Stdout, replies[1].Stdout)
	order := []string{}
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		if event.Kind == pickupFailoverClaimKind {
			order = append(order, event.Task)
		}
	}
	t.Logf("claim order: %v", order)
	require.Len(t, order, len(executionChainsPackages), "every task is claimed once")
	assert.Contains(t, order[:2], executionChainsHead+":run", "the longest chain starts first: %v", order)
}
