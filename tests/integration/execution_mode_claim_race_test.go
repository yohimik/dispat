// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, distribution modes: CCME §28.8 vector 37. Two interpreting peers
// derive the same ready task from the same pinned inputs and propose it on
// their own; the first node's ledger accepts exactly one of the proposals.

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	claimRaceTask              = "core:1:"
	claimRaceProposedMessage   = "claim proposed"
	claimRaceTaskField         = "task"
	claimRaceAcceptedPerTask   = 1
	claimRacePeers             = 2
	claimRaceCommandStarts     = 1
	claimRaceWorkerIdleSeconds = 60
	// claimRaceDecisionPattern selects the first node's first write of an
	// accepted claim, which it makes inside its claim decision, before the
	// claim is visible to any node.
	claimRaceDecisionPattern = "*dispat transport choreography-claim unpack-objects*"
	// claimRaceProposalWait bounds the wait for both peers' proposals while
	// the first decision is held. A peer polls with a back-off of at most a
	// few seconds, and nothing it reads says the task is taken.
	claimRaceProposalWait = 30 * time.Second
	claimRaceProposalPoll = 50 * time.Millisecond
)

// claimRaceProposals counts the claim proposals a node logged for a task.
func claimRaceProposals(worker *executionWorker, task string) int {
	stdout, stderr := worker.proc.CapturedOutput()
	proposals := 0
	for _, event := range executionEvents(harness.RunResult{Stdout: stdout, Stderr: stderr}) {
		if event.Str("message") == claimRaceProposedMessage && event.Str(claimRaceTaskField) == task {
			proposals++
		}
	}
	return proposals
}

// TestExecutionInterpretationTwoPeersRaceOneTaskOneClaimAccepted: two
// interpreting choreographers that may both run the one worker-only build
// are serving when the run starts, and both propose a claim for it. The first
// node's decision on the first proposal is held until both peers proposed,
// so the race the ledger decides always happens. The signed ledger accepts
// exactly one claim, its command runs once on that node, the other node runs
// nothing, and the package is published once.
func TestExecutionInterpretationTwoPeersRaceOneTaskOneClaimAccepted(t *testing.T) {
	skipDistributedModeOnWindows(t)
	decision := harness.NewGitFault(t, harness.GitFault{Pattern: claimRaceDecisionPattern, Nth: 1, Hold: true})
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.Scripts["build"] = models.Script{executionRecordingScript}
		cfg.Execution.Workers = append(cfg.Execution.Workers, models.ExecutionWorkerConfig{
			Name: executionSecondNode, Endpoint: cfg.Execution.Workers[0].Endpoint})
	}, pinPackages(map[string]*models.RunOnly{
		"core": placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator),
	}))
	workers := []*executionWorker{
		rig.startWorker(executionWorkerConfig(rig.mailbox), claimRaceWorkerIdleSeconds),
		rig.startWorker(executionWorkerConfig(rig.mailbox, func(cfg *models.ExecutionConfig) {
			cfg.Name = executionSecondNode
		}), claimRaceWorkerIdleSeconds),
	}

	run := rig.repo.StartReleaseEnv(rig.env(decision.Env()...), "release", "--distribution-mode",
		executionInterpretationModeName, "--return-endpoint", rig.returnURL)
	isRaced := assert.Eventually(t, func() bool {
		return decision.IsHeld() && claimRaceProposers(workers, claimRaceTask) == claimRacePeers
	}, claimRaceProposalWait, claimRaceProposalPoll, "both peers propose %s while the first decision is held",
		claimRaceTask)
	decision.Resume()
	res := run.WaitForDiagnostic(interpretationReleaseWait, func() {
		t.Logf("race ledger: %+v", executionLateJoinLedgerEvents(t, rig.mailbox))
	})

	require.True(t, isRaced, "held: %t, proposers: %d", decision.IsHeld(), claimRaceProposers(workers, claimRaceTask))
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	accepted := []executionLateJoinLedgerEvent{}
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		if event.Kind == executionLateJoinClaimKind && event.Task == claimRaceTask {
			accepted = append(accepted, event)
		}
	}
	require.Len(t, accepted, claimRaceAcceptedPerTask, "exactly one claim was accepted: %+v", accepted)
	winner := accepted[0].Node
	require.Contains(t, []string{executionNode, executionSecondNode}, winner)
	require.Equal(t, claimRaceCommandStarts, executionBuildCount(rig, "core"), "%v", rig.runs())
	require.Equal(t, winner, rig.nodesByPackage()["core"], "the command ran on the accepted node")
	require.Equal(t, []string{"core@0.1.0"}, rig.repo.TagList())
	stopAll(t, workers)
}

// claimRaceProposers is how many of workers logged a proposal of task.
func claimRaceProposers(workers []*executionWorker, task string) int {
	proposers := 0
	for _, worker := range workers {
		if claimRaceProposals(worker, task) > 0 {
			proposers++
		}
	}
	return proposers
}
