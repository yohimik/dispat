// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

func TestExecutionCompilationSilentSlotReaderExpires(t *testing.T) {
	rig := newReadDrainRig(t, 1)
	fault := harness.NewGitFault(t, harness.GitFault{Pattern: readDrainSlotFetchPattern, Nth: 1, Onward: true})
	worker := startReadDrainWorker(rig, executionNode, fault.Env()...)

	result := rig.repo.StartReleaseEnv(rig.env(), "release", "--return-endpoint", rig.returnURL).
		WaitFor(compilationFaultLedgerDrainBound)
	stopAll(t, []*executionWorker{worker})

	require.Positive(t, fault.Matches(), "the admitted worker could not fetch its slot notice")
	require.Equal(t, 1, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	require.Empty(t, rig.runs(), "the worker started no command")
	require.Empty(t, executionReleasedPackages(result))
	require.False(t, remoteHoldsLock(t, rig.origin), "signed no-claim finality returns the release lock")
	expired := make(map[string]bool)
	for _, event := range executionLateJoinLedgerEvents(t, rig.mailbox) {
		require.NotEqual(t, readDrainDrainingKind, event.Kind, "the worker never reached a signed drain")
		require.False(t, event.Kind == "claim-accepted" && event.Node == executionNode,
			"no worker attempt was accepted")
		if event.Kind == readDrainNoClaimKind {
			expired[event.Package] = true
		}
	}
	for _, pkg := range executionWorkspacePackages {
		require.True(t, expired[pkg], "no-claim finality for %s", pkg)
	}
}
