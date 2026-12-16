// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package integration

// Goal 57, distribution modes: the §28.7 output example (CCME §28.8 vector 8)
// in every mode. The fixture and its assertions are the compiled test's own;
// only the mode the release is started in changes.

import (
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"

	"github.com/yohimik/dispat/tests/integration/internal/harness"
)

// The distribution modes as the command line spells them.
const (
	executionCompilationModeName    = "compilation"
	executionInterpretationModeName = "interpretation"
)

// executionModeNamesAfterCompilation are the modes a scenario first proven
// in the default compilation mode is repeated in.
var executionModeNamesAfterCompilation = []string{executionInterpretationModeName, hybridDistributionModeName}

// executionAllModeNames are the three distribution modes.
var executionAllModeNames = []string{executionCompilationModeName, executionInterpretationModeName,
	hybridDistributionModeName}

// executionModeArgs is the flag that starts a run in one mode; the
// compilation default is started without it, as an operator would.
func executionModeArgs(mode string) []string {
	if mode == "" || mode == executionCompilationModeName {
		return nil
	}
	return []string{"--distribution-mode", mode}
}

// skipDistributedModeOnWindows skips a scenario that needs the durable node
// slot backend, which Windows does not have.
func skipDistributedModeOnWindows(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the durable distributed node-slot backend is unavailable on Windows")
	}
}

// TestExecutionModeSharesDependentBuildOutputsAcrossChoreographers: in
// interpretation and in hybrid, `assets` is built once on one choreographer,
// `ui` and `docs` build on two other choreographers from the exact bytes it
// produced, and `app` builds from both copies; no build of a predecessor runs
// a second time anywhere.
func TestExecutionModeSharesDependentBuildOutputsAcrossChoreographers(t *testing.T) {
	skipDistributedModeOnWindows(t)
	for _, mode := range executionModeNamesAfterCompilation {
		t.Run(mode, func(t *testing.T) {
			assertExecutionOutputsReachConsumersOnOtherWorkers(t, mode)
		})
	}
}

// assertExecutionOutputsReachConsumersOnOtherWorkers drives the §28.7
// example in one mode and asserts what vector 8 requires of it.
func assertExecutionOutputsReachConsumersOnOtherWorkers(t *testing.T, mode string) {
	t.Helper()
	gate := filepath.Join(t.TempDir(), "consumers")
	rig := newExecutionOutputWorkspaceWith(t, func(repo *harness.Repo) string {
		return executionOutputBuild + ` &&
case "$DISPAT_PACKAGE" in
  ui) ` + stageRelationRendezvous(`"$DISPAT_IT_EXECUTION_GATE.ui"`,
			`"$DISPAT_IT_EXECUTION_GATE.docs"`) + ` ;;
  docs) ` + stageRelationRendezvous(`"$DISPAT_IT_EXECUTION_GATE.docs"`,
			`"$DISPAT_IT_EXECUTION_GATE.ui"`) + ` ;;
esac &&
` + repo.TsmarkScript("timeline.log", "$DISPAT_PACKAGE", 0)
	}, func(cfg *models.File) {
		cfg.RunOnly = &models.RunOnly{Build: models.RunOnlyWorker, Publish: models.RunOnlyBoth}
		cfg.Execution.Workers = append(cfg.Execution.Workers,
			models.ExecutionWorkerConfig{Name: executionThirdNode, Endpoint: cfg.Execution.Workers[0].Endpoint})
	})
	workers := rig.startWorkersHolding([]string{executionNode, executionSecondNode, executionThirdNode}, 1,
		executionGateEnv+"="+gate)

	args := append([]string{"release"}, executionModeArgs(mode)...)
	res := rig.repo.CommandEnv(rig.env(executionGateEnv+"="+gate), append(args, "--return-endpoint", rig.returnURL)...)

	require.Equal(t, 0, res.Code, "stdout:\n%s\nstderr:\n%s", res.Stdout, res.Stderr)
	for _, name := range executionWorkspacePackages {
		assert.Equal(t, 1, executionBuildCount(rig, name),
			"%s was built exactly once in the whole run: %v", name, rig.runs())
	}
	placed := rig.nodesByPackage()
	for _, name := range executionWorkspacePackages {
		assert.NotEqual(t, "orchestrator", placed[name], "%s built on a choreographer: %v", name, rig.runs())
	}
	assert.NotEqual(t, placed["ui"], placed["docs"],
		"the two consumers of assets built on two machines: %v", rig.runs())
	timeline := rig.repo.Timeline("timeline.log")
	// Each consumer waits for the other inside its build command. Completing
	// the release proves both commands were live together, independent of
	// scheduling delays between their claims.
	harness.AssertSequential(t, harness.Find(t, timeline, "assets"), harness.Find(t, timeline, "ui"))

	produced := executionProbeValues(rig, "inputs")
	require.Contains(t, produced, "assets")
	bundle := produced["assets"]
	assert.Contains(t, bundle, "0.1.0", "the bytes carry the version this run wrote")
	assert.Equal(t, bundle, produced["ui"], "ui read exactly the bytes assets produced")
	assert.Equal(t, bundle, produced["docs"], "and so did docs")
	assert.Equal(t, bundle+bundle, produced["app"], "app read both consumers' copies")

	published := executionProbeValues(rig, "publish")
	assert.Equal(t, bundle, published["assets"],
		"the orchestrator's own checkout holds what the node produced")
	for _, name := range []string{"ui", "docs"} {
		assert.Equal(t, bundle, published[name], "and %s's too", name)
	}
	assert.Equal(t, bundle+bundle, published["app"])

	assert.ElementsMatch(t,
		[]string{"assets@0.1.0", "ui@0.1.0", "docs@0.1.0", "app@0.1.0"}, rig.repo.TagList())
	assert.NotEmpty(t, rig.branches(), "signed task and ledger refs remain for recovery")
	assert.Empty(t, executionWorkerRefs(t, rig.origin), "and put none of them on the release remote")
	stopAll(t, workers)
}
