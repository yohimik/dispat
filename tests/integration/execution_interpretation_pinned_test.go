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

// What a peer logs when its join takes, or does not take, the plan it derived
// while it waited for the run's notice.
const (
	pinnedPlanDerivedAheadTaken  = `"message":"the join uses the plan derived while the node waited"`
	pinnedPlanDerivedAheadRedone = `"message":"the plan derived while the node waited is not used: the join derives it again"`
)

const (
	pinnedFrameReadyKind         = "frame-ready"
	pinnedClaimRefusedKind       = "claim-refused"
	pinnedNotReadyReason         = "not-ready"
	pinnedClaimProposedMessage   = `"message":"claim proposed"`
	pinnedInputIdentityMessage   = "input identity is the pinned source snapshots"
	preparedInputIdentityMessage = "input identity is prepared by the first node"
)

// pinnedLedgerCounts tallies the signed ledger by event kind.
func pinnedLedgerCounts(t *testing.T, mailbox string) (map[string]int, []executionLateJoinLedgerEvent) {
	t.Helper()
	events := executionLateJoinLedgerEvents(t, mailbox)
	counts := map[string]int{}
	for _, event := range events {
		counts[event.Kind]++
	}
	return counts, events
}

func requireNoNotReadyRefusal(t *testing.T, events []executionLateJoinLedgerEvent) {
	t.Helper()
	for _, event := range events {
		if event.Kind == pinnedClaimRefusedKind {
			require.NotEqual(t, pinnedNotReadyReason, event.RefusalReason, "%+v", event)
		}
	}
}

// TestExecutionInterpretationSweepUsesPinnedInputsWithoutPreparationEvents:
// an interpretation sweep has no native writer, so every node takes each
// task's input identity from the signed pinned snapshots. The first node
// signs no preparation event, the single node proposes each task once and
// each proposal is accepted, and the provider's export still reaches both
// consumers, because predecessor results are bound by the derived bindings,
// not by the snapshot (§28.3, vector 55).
func TestExecutionInterpretationSweepUsesPinnedInputsWithoutPreparationEvents(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the durable distributed node-slot backend is unavailable on Windows")
	}
	rig := newExecutionSweepRig(t, executionSweepScript, func(cfg *models.File) {
		executionSweepPinnedToWorkers(cfg)
		cfg.Execution.Workers = cfg.Execution.Workers[:1]
		cfg.LogLevel = "debug"
	})
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 60)
	res := rig.sweep(nil, "--distribution-mode", "interpretation")
	served := worker.stop(t)
	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s\nchoreographer:\n%s", res.Stdout, res.Stderr, served.Stdout)
	exports := executionProbeValues(rig, "export")
	require.Equal(t, "from-core", exports["api"])
	require.Equal(t, "from-core", exports["web"])
	require.Contains(t, res.Stdout+res.Stderr, pinnedInputIdentityMessage)
	require.Contains(t, served.Stdout+served.Stderr, pinnedPlanDerivedAheadTaken,
		"the join uses the plan the node derived when it answered the probe")
	require.NotContains(t, served.Stdout+served.Stderr, pinnedPlanDerivedAheadRedone)

	counts, events := pinnedLedgerCounts(t, rig.mailbox)
	require.Zero(t, counts[pinnedFrameReadyKind], "no preparation event is signed for a pinned task: %+v", events)
	require.Equal(t, len(executionSweepPackages), counts[pickupFailoverClaimKind])
	requireNoNotReadyRefusal(t, events)
	proposals := strings.Count(served.Stdout+served.Stderr, pinnedClaimProposedMessage)
	require.GreaterOrEqual(t, proposals, counts[pickupFailoverClaimKind]+counts[pinnedClaimRefusedKind],
		"every claim and signed refusal answers a proposal")
	// A proposal the first node's own events made stale is refused without a
	// signed event and proposed again, which a slow machine makes possible.
	timing := harness.TimingBounds(t)
	require.Equal(timing, counts[pickupFailoverClaimKind]+counts[pinnedClaimRefusedKind], proposals,
		"every proposal is accepted or refused with a signed reason")
	require.Zero(timing, counts[pinnedClaimRefusedKind], "a single node's proposals are each accepted at once")
}

// TestExecutionInterpretationPinnedReleaseWithVersionStepKeepsPreparationEvents:
// a release's version step writes the first node's checkout during the run,
// so its graph has a native writer and every delegated task keeps the signed
// preparation event, as before.
func TestExecutionInterpretationPinnedReleaseWithVersionStepKeepsPreparationEvents(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the durable distributed node-slot backend is unavailable on Windows")
	}
	rig := newExecutionRig(t, func(cfg *models.File) {
		cfg.Scripts["build"] = models.Script{executionRecordingScript}
		cfg.LogLevel = "debug"
	}, pinPackages(map[string]*models.RunOnly{
		"core": placedOn(models.RunOnlyWorker, models.RunOnlyOrchestrator),
	}))
	worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 60)
	result := rig.repo.StartReleaseEnv(rig.env(), "release", "--distribution-mode", "interpretation",
		"--return-endpoint", rig.returnURL).WaitForDiagnostic(interpretationReleaseWait, func() {
		t.Logf("signed interpretation ledger: %+v", executionLateJoinLedgerEvents(t, rig.mailbox))
	})
	worker.stop(t)
	require.Equal(t, 0, result.Code, "stdout:\n%s\nstderr:\n%s", result.Stdout, result.Stderr)
	require.Contains(t, result.Stdout+result.Stderr, preparedInputIdentityMessage)
	counts, _ := pinnedLedgerCounts(t, rig.mailbox)
	require.Positive(t, counts[pinnedFrameReadyKind], "the delegated build is prepared by the first node")
	require.Equal(t, []string{"core@0.1.0"}, rig.repo.TagList())
}

// TestExecutionInterpretationPinnedRuleLeavesCompilationAndHybridSweepsPrepared:
// the same sweep in compilation and hybrid still signs one preparation event
// per task; the pinned rule is interpretation's alone.
func TestExecutionInterpretationPinnedRuleLeavesCompilationAndHybridSweepsPrepared(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the durable distributed node-slot backend is unavailable on Windows")
	}
	for _, mode := range []string{"compilation", "hybrid"} {
		t.Run(mode, func(t *testing.T) {
			rig := newExecutionSweepRig(t, executionSweepScript, func(cfg *models.File) {
				executionSweepPinnedToWorkers(cfg)
				cfg.Execution.Workers = cfg.Execution.Workers[:1]
			})
			worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 60)
			res := rig.sweep(nil, "--distribution-mode", mode)
			worker.stop(t)
			require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
			counts, _ := pinnedLedgerCounts(t, rig.mailbox)
			require.Equal(t, len(executionSweepPackages), counts[pinnedFrameReadyKind])
			require.Equal(t, "from-core", executionProbeValues(rig, "export")["web"])
		})
	}
}
