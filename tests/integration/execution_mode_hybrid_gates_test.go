// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, distribution modes: CCME §28.8 vector 39. In hybrid a provider's
// build is compiled and runs on a choreographer, its publication is a
// first-only effect the first node interprets, and under
// `isBuildWaitingPublish: true` that publication gates the consumer's
// compiled build on a choreographer. Outcomes cross the segment boundary in
// both directions: compiled build to interpreted publication, interpreted
// publication to compiled build.

import (
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
)

const (
	// hybridGateFailPublishEnv makes the provider's publication fail when set.
	hybridGateFailPublishEnv = "DISPAT_IT_HYBRID_FAIL_PUBLISH"
	// hybridGatePublish records the publication on the node that ran it and
	// fails the provider's when the scenario asks for it.
	hybridGatePublish = executionPublishProbe + ` &&
{ [ "$DISPAT_PACKAGE" != assets ] || [ -z "$DISPAT_IT_HYBRID_FAIL_PUBLISH" ]; }`
	hybridGateProvider    = "assets"
	hybridGateRunsAtStart = -1
	// hybridGateBuildTask and hybridGatePublishTask are the task identity
	// suffixes of a package's build and publish stages in this flow.
	hybridGateBuildTask   = ":1:"
	hybridGatePublishTask = ":2:"
)

// hybridGateConsumers are the packages whose builds wait for the provider's
// publication.
var hybridGateConsumers = []string{"ui", "docs"}

// newHybridGateWorkspace is the §28.7 workspace with every build on the one
// choreographer, every publication on the first node and builds waiting for
// their providers' publications.
func newHybridGateWorkspace(t *testing.T) *executionRig {
	t.Helper()
	return newExecutionWorkspace(t, recordingBuild, executionOneWorker, func(cfg *models.File) {
		cfg.IsBuildWaitingPublish = models.StageRelationOf(true)
		cfg.Scripts["publish"] = models.Script{hybridGatePublish}
	})
}

// hybridGateRunIndex is the position of the first recorded run matching the
// node and package, or hybridGateRunsAtStart when there is none.
func hybridGateRunIndex(runs []executionRun, node, packageName string) int {
	return slices.IndexFunc(runs, func(run executionRun) bool {
		return run.Node == node && run.Package == packageName
	})
}

// hybridGateLedgerIndex is the position of the first signed ledger event of
// this kind for a task of the package whose identity has this stage prefix.
func hybridGateLedgerIndex(events []executionLateJoinLedgerEvent, kind, taskPrefix string) int {
	return slices.IndexFunc(events, func(event executionLateJoinLedgerEvent) bool {
		return event.Kind == kind && strings.HasPrefix(event.Task, taskPrefix)
	})
}

// TestExecutionHybridProviderPublicationGatesLaterCompiledConsumerBuild: in
// hybrid with `isBuildWaitingPublish: true`, the provider's compiled build on
// the choreographer precedes its publication on the first node, and that
// interpreted publication precedes the consumers' compiled builds on the
// choreographer, whose accepted claims follow the provider's signed
// publication terminal. When the publication fails, no consumer build is
// claimed or run and nothing downstream is tagged.
func TestExecutionHybridProviderPublicationGatesLaterCompiledConsumerBuild(t *testing.T) {
	skipDistributedModeOnWindows(t)
	t.Run("publication gates the consumer builds", func(t *testing.T) {
		rig := newHybridGateWorkspace(t)
		worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 60)
		defer worker.stop(t)

		res := rig.repo.StartReleaseEnv(rig.env(), "release", "--distribution-mode", hybridDistributionModeName,
			"--return-endpoint", rig.returnURL).WaitForDiagnostic(interpretationReleaseWait, func() {
			t.Logf("hybrid ledger: %+v", executionLateJoinLedgerEvents(t, rig.mailbox))
		})

		require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
		runs := rig.runs()
		providerBuild := hybridGateRunIndex(runs, executionNode, hybridGateProvider)
		providerPublish := hybridGateRunIndex(runs, executionProbePrefix+"publish", hybridGateProvider)
		require.Greater(t, providerBuild, hybridGateRunsAtStart, "the provider built on the choreographer: %v", runs)
		require.Greater(t, providerPublish, providerBuild,
			"the compiled build's outcome gated the interpreted publication: %v", runs)
		require.Equal(t, "orchestrator", runs[providerPublish].Dir, "the first node published")
		events := executionLateJoinLedgerEvents(t, rig.mailbox)
		published := hybridGateLedgerIndex(events, executionLateJoinTerminalKind,
			hybridGateProvider+hybridGatePublishTask)
		require.Greater(t, published, hybridGateRunsAtStart,
			"the provider's publication has signed finality: %+v", events)
		for _, consumer := range hybridGateConsumers {
			consumerBuild := hybridGateRunIndex(runs, executionNode, consumer)
			require.Greater(t, consumerBuild, providerPublish,
				"%s built on the choreographer only after the provider's publication: %v", consumer, runs)
			claim := hybridGateLedgerIndex(events, executionLateJoinClaimKind, consumer+hybridGateBuildTask)
			require.Greater(t, claim, published,
				"%s's build claim follows the publication terminal: %+v", consumer, events)
			require.Equal(t, executionNode, events[claim].Node)
		}
		for _, name := range executionWorkspacePackages {
			require.Equal(t, 1, executionBuildCount(rig, name), "%s built once: %v", name, runs)
		}
		require.ElementsMatch(t, []string{"assets@0.1.0", "ui@0.1.0", "docs@0.1.0", "app@0.1.0"},
			rig.repo.TagList())
	})
	t.Run("a failed publication starts no consumer build", func(t *testing.T) {
		rig := newHybridGateWorkspace(t)
		worker := rig.startWorker(executionWorkerConfig(rig.mailbox), 60)
		defer worker.stop(t)

		res := rig.repo.StartReleaseEnv(rig.env(hybridGateFailPublishEnv+"=1"), "release",
			"--distribution-mode", hybridDistributionModeName, "--return-endpoint", rig.returnURL).
			WaitForDiagnostic(interpretationReleaseWait, func() {
				t.Logf("hybrid ledger: %+v", executionLateJoinLedgerEvents(t, rig.mailbox))
			})

		require.NotEqual(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
		runs := rig.runs()
		require.Equal(t, 1, executionBuildCount(rig, hybridGateProvider), "%v", runs)
		require.Greater(t, hybridGateRunIndex(runs, executionProbePrefix+"publish", hybridGateProvider),
			hybridGateRunsAtStart, "the provider's publication ran and failed: %v", runs)
		events := executionLateJoinLedgerEvents(t, rig.mailbox)
		for _, consumer := range append(slices.Clone(hybridGateConsumers), "app") {
			require.Zero(t, executionBuildCount(rig, consumer), "%s never built: %v", consumer, runs)
			require.Equal(t, hybridGateRunsAtStart,
				hybridGateLedgerIndex(events, executionLateJoinClaimKind, consumer+hybridGateBuildTask),
				"no claim was accepted for %s: %+v", consumer, events)
		}
		for _, tag := range rig.repo.TagList() {
			require.NotContains(t, tag, "@", "no package version was tagged")
		}
	})
}
