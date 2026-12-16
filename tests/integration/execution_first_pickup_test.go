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
	"strconv"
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
)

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
	t.Logf("first task started %s after the sweep", first.Sub(started))
	assert.LessOrEqual(t, first.Sub(started), executionFirstPickupBound)
	proposals := 0
	for index, reply := range replies {
		before, total := executionClaimProposals(reply)
		t.Logf("node %d: %d claim proposals before its first claim, %d in all", index, before, total)
		assert.LessOrEqual(t, before, executionFirstPickupProposalsBeforeClaim,
			"node %d walked its frontier before its first claim", index)
		proposals += total
	}
	assert.Positive(t, proposals, "the nodes traced their claim exchanges")
	assert.LessOrEqual(t, proposals, executionFirstPickupProposalsPerTask*executionFirstPickupTaskCount)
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
