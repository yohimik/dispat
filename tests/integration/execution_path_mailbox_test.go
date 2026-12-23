// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// A mailbox named by its path is read and written in place.
//
// An endpoint that is an absolute path to a bare repository on this machine
// is listed, written and fetched in that repository directly, the way git
// itself treats a path remote; the same repository named by a file:// URL
// keeps the Git transport. These scenarios run one distributed release and
// one distributed `dispat run` through each spelling and require the same
// outcome and the same ledger, and count the transport processes each
// spelling starts against the mailbox.

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

// pathMailboxSpelling is one way of naming the rig's mailbox.
type pathMailboxSpelling struct {
	name     string
	endpoint func(mailbox string) string
}

var pathMailboxSpellings = []pathMailboxSpelling{
	{name: "file URL", endpoint: func(mailbox string) string { return "file://" + mailbox }},
	{name: "path", endpoint: func(mailbox string) string { return mailbox }},
}

// pathMailboxNeverFailOrdinal is an ordinal no run reaches, so the stand-in
// records every invocation it selects and fails none.
const pathMailboxNeverFailOrdinal = 1 << 30

// pathMailboxTransportVerbs are the git commands that reach a remote through
// the transport.
var pathMailboxTransportVerbs = []string{"push", "fetch", "ls-remote", "receive-pack", "upload-pack"}

// pathMailboxOutcome is what a run left that does not depend on how its
// mailbox was named.
type pathMailboxOutcome struct {
	code    int
	nodes   map[string]string
	tags    []string
	ledger  []string
	tasks   int
	workers []string
	locked  bool
}

// pathMailboxRun is one distributed run: a release or a sweep.
type pathMailboxRun struct {
	name   string
	adjust func(cfg *models.File)
	run    func(rig *executionRig, env []string) harness.RunResult
}

var pathMailboxRuns = []pathMailboxRun{
	{
		name: "release",
		adjust: func(cfg *models.File) {
			cfg.Scripts["build"] = models.Script{executionRecordingScript}
			cfg.RunOnly = placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator)
		},
		run: func(rig *executionRig, env []string) harness.RunResult { return rig.release(env...) },
	},
	{
		name: "run",
		adjust: func(cfg *models.File) {
			cfg.Scripts["tests"] = models.Script{executionRecordingScript}
			executionSweepPinnedToWorkers(cfg)
		},
		run: func(rig *executionRig, env []string) harness.RunResult { return rig.sweep(env) },
	},
}

// runPathMailbox runs one distributed run with its mailbox named one way.
// A recorded run puts a stand-in git on the orchestrator's and the worker's
// PATH that records, and never fails, every invocation naming the mailbox.
func runPathMailbox(t *testing.T, run pathMailboxRun, spelling pathMailboxSpelling,
	isRecorded bool) (pathMailboxOutcome, *harness.GitFault) {
	t.Helper()
	var endpoint string
	var recorder *harness.GitFault
	rig := newExecutionRig(t, run.adjust, func(cfg *models.File) {
		mailbox := strings.TrimPrefix(cfg.Execution.Workers[0].Endpoint, "file://")
		// The real path, so the stand-in's glob names the mailbox however a
		// git process spells it.
		resolved, err := filepath.EvalSymlinks(mailbox)
		require.NoError(t, err)
		endpoint = spelling.endpoint(resolved)
		cfg.Execution.Workers[0].Endpoint = endpoint
		if isRecorded {
			recorder = harness.NewGitFault(t, harness.GitFault{Pattern: "*" + resolved + "*", Nth: pathMailboxNeverFailOrdinal})
		}
	})
	var env []string
	if recorder != nil {
		env = recorder.Env()
	}
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox, func(settings *models.ExecutionConfig) {
		settings.Endpoint = endpoint
	}), 0, env...)
	res := run.run(rig, env)
	replies := stopAll(t, []*executionWorker{worker})
	require.Equal(t, 0, res.Code, "%s over %s\nstdout:\n%s\nstderr:\n%s\nworker:\n%s", run.name, spelling.name,
		res.Stdout, res.Stderr, replies[0].Stderr)
	outcome := pathMailboxOutcome{
		code: res.Code, nodes: rig.nodesByPackage(), tags: rig.repo.TagList(),
		tasks:   len(executionProtocolRefs(t, rig.mailbox, "dispat-task-")),
		workers: executionProtocolRefs(t, rig.mailbox, "dispat-worker-"),
		locked:  remoteHoldsLock(t, rig.origin),
	}
	outcome.ledger = pathMailboxLedgerKinds(t, rig.mailbox)
	return outcome, recorder
}

// pathMailboxLedgerKinds are the run's signed ledger events, oldest first,
// each as its kind and package: what the events say, without the ids that
// differ per run.
func pathMailboxLedgerKinds(t *testing.T, mailbox string) []string {
	t.Helper()
	var kinds []string
	for _, event := range executionLateJoinLedgerEvents(t, mailbox) {
		kinds = append(kinds, event.Kind+" "+event.Package)
	}
	return kinds
}

// TestExecutionPathMailboxRunsAsTheTransportDoes: a distributed release and a
// distributed `dispat run` through a mailbox named by its path end exactly as
// they end through the same mailbox named by a file:// URL: the same exit,
// the same placement, the same tags, the same ledger entries, the same task
// history and no probe ref or lock left.
func TestExecutionPathMailboxRunsAsTheTransportDoes(t *testing.T) {
	for _, run := range pathMailboxRuns {
		t.Run(run.name, func(t *testing.T) {
			outcomes := map[string]pathMailboxOutcome{}
			for _, spelling := range pathMailboxSpellings {
				outcome, _ := runPathMailbox(t, run, spelling, false)
				outcomes[spelling.name] = outcome
			}
			path, transport := outcomes["path"], outcomes["file URL"]
			assert.Equal(t, transport, path)
			assert.Equal(t, executionNode, path.nodes["core"], "the task ran on the worker")
			assert.NotEmpty(t, path.ledger, "the ledger was written")
			assert.Empty(t, path.workers)
			assert.False(t, path.locked)
		})
	}
}

// TestExecutionPathMailboxStartsNoTransport: through a mailbox named by its
// path, neither the orchestrator nor the worker starts a push, fetch,
// ls-remote, receive-pack or upload-pack against it: every git process that
// names the mailbox works in it in place. The same run through its file://
// URL does start them, which is what shows the count sees them.
func TestExecutionPathMailboxStartsNoTransport(t *testing.T) {
	for _, run := range pathMailboxRuns {
		t.Run(run.name, func(t *testing.T) {
			counts := map[string]int{}
			transported := map[string][]string{}
			for _, spelling := range pathMailboxSpellings {
				_, recorder := runPathMailbox(t, run, spelling, true)
				record := recorder.Record()
				require.Positive(t, recorder.Matches(), "git processes named the mailbox")
				for line := range strings.Lines(record) {
					if slices.ContainsFunc(strings.Fields(line), func(field string) bool {
						return slices.Contains(pathMailboxTransportVerbs, field)
					}) {
						counts[spelling.name]++
						transported[spelling.name] = append(transported[spelling.name], line)
					}
				}
				t.Logf("%s over %s: %d git processes named the mailbox, %d through the transport",
					run.name, spelling.name, recorder.Matches(), counts[spelling.name])
			}
			assert.Positive(t, counts["file URL"], "the count sees the transport when it is used")
			assert.Zero(t, counts["path"], "a path mailbox is reached without the transport:\n%s",
				strings.Join(transported["path"], ""))
		})
	}
}
