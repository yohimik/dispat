// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, the hand-off: how long a ready task waits for a node to claim it.
//
// A chain of three tasks alternates between the worker nodes and the first
// node: `core` runs on a worker, `api` on the first node and `web` on a
// worker again, so each hand-off crosses a node boundary and the node that
// picks up `web` has been waiting the whole time `api` ran. Every hand-off is
// the time from the end of one task's command to the start of the next one's.
// The node logs are read at trace, where every git command is one line, so
// the test also bounds what the waiting costs in listings of the mailbox.

import (
	"os/exec"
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
	// executionHandoffWaitSeconds is how long `api` runs on the first node
	// while both workers wait: long enough for a node with nothing to do to
	// back off well past the shortest poll interval.
	executionHandoffWaitSeconds = 6
	// executionHandoffBound is the longest a ready task may wait for its
	// claim, measured from the end of its predecessor's command to the start
	// of its own. It covers the result's return and admission, the claim and
	// the checkout, with room for a loaded machine.
	executionHandoffBound = time.Second
	// executionHandoffFirstNodeBound is the longest the first node may take
	// to claim the task that becomes ready for it: its picker wakes on the
	// event that readies the task, well inside the one-second fallback tick
	// it would otherwise wait for.
	executionHandoffFirstNodeBound = 600 * time.Millisecond
	// executionHandoffFirstNodeTask is the chain's task that runs on the
	// first node.
	executionHandoffFirstNodeTask = "api"
	// executionHandoffListingTicksBound is the most poll ticks that list the
	// mailbox one worker may make, from the mechanism rather than from a
	// measurement: the start-up window at the shortest interval
	// (executionHandoffStartupTicks), one back-off ramp from the shortest to
	// the longest interval (executionHandoffRampTicks) when the node starts
	// and again after each of the chain's tasks it could run, and one wake
	// when each of them ends. Signed events read through held requests list
	// nothing. Each tick lists two patterns, the node's assignments and its
	// slot notices.
	executionHandoffStartupTicks         = 12
	executionHandoffRampTicks            = 6
	executionHandoffListingsPerTick      = 2
	executionHandoffListingsPerNodeBound = executionHandoffListingsPerTick *
		(executionHandoffStartupTicks + executionHandoffRampTicks*(1+executionHandoffChainLength) +
			executionHandoffChainLength)
	executionHandoffChainLength = 3
	executionHandoffStartMark   = "handoff-start"
	executionHandoffEndMark     = "handoff-end"
)

// executionFrameOrderConsumers are the consumers of `core` in
// TestExecutionFirstNodeVersionsFramesReadyTogetherInPlanOrder, in plan order.
var executionFrameOrderConsumers = []string{"api", "cli", "ui", "web"}

// executionFrameOrderVersionedMessage is the line the first node logs when
// one package's version frame ends.
const executionFrameOrderVersionedMessage = "version succeeded"

// executionHandoffChain is the chain of the fixture: each package consumes
// the one before it, and the one in the middle runs on the first node.
var executionHandoffChain = []string{"core", "api", "web"}

// TestExecutionHandoffClaimsAReadyTaskWithoutPollBackoff: in a chain of three
// tasks that crosses from a worker to the first node and back, every
// hand-off completes within executionHandoffBound, although the worker that
// takes the last task waited executionHandoffWaitSeconds with nothing to do,
// and no worker lists the mailbox more than
// executionHandoffListingsPerNodeBound times: an event that offers it
// nothing is read from the run's feed, not from a listing.
func TestExecutionHandoffClaimsAReadyTaskWithoutPollBackoff(t *testing.T) {
	skipWithoutNanosecondDate(t)
	mark := func(name string) string {
		return `printf '%s %s %s\n' ` + name + ` "$DISPAT_PACKAGE" "$(date +%s.%N)" >> "$DISPAT_IT_EXECUTION_LOG"`
	}
	script := mark(executionHandoffStartMark) + ` && if [ "$DISPAT_PACKAGE" = api ]; then sleep ` +
		strconv.Itoa(executionHandoffWaitSeconds) + "; fi && " + mark(executionHandoffEndMark)
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	cfg := libsConfig(echoBuild, len(executionHandoffChain))
	cfg.Scripts["tests"] = models.Script{script}
	cfg.Dependencies = []models.DependencyConfig{
		{Consumer: "api", Provider: "core"},
		{Consumer: "web", Provider: "api"},
	}
	cfg.Execution = &models.ExecutionConfig{
		SecretEnv: executionSecretEnv,
		Workers: []models.ExecutionWorkerConfig{
			{Name: executionNode, Endpoint: "file://" + mailbox},
			{Name: executionSecondNode, Endpoint: "file://" + mailbox},
		},
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30},
	}
	executionSweepPinnedToWorkers(&cfg)
	pinPackages(map[string]*models.RunOnly{
		"api": placedOn(models.RunOnlyOrchestrator, models.RunOnlyOrchestrator),
	})(&cfg)
	for _, name := range executionHandoffChain {
		repo.SeedPackage("packages", name)
	}
	repo.WriteFile(".gitignore", "/coverage/\n")
	repo.WriteConfigModel(cfg)
	repo.Commit("feat(core,api,web): bootstrap the hand-off chain")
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

	res := rig.sweep(nil)
	replies := stopAll(t, workers)

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	starts, ends := executionHandoffMarks(t, rig)
	timing := harness.TimingBounds(t)
	for index := 1; index < len(executionHandoffChain); index++ {
		provider, consumer := executionHandoffChain[index-1], executionHandoffChain[index]
		require.Contains(t, ends, provider)
		require.Contains(t, starts, consumer)
		handoff := starts[consumer].Sub(ends[provider])
		t.Logf("hand-off %s -> %s: %s", provider, consumer, handoff)
		assert.GreaterOrEqual(t, handoff, time.Duration(0), "%s starts after %s ends", consumer, provider)
		assert.LessOrEqual(timing, handoff, executionHandoffBound, "%s was claimed %s after %s ended", consumer, handoff, provider)
		if consumer == executionHandoffFirstNodeTask {
			assert.LessOrEqual(timing, handoff, executionHandoffFirstNodeBound,
				"the first node claimed %s %s after %s ended", consumer, handoff, provider)
		}
	}
	for index, reply := range replies {
		listings := executionMailboxListingCount(reply)
		t.Logf("node %d: %d mailbox listings, %d ls-remote in all", index, listings,
			executionGitCommandCount(reply, "ls-remote"))
		assert.LessOrEqual(timing, listings, executionHandoffListingsPerNodeBound,
			"node %d listed the mailbox %d times", index, listings)
		assert.Positive(t, listings, "the node logged its git commands at trace")
	}
}

// executionHandoffMarks reads the start and end time of every task of the
// chain from the fixture's record.
func executionHandoffMarks(t *testing.T, rig *executionRig) (map[string]time.Time, map[string]time.Time) {
	t.Helper()
	starts, ends := map[string]time.Time{}, map[string]time.Time{}
	for _, run := range rig.runs() {
		seconds, err := strconv.ParseFloat(run.Dir, 64)
		if err != nil {
			continue
		}
		at := time.Unix(0, int64(seconds*float64(time.Second)))
		switch run.Node {
		case executionHandoffStartMark:
			starts[run.Package] = at
		case executionHandoffEndMark:
			ends[run.Package] = at
		}
	}
	return starts, ends
}

// executionGitCommandCount is how many git commands of one kind a process
// logged at trace.
func executionGitCommandCount(res harness.RunResult, kind string) int {
	count := 0
	for _, event := range executionEvents(res) {
		if event.Str("message") != "git" {
			continue
		}
		args, ok := event["args"].([]any)
		if !ok {
			continue
		}
		words := make([]string, 0, len(args))
		for _, arg := range args {
			if word, isString := arg.(string); isString {
				words = append(words, word)
			}
		}
		if executionGitVerb(words) == kind {
			count++
		}
	}
	return count
}

// executionMailboxListingCount is how many listings of its own mailbox
// patterns, assignments and slot notices, a node logged at trace. Reads of
// exact task, ledger or output refs are not listings.
func executionMailboxListingCount(res harness.RunResult) int {
	count := 0
	for _, event := range executionEvents(res) {
		args, ok := event["args"].([]any)
		if event.Str("message") != "git" || !ok || len(args) == 0 {
			continue
		}
		pattern, isString := args[len(args)-1].(string)
		if isString && strings.HasSuffix(pattern, "*") &&
			(strings.Contains(pattern, "dispat-worker-") || strings.Contains(pattern, "dispat-slot-")) {
			count++
		}
	}
	return count
}

// executionGitVerb is the git subcommand of one logged command line, past any
// leading -c options.
func executionGitVerb(words []string) string {
	for index := 0; index < len(words); index++ {
		if words[index] == "-c" {
			index++
			continue
		}
		return words[index]
	}
	return ""
}

// skipWithoutNanosecondDate skips a scenario whose scripts time themselves
// with date(1) on a system whose date prints no nanoseconds.
func skipWithoutNanosecondDate(t *testing.T) {
	t.Helper()
	if out, err := exec.Command("date", "+%N").Output(); err != nil ||
		strings.Trim(strings.TrimSpace(string(out)), "0123456789") != "" {
		t.Skip("this date(1) prints no nanoseconds, which the scenario's times are read from")
	}
}

// TestExecutionFirstNodeVersionsFramesReadyTogetherInPlanOrder: four
// consumers of `core` become ready to be versioned together, when `core` is
// recorded, on a first node of capacity one. The first node starts its own
// version frames no faster than its capacity and in the order they became
// ready, which among frames ready together is the plan's, so `api`, `cli`,
// `ui` and `web` are versioned in that order instead of in the order their
// waits for the slot happen to end.
func TestExecutionFirstNodeVersionsFramesReadyTogetherInPlanOrder(t *testing.T) {
	skipDistributedModeOnWindows(t)
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	names := append([]string{"core"}, executionFrameOrderConsumers...)
	cfg := libsConfig(executionRecordingScript, len(names))
	cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
	for _, name := range executionFrameOrderConsumers {
		cfg.Dependencies = append(cfg.Dependencies, models.DependencyConfig{Consumer: name, Provider: "core"})
	}
	cfg.Execution = &models.ExecutionConfig{SecretEnv: executionSecretEnv, Concurrency: models.Int(1),
		Workers:  []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts: &models.ExecutionTimeoutsConfig{Preflight: 30}}
	seedIndependentPackages(repo, names)
	repo.WriteConfigModel(cfg)
	repo.Commit("chore: let four consumers wait for core")
	rig := newExecutionRigOver(t, repo, mailbox)
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox, func(settings *models.ExecutionConfig) {
		settings.Concurrency = models.Int(1)
	}), 0)

	res := rig.repo.CommandEnv(rig.env(), "release", "--return-endpoint", rig.returnURL,
		"--distribution-mode", "compilation")

	worker.stop(t)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	var versioned []string
	for _, event := range executionEvents(res) {
		if event.Str("message") == executionFrameOrderVersionedMessage && event.Package() != "core" {
			versioned = append(versioned, event.Package())
		}
	}
	assert.Equal(t, executionFrameOrderConsumers, versioned, "the consumers are versioned in plan order")
	assert.Len(t, repo.TagList(), len(names), "every package released: %v", repo.TagList())
}
