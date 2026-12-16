// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, distribution modes: CCME §28.8 vector 37. Two interpreting peers
// derive the same ready task from the same pinned inputs and propose it on
// their own; the first node's ledger accepts exactly one of the proposals.

import (
	"testing"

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
// are serving when the run starts, and both propose a claim for it. The
// signed ledger accepts exactly one, its command runs once on that node, the
// other node runs nothing, and the package is published once.
func TestExecutionInterpretationTwoPeersRaceOneTaskOneClaimAccepted(t *testing.T) {
	skipDistributedModeOnWindows(t)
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

	res := rig.repo.StartReleaseEnv(rig.env(), "release", "--distribution-mode", executionInterpretationModeName,
		"--return-endpoint", rig.returnURL).WaitForDiagnostic(interpretationReleaseWait, func() {
		t.Logf("race ledger: %+v", executionLateJoinLedgerEvents(t, rig.mailbox))
	})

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
	proposers := 0
	for _, worker := range workers {
		proposals := claimRaceProposals(worker, claimRaceTask)
		t.Logf("claim proposals for %s by one peer: %d", claimRaceTask, proposals)
		if proposals > 0 {
			proposers++
		}
	}
	require.Equal(t, claimRacePeers, proposers, "both peers proposed the task, so the ledger decided a race")
	stopAll(t, workers)
}
