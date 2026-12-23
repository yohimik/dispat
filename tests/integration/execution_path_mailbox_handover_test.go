// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// A mailbox named by its path that asks for something only git does.
//
// A path mailbox is read and written in place only while doing so answers as
// the transport would. A receive hook, a setting that changes what
// receive-pack or upload-pack does, a protocol policy, or a git too old for
// the ref transaction verbs sends the operation to `git push`, `git fetch` or
// `git ls-remote` instead, and the run ends as it would through the
// transport. A mailbox whose branches outgrow what a change stamp reads, or
// whose refs git packed between two runs, is still read in place.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	// pathHandOverTransportMinimum is fewer transport processes than a
	// handed-over run starts: every write of the sweep (probe, claim, result,
	// ledger, close) goes through the transport, and a run read in place
	// starts at most one.
	pathHandOverTransportMinimum = 3
	// pathHandOverHookLogName is the file a mailbox's hook appends to.
	pathHandOverHookLogName = "hook.log"
	// pathHandOverHookFormat is a hook that records each ref update it is
	// handed, the way receive-pack hands post-receive its input.
	pathHandOverHookFormat = "#!/bin/sh\ncat >> %q\n"
	pathHandOverHookName   = "post-receive"
	pathHandOverHookMode   = 0o755
	pathHandOverFolderMode = 0o755
	// pathHandOverOldGitVersion is a git without the ref transaction verbs a
	// write in place needs.
	pathHandOverOldGitVersion   = "git version 2.30.0\n"
	pathHandOverCoordinationRef = "refs/heads/dispat-"
	// pathHandOverStampedBranches is more branches than a change stamp reads.
	pathHandOverStampedBranches = 1100
	pathHandOverBranchFormat    = "create refs/heads/unrelated/%04d %s\n"
)

// pathHandOver is one thing a mailbox or its user states that sends the
// path mailbox's operations to the transport.
type pathHandOver struct {
	name string
	// arrange states it on the mailbox at its real path, and answers the
	// environment both nodes run with.
	arrange func(t *testing.T, mailbox string) []string
	// verbs are the transport commands the operations go through.
	verbs []string
	// hookLog is where a hook records what it was handed, when the reason
	// is a hook.
	hookLog func(mailbox string) string
}

// pathHandOverRun is the outcome of one handed-over sweep.
type pathHandOverRun struct {
	// mailbox is the mailbox's real path.
	mailbox   string
	result    harness.RunResult
	worker    harness.RunResult
	nodes     map[string]string
	locked    bool
	transport int
}

// runPathHandOver runs one distributed sweep through the rig's mailbox named
// by its path, with what the scenario arranges on the mailbox and a stand-in
// git on both nodes that records every invocation naming the mailbox. extra
// is a fault the scenario puts before the recorder, or nil.
func runPathHandOver(t *testing.T, handOver pathHandOver, extra *harness.GitFault) pathHandOverRun {
	t.Helper()
	path := findPathMailboxSpelling(t, pathMailboxPathSpellingName)
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.Scripts["tests"] = models.Script{executionRecordingScript}
		executionSweepPinnedToWorkers(cfg)
	}, spellRigMailbox(path))
	resolved, err := filepath.EvalSymlinks(rig.mailbox)
	require.NoError(t, err)
	env := handOver.arrange(t, resolved)
	recording := harness.GitFault{Pattern: "*" + resolved + "*", Nth: pathMailboxNeverFailOrdinal}
	var recorder *harness.GitFault
	if extra != nil {
		var first *harness.GitFault
		first, recorder = harness.NewGitFaultChain(t, *extra, recording)
		env = append(env, first.Env()...)
	} else {
		recorder = harness.NewGitFault(t, recording)
		env = append(env, recorder.Env()...)
	}
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox, spellNodeMailbox(rig.mailbox, path)), 0, env...)
	result := rig.sweep(env)
	replies := stopAll(t, []*executionWorker{worker})
	run := pathHandOverRun{mailbox: resolved, result: result, worker: replies[0], nodes: rig.nodesByPackage(),
		locked: remoteHoldsLock(t, rig.origin)}
	for line := range strings.Lines(recorder.Record()) {
		if slices.ContainsFunc(strings.Fields(line), func(field string) bool { return slices.Contains(handOver.verbs, field) }) {
			run.transport++
		}
	}
	return run
}

// writeMailboxHook installs an executable hook that records what it is
// handed into the folder, and answers the record's path.
func writeMailboxHook(t *testing.T, folder string) string {
	t.Helper()
	require.NoError(t, os.MkdirAll(folder, pathHandOverFolderMode))
	record := filepath.Join(folder, pathHandOverHookLogName)
	require.NoError(t, os.WriteFile(filepath.Join(folder, pathHandOverHookName),
		[]byte(fmt.Sprintf(pathHandOverHookFormat, record)), pathHandOverHookMode))
	return record
}

var pathHandOverWrites = []string{"push", "receive-pack"}

var pathHandOverReads = []string{"ls-remote", "fetch", "upload-pack"}

var pathHandOvers = []pathHandOver{
	{
		name: "a receive hook in the mailbox",
		arrange: func(t *testing.T, mailbox string) []string {
			writeMailboxHook(t, filepath.Join(mailbox, "hooks"))
			return nil
		},
		verbs:   pathHandOverWrites,
		hookLog: func(mailbox string) string { return filepath.Join(mailbox, "hooks", pathHandOverHookLogName) },
	},
	{
		name: "a relative core.hooksPath of the mailbox",
		arrange: func(t *testing.T, mailbox string) []string {
			writeMailboxHook(t, filepath.Join(mailbox, "custom-hooks"))
			bareGit(t, mailbox, "config", "core.hooksPath", "custom-hooks")
			return nil
		},
		verbs:   pathHandOverWrites,
		hookLog: func(mailbox string) string { return filepath.Join(mailbox, "custom-hooks", pathHandOverHookLogName) },
	},
	{
		name: "a receive setting of the mailbox",
		arrange: func(t *testing.T, mailbox string) []string {
			bareGit(t, mailbox, "config", "receive.fsckObjects", "true")
			return nil
		},
		verbs: pathHandOverWrites,
	},
	{
		name: "a hidden ref setting of the mailbox",
		arrange: func(t *testing.T, mailbox string) []string {
			bareGit(t, mailbox, "config", "uploadpack.hideRefs", "refs/unrelated")
			return nil
		},
		verbs: pathHandOverReads,
	},
	{
		name: "a protocol policy in the environment",
		arrange: func(t *testing.T, mailbox string) []string {
			return []string{"GIT_ALLOW_PROTOCOL=file"}
		},
		verbs: append(slices.Clone(pathHandOverWrites), pathHandOverReads...),
	},
}

// TestExecutionPathMailboxHandsOperationsToGitWhenTheMailboxAsks: a sweep
// through a mailbox named by its path whose operations only git can answer
// as the transport does still ends with exit 0, its task on the worker and
// no lock left, and those operations went through the transport: a receive
// hook of the mailbox, in its hooks folder or in a relative core.hooksPath
// resolved against the mailbox, ran for the coordination refs; a receive
// setting sends the writes to `git push`, a hidden ref setting the listings
// to `git ls-remote` or `git fetch`, and GIT_ALLOW_PROTOCOL both.
func TestExecutionPathMailboxHandsOperationsToGitWhenTheMailboxAsks(t *testing.T) {
	for _, handOver := range pathHandOvers {
		t.Run(handOver.name, func(t *testing.T) {
			run := runPathHandOver(t, handOver, nil)
			require.Equal(t, 0, run.result.Code, "stdout:\n%s\nstderr:\n%s\nworker:\n%s",
				run.result.Stdout, run.result.Stderr, run.worker.Stderr)
			assert.Equal(t, executionNode, run.nodes["core"], "the task ran on the worker")
			assert.False(t, run.locked)
			assert.Greater(t, run.transport, pathHandOverTransportMinimum,
				"the operations went through the transport")
			if handOver.hookLog != nil {
				content, err := os.ReadFile(handOver.hookLog(run.mailbox))
				require.NoError(t, err, "the mailbox's hook ran")
				assert.Contains(t, string(content), pathHandOverCoordinationRef,
					"git handed the hook the coordination refs it wrote")
			}
		})
	}
}

// TestExecutionPathMailboxHandsWritesToGitBelowTheTransactionVerbs: when
// the git that serves the mailbox reports a version without the ref
// transaction verbs, every write goes through `git push` and the sweep ends
// as through the transport: exit 0, the task on the worker, no lock left.
func TestExecutionPathMailboxHandsWritesToGitBelowTheTransactionVerbs(t *testing.T) {
	var version harness.GitFault
	handOver := pathHandOver{
		name: "an old git",
		arrange: func(t *testing.T, mailbox string) []string {
			version = harness.GitFault{Pattern: "*-C " + mailbox + " --version*", Output: pathHandOverOldGitVersion}
			return nil
		},
		verbs: pathHandOverWrites,
	}
	// The fault names the mailbox's real path, which arrange states before
	// the fault is put on the nodes.
	run := runPathHandOver(t, handOver, &version)
	require.Equal(t, 0, run.result.Code, "stdout:\n%s\nstderr:\n%s\nworker:\n%s",
		run.result.Stdout, run.result.Stderr, run.worker.Stderr)
	assert.Equal(t, executionNode, run.nodes["core"], "the task ran on the worker")
	assert.False(t, run.locked)
	assert.Greater(t, run.transport, pathHandOverTransportMinimum, "the writes went through `git push`")
}

// TestExecutionPathMailboxServesPastTheStampedBranchCount: a mailbox named
// by its path that already holds more branches than a change stamp reads,
// all of them loose, still serves a sweep read in place: exit 0, the task on
// the worker, no lock left, and every unrelated branch where it was.
func TestExecutionPathMailboxServesPastTheStampedBranchCount(t *testing.T) {
	var before string
	handOver := pathHandOver{
		name: "a mailbox past the stamped branch count",
		arrange: func(t *testing.T, mailbox string) []string {
			tree := strings.TrimSpace(bareGit(t, mailbox, "mktree"))
			commit := strings.TrimSpace(bareGit(t, mailbox, "-c", "user.name=t", "-c", "user.email=t@t",
				"commit-tree", tree, "-m", "unrelated"))
			var updates strings.Builder
			for i := range pathHandOverStampedBranches {
				fmt.Fprintf(&updates, pathHandOverBranchFormat, i, commit)
			}
			gitIn(t, mailbox, updates.String(), "update-ref", "--stdin")
			before = bareGit(t, mailbox, "for-each-ref", "refs/heads/unrelated/")
			return nil
		},
		verbs: pathHandOverWrites,
	}
	run := runPathHandOver(t, handOver, nil)
	require.Equal(t, 0, run.result.Code, "stdout:\n%s\nstderr:\n%s\nworker:\n%s",
		run.result.Stdout, run.result.Stderr, run.worker.Stderr)
	assert.Equal(t, executionNode, run.nodes["core"], "the task ran on the worker")
	assert.False(t, run.locked)
	assert.Equal(t, before, bareGit(t, run.mailbox, "for-each-ref", "refs/heads/unrelated/"),
		"the unrelated branches are where they were")
}

// TestExecutionPathMailboxServesRefsGitPacked: a mailbox named by its path
// whose refs git packed after one sweep, as `git gc` would, serves the next
// sweep read and written in place: both end with exit 0 and their task on
// the worker, and the next sweep keeps the first one's packed ledger beside
// its own.
func TestExecutionPathMailboxServesRefsGitPacked(t *testing.T) {
	path := findPathMailboxSpelling(t, pathMailboxPathSpellingName)
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.Scripts["tests"] = models.Script{executionRecordingScript}
		executionSweepPinnedToWorkers(cfg)
	}, spellRigMailbox(path))
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox, spellNodeMailbox(rig.mailbox, path)), 0)
	first := rig.sweep(nil)
	ledgers := executionProtocolRefs(t, rig.mailbox, "dispat-ledger-")
	bareGit(t, rig.mailbox, "pack-refs", "--all")
	second := rig.sweep(nil)
	replies := stopAll(t, []*executionWorker{worker})
	require.Equal(t, 0, first.Code, "first stdout:\n%s\nstderr:\n%s", first.Stdout, first.Stderr)
	require.Equal(t, 0, second.Code, "second stdout:\n%s\nstderr:\n%s\nworker:\n%s",
		second.Stdout, second.Stderr, replies[0].Stderr)
	nodes := []string{}
	for _, run := range rig.runs() {
		nodes = append(nodes, run.Node)
	}
	assert.Equal(t, []string{executionNode, executionNode}, nodes, "each sweep ran its task on the worker")
	require.Len(t, ledgers, 1)
	after := executionProtocolRefs(t, rig.mailbox, "dispat-ledger-")
	assert.Len(t, after, 2, "the second sweep wrote a ledger of its own")
	assert.Contains(t, after, ledgers[0], "the packed ledger of the first sweep stays")
}
