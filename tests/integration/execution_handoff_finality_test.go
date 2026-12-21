// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, the hand-off: a busy node learns its own task's signed terminal
// when the first node signs it, not on its next poll.

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	// executionFinalityNoticeTaskCount is how many independent tasks the one
	// one-slot node runs back to back, each of which waits for its signed
	// terminal before the slot takes the next.
	executionFinalityNoticeTaskCount = 6
	// executionFinalityNoticeMedianBound is the median time from the first
	// node's "task finished" to the node's own for the same task. A node that
	// reads the feed on its 250 ms poll notices after half a poll on average
	// and about 170 ms in a measured run; one that holds an event request
	// notices within a few milliseconds of the signature.
	executionFinalityNoticeMedianBound = 100 * time.Millisecond
	executionFinalityLogTimeLayout     = time.RFC3339Nano
	executionFinalityFinishedMessage   = "task finished"
)

// TestExecutionHandoffBusyNodeLearnsItsTerminalWithoutPolling: one worker
// node with one slot runs six independent tasks of a `dispat run` sweep in
// turn; the median gap between the first node logging a task finished and
// the node logging the same task finished is below
// executionFinalityNoticeMedianBound.
func TestExecutionHandoffBusyNodeLearnsItsTerminalWithoutPolling(t *testing.T) {
	names := packageNames(executionFinalityNoticeTaskCount, "lib")
	repo := harness.New(t)
	mailbox := executionMailbox(t)
	cfg := libsConfig(echoBuild, executionFinalityNoticeTaskCount)
	cfg.Scripts["tests"] = models.Script{"true"}
	cfg.Execution = &models.ExecutionConfig{
		SecretEnv: executionSecretEnv,
		Workers:   []models.ExecutionWorkerConfig{{Name: executionNode, Endpoint: "file://" + mailbox}},
		Timeouts:  &models.ExecutionTimeoutsConfig{Preflight: 30},
	}
	executionSweepPinnedToWorkers(&cfg)
	seedIndependentPackages(repo, names)
	repo.WriteFile(".gitignore", "/coverage/\n")
	repo.WriteConfigModel(cfg)
	repo.Commit("chore: configure the busy node")
	rig := newExecutionRigOver(t, repo, mailbox)
	workers := rig.startWorkers([]string{executionNode}, 1)

	res := rig.sweep(nil)
	replies := stopAll(t, workers)

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	signed := executionFinishedTimes(t, executionEvents(res))
	noticed := executionFinishedTimes(t, executionEvents(replies[0]))
	require.Len(t, signed, executionFinalityNoticeTaskCount)
	gaps := make([]time.Duration, 0, len(signed))
	for task, at := range signed {
		require.Contains(t, noticed, task)
		gaps = append(gaps, noticed[task].Sub(at))
	}
	slices.Sort(gaps)
	median := gaps[len(gaps)/2]
	t.Logf("signed terminal to the node's notice: %v", gaps)
	require.Less(harness.TimingBounds(t), median, executionFinalityNoticeMedianBound,
		"the node noticed its signed terminals after a median of %s", median)
}

// executionFinishedTimes is when each task's "task finished" was logged.
func executionFinishedTimes(t *testing.T, events []harness.Event) map[string]time.Time {
	t.Helper()
	times := map[string]time.Time{}
	for _, event := range events {
		if event.Str("message") != executionFinalityFinishedMessage || event.Str("task") == "" {
			continue
		}
		at, err := time.Parse(executionFinalityLogTimeLayout, event.Str("time"))
		require.NoError(t, err)
		times[event.Str("task")] = at
	}
	return times
}
