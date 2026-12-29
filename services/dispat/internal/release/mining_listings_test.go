// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/ccme"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestMiningListingsCarryOnlyPlannedValues(t *testing.T) {
	p := mkPlan(planSpec{
		Names: []string{"provider", "consumer"},
		Deps:  map[string][]string{"consumer": {"provider"}},
	})
	consumer := p.Releases["consumer"]
	consumer.Pkg.Repository = "control"
	consumer.Pkg.Space.Env = []string{"DISPAT_CAPSULE_SECRET=static"}
	consumer.Outputs = []plan.Output{{Name: "PRIVATE", Value: "produced"}}
	consumer.Units = []*ccme.Unit{
		{Header: ccme.Header{Description: "publish x=y"}, Bump: ccme.BumpPatch},
		{Header: ccme.Header{Description: "publish z"}, Bump: ccme.BumpPatch},
	}
	runner := &fakeRunner{}
	execution := newRunFor(p, map[string]bool{"provider": true, "consumer": true}, runner)
	execution.results["provider"].Status = StatusFailed
	require.NotEmpty(t, envValue(t, execution.wsVars, "DISPAT_INTERNAL_WORKSPACE_OWNERS"))

	captured := MiningListings(p, consumer, "build", execution.wsVars)

	require.IsIncreasing(t, listingEnvironmentKeys(captured))
	require.Equal(t, "consumer", envValue(t, captured, "DISPAT_PACKAGE"))
	require.Equal(t, "build", envValue(t, captured, "DISPAT_STAGE"))
	require.Equal(t, "publish x=y\npublish z", envValue(t, captured, "DISPAT_FIXES"))
	require.Equal(t, "", envValue(t, captured, "DISPAT_FEATURES"))
	require.Equal(t, "PROVIDER CONSUMER", envValue(t, captured, "DISPAT_WORKSPACE_PACKAGES"))
	require.Equal(t, "PROVIDER", envValue(t, captured, "DISPAT_UPDATED_PACKAGES"))
	require.Equal(t, "provider: 1.0.0 -> 1.0.1", envValue(t, captured, "DISPAT_DEPENDENCIES"))
	for _, key := range []string{"DISPAT_INTERNAL_WORKSPACE_OWNERS", "DISPAT_CAPSULE_SECRET", "DISPAT_OUTPUTS", "DISPAT_OUTPUT_PRIVATE"} {
		assertEnvUnset(t, captured, key, "not part of the signed planning inputs")
	}
	require.Equal(t, "", envValue(t, updatedEnv(liveProviderUpdates("consumer", p, execution.results)), "DISPAT_UPDATED_PACKAGES"))
	require.NotEmpty(t, envValue(t, execution.wsVars, "DISPAT_INTERNAL_WORKSPACE_OWNERS"), "capture must not mutate the shared workspace")
	p.Releases["provider"].Next.Patch++
	require.Equal(t, "1.0.1", envValue(t, captured, "DISPAT_UPDATED_PROVIDER_NEW_VERSION"))
}

func TestReleaseMiningFallbackReusesCapturedListings(t *testing.T) {
	p := mkPlan(planSpec{
		Names: []string{"provider", "consumer"},
		Deps:  map[string][]string{"consumer": {"provider"}},
	})
	runner := &fakeRunner{}
	execution := newRunFor(p, map[string]bool{"provider": true, "consumer": true}, runner)
	build := task{"consumer", taskBuild, ""}
	tc := &taskCtx{run: execution, t: build, rel: p.Releases["consumer"],
		stage: execution.plans["consumer"].stage(build), log: execution.runLog}
	var captured []string
	execution.MineStage = func(_ context.Context, rel *plan.Release, stage Stage, commands, workspace []string) (bool, []string, error) {
		require.Equal(t, []string{"build"}, commands)
		captured = MiningListings(p, rel, stage.Name, workspace)
		// The provider fails in the admission window. Ordinary commands now
		// see the live result, but the fallback keeps the offered values.
		execution.results["provider"].Status = StatusFailed
		tc.updates = liveProviderUpdates("consumer", p, execution.results)
		return false, append(captured, rel.OutputVars()...), nil
	}

	require.NoError(t, tc.runStageCommands(t.Context(), tc.stage, taskBuild, []string{"build"}))
	local := runner.envs["build consumer"]
	require.Equal(t, captured, local[:len(captured)])
	require.Equal(t, "PROVIDER", envValue(t, local, "DISPAT_UPDATED_PACKAGES"))
	require.Equal(t, "", envValue(t, local, "DISPAT_OUTPUTS"))
	require.NotEmpty(t, envValue(t, local, "DISPAT_OUTPUT"))

	execution.MineStage = nil
	require.NoError(t, tc.runStageCommands(t.Context(), tc.stage, taskBuild, []string{"build"}))
	require.Equal(t, "", envValue(t, runner.envs["build consumer"], "DISPAT_UPDATED_PACKAGES"))
}

func listingEnvironmentKeys(environment []string) []string {
	keys := make([]string, 0, len(environment))
	for _, pair := range environment {
		key, _, _ := strings.Cut(pair, "=")
		keys = append(keys, key)
	}
	return keys
}
