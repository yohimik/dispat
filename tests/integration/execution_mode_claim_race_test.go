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
	// claimRaceAttempts bounds how often the scenario is set up again until
	// both peers proposed. Each node starts its ready selection at its own
	// share of the queue, so with one task the second peer often reads the
	// accepted claim before it would propose; nothing outside the processes
	// can hold both proposals until the other is ready.
	claimRaceAttempts = 6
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
// other node runs nothing, and the package is published once. Every attempt
// checks those outcomes; the scenario is repeated until one attempt had both
// peers propose, which is the race the ledger has to decide.
func TestExecutionInterpretationTwoPeersRaceOneTaskOneClaimAccepted(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for attempt := 1; attempt <= claimRaceAttempts; attempt++ {
		proposers := claimRaceRelease(t)
		t.Logf("attempt %d: %d of %d peers proposed %s", attempt, proposers, claimRacePeers, claimRaceTask)
		if proposers == claimRacePeers {
			return
		}
	}
	t.Fatalf("both peers proposed %s in none of %d attempts, so the ledger never decided a race",
		claimRaceTask, claimRaceAttempts)
}

// claimRaceRelease runs one release with two eligible interpreting peers,
// checks that exactly one claim won, and answers how many peers proposed.
func claimRaceRelease(t *testing.T) int {
	t.Helper()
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
		if claimRaceProposals(worker, claimRaceTask) > 0 {
			proposers++
		}
	}
	stopAll(t, workers)
	return proposers
}
