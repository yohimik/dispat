// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

import (
	"runtime"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

const (
	// The private planner moves HEAD from the transport snapshot back to the
	// planned head with this reset. Answering it without running it leaves
	// the peer planning a history with one more commit than the first node
	// planned, a different derivation of the same signed envelope.
	pinnedMismatchResetPattern  = "*reset*--soft*"
	pinnedMismatchResetOutput   = "\n"
	pinnedMismatchQuarantine    = "the run is quarantined on this node: its own plan differs from the signed graph"
	pinnedMismatchMaterialized  = `"message":"pinned inputs materialized"`
	pinnedMismatchOnePlanPerRun = 1
)

// TestExecutionInterpretationPinnedPeerWithDifferentPlanIsQuarantinedOnce: a
// peer whose own plan of the pinned envelope does not reproduce the signed
// graph reports the run once, with both digests, and is not asked to
// materialize and plan the same inputs again on every poll; it claims nothing,
// and a healthy peer finishes the sweep (vector 36).
func TestExecutionInterpretationPinnedPeerWithDifferentPlanIsQuarantinedOnce(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the durable distributed node-slot backend is unavailable on Windows")
	}
	rig := newExecutionSweepRig(t, executionSweepScript, executionSweepPinnedToWorkers)
	fault := harness.NewGitFault(t, harness.GitFault{Pattern: pinnedMismatchResetPattern, Output: pinnedMismatchResetOutput})
	diverged := rig.startWorker(executionWorkerConfig(rig.mailbox), 60, fault.Env()...)
	healthy := rig.startWorker(executionWorkerConfig(rig.mailbox, func(settings *models.ExecutionConfig) {
		settings.Name = executionSecondNode
	}), 60)
	res := rig.sweep(nil, "--distribution-mode", "interpretation")
	divergedLog := diverged.stop(t)
	healthy.stop(t)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s\ndiverged:\n%s", res.Stdout, res.Stderr, divergedLog.Stdout)
	output := divergedLog.Stdout + divergedLog.Stderr
	require.Positive(t, fault.Matches(), "the peer's private planner ran the faulted reset")
	require.Equal(t, 1, strings.Count(output, pinnedMismatchQuarantine), "the run is reported once:\n%s", output)
	require.Equal(t, pinnedMismatchOnePlanPerRun, strings.Count(output, pinnedMismatchMaterialized),
		"the diverged peer materialized the pinned inputs once, not once per poll")
	for name, node := range rig.nodesByPackage() {
		require.Equal(t, executionSecondNode, node, "%s ran on the healthy peer", name)
	}
}
