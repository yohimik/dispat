// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/ccme"
	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/mining"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/kit/pkg/clock"
)

func TestBondedReleaseGroupRefusesLocalFrameWithoutCoordinator(t *testing.T) {
	root := t.TempDir()
	market := &public.MarketplaceConfig{Enabled: true, Releases: true, OpenMarket: true, Visibility: "public",
		Rewards: &public.RewardConfig{PerTask: "2 S", MaximumPerRun: "1000 S", MaximumGasPerRun: "1 S"},
		Sonic:   &public.SonicConfig{}, Verification: &public.Verification{RequiredMatches: 2, MaximumMiners: 2}}
	settings := &public.ExecutionConfig{Workers: []public.ExecutionWorkerConfig{{}}, Decentralized: market}
	a := &App{cfg: &config.File{Execution: settings}}
	empty := &plan.Plan{}
	compiler := &release.Executor{}
	compiled, err := compiler.CompileTaskGraph(empty)
	require.NoError(t, err)
	require.Empty(t, compiled.TaskShapes())
	coordinator, err := a.preflightWorkers(t.Context(), releasePreflightRequest{plan: empty, compiled: compiled})
	require.NoError(t, err)
	require.Nil(t, coordinator)

	// The empty graph itself schedules nothing. Check the defensive local
	// fallback separately by exercising a selected frame with no coordinator.
	space := &model.Space{Name: "libs", BuildScript: []string{"build"}, BuildOutputs: []string{"dist"},
		BeforeBuildScript: []string{"one", "two"},
		StageScriptGroups: map[string][]model.ScriptSpan{"beforeBuild": {{Members: []model.ScriptMember{
			{Name: "one", Commands: []string{"one"}}, {Name: "two", Commands: []string{"two"}},
		}}}},
		Runtime:  &public.Runtime{Type: public.RuntimeDocker, Image: "stage.invalid/fixture@sha256:" + strings.Repeat("a", 64)},
		Runtimes: &public.Runtimes{Stages: map[string]public.Runtime{"beforeBuild": {Type: public.RuntimeOS}}},
		Mining:   &public.Mining{Placement: "miner"}}
	rel := &plan.Release{Pkg: &model.Package{Name: "core", Dir: root, Space: space, BuildWeight: 1, PublishWeight: 1},
		Current: ccme.Version{Major: 1}, Next: ccme.Version{Major: 1, Patch: 1}, Bump: ccme.BumpPatch, NewWork: true}
	selected := &plan.Plan{Order: []string{"core"}, Releases: map[string]*plan.Release{"core": rel}}
	session := mining.NewSession(root, settings, zerolog.Nop(), true)
	require.NotNil(t, session)
	defer session.Close()
	var commands []string
	executor := release.NewExecutor(clock.System{}, release.Executor{BuildConcurrency: 1, PublishConcurrency: 1,
		Runner: scriptRunnerFunc(func(_ context.Context, _, command string, _ []string, _, _ io.Writer) error {
			commands = append(commands, command)
			return nil
		}), Log: zerolog.Nop()})
	a.bindReleaseMining(executor, session, selected)
	mine := executor.MineStage
	var offers int
	executor.MineStage = func(ctx context.Context, rel *plan.Release, stage release.Stage, commands, workspace []string) (bool, []string, error) {
		offers++
		return mine(ctx, rel, stage, commands, workspace)
	}
	result := executor.Run(t.Context(), selected)["core"]
	require.NotNil(t, result)
	require.Equal(t, release.StatusFailed, result.Status)
	require.Empty(t, commands, "the different-runtime group must not run ahead of refusal")
	require.Zero(t, offers, "the local mining path must not begin preparing an offer")
	require.EqualError(t, result.Err, `build: a script group cannot be placed on bonded mining in this version (package "core", stage "build"). Use an ordered array or choose a non-bonded placement`)
}
