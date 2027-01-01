// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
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

func TestBondedReleaseGroupRefusesBeforeItsFrameOrOffer(t *testing.T) {
	for _, tc := range []struct {
		name, groupPhase         string
		edit                     func(*model.Space, *public.MarketplaceConfig)
		worker, fallback, refuse bool
		wantLocal, wantMine      bool
	}{
		{name: "grouped command", groupPhase: "build", refuse: true},
		{name: "before group with a plain command and different runtime", groupPhase: "beforeBuild", refuse: true,
			edit: func(space *model.Space, _ *public.MarketplaceConfig) {
				space.Runtime = &public.Runtime{Type: public.RuntimeDocker, Image: "stage-image"}
				space.Runtimes = &public.Runtimes{Stages: map[string]public.Runtime{"beforeBuild": {Type: public.RuntimeOS}}}
			}},
		{name: "post group with a plain command", groupPhase: "postBuild", refuse: true},
		{name: "hook only", groupPhase: "beforeBuild", refuse: true,
			edit: func(space *model.Space, _ *public.MarketplaceConfig) { space.BuildScript = nil }},
		{name: "bonded ordinary sequence", wantMine: true, wantLocal: true,
			edit: func(space *model.Space, _ *public.MarketplaceConfig) {
				space.BuildScript = []string{"build one", "build two"}
			}},
		{name: "ordinary paid miner with a group", groupPhase: "build", wantMine: true, wantLocal: true,
			edit: func(space *model.Space, market *public.MarketplaceConfig) {
				market.Visibility = "private"
				space.Runtime = &public.Runtime{Type: public.RuntimeDocker,
					Image: "stage.invalid/test@sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}
				space.Runtimes = &public.Runtimes{Stages: map[string]public.Runtime{"beforeBuild": {Type: public.RuntimeOS}}}
			}},
		{name: "local stage policy", groupPhase: "build", wantLocal: true,
			edit: func(space *model.Space, _ *public.MarketplaceConfig) {
				space.Mining.Stages = map[string]public.Mining{"BUILD": {Placement: "local"}}
			}},
		{name: "orchestrator pin", groupPhase: "build", wantLocal: true,
			edit: func(space *model.Space, _ *public.MarketplaceConfig) {
				space.RunOnly = &public.RunOnly{Build: public.RunOnlyOrchestrator}
			}},
		{name: "worker actually owns the frame", groupPhase: "beforeBuild", worker: true},
		{name: "worker placement returns the frame to the local path", groupPhase: "beforeBuild",
			worker: true, fallback: true, refuse: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			space := &model.Space{Name: "libs", BuildScript: []string{"build"}, BuildOutputs: []string{"dist"},
				BeforeBuildScript: []string{"before"}, PostBuildScript: []string{"after"},
				Mining: &public.Mining{Placement: "miner"}}
			if tc.groupPhase != "" {
				space.StageScriptGroups = map[string][]model.ScriptSpan{tc.groupPhase: {{Members: []model.ScriptMember{
					{Name: "a", Commands: []string{"one"}}, {Name: "b", Commands: []string{"two"}},
				}}}}
			}
			market := &public.MarketplaceConfig{Enabled: true, Releases: true, Visibility: "public", OpenMarket: true,
				Rewards: &public.RewardConfig{PerTask: "2 S", MaximumPerRun: "1000 S", MaximumGasPerRun: "1 S"},
				Sonic:   &public.SonicConfig{}, Verification: &public.Verification{RequiredMatches: 2, MaximumMiners: 2}}
			if tc.edit != nil {
				tc.edit(space, market)
			}
			root := t.TempDir()
			rel := &plan.Release{Pkg: &model.Package{Name: "core", Dir: root, Space: space, BuildWeight: 1, PublishWeight: 1},
				Current: ccme.Version{Major: 1}, Next: ccme.Version{Major: 1, Patch: 1}, Bump: ccme.BumpPatch, NewWork: true}
			pl := &plan.Plan{Order: []string{"core"}, Releases: map[string]*plan.Release{"core": rel}}
			a := &App{}
			var mu sync.Mutex
			var calls []string
			executor := release.NewExecutor(clock.System{}, release.Executor{BuildConcurrency: 1, PublishConcurrency: 1,
				Runner: scriptRunnerFunc(func(_ context.Context, _, command string, _ []string, _, _ io.Writer) error {
					mu.Lock()
					defer mu.Unlock()
					calls = append(calls, command)
					return nil
				}), Log: zerolog.Nop()})
			session := mining.NewSession(root, &public.ExecutionConfig{Decentralized: market}, zerolog.Nop(), true)
			executor.CheckMineStage = func(rel *plan.Release, stage release.Stage) error {
				return a.refuseBondedStageGroup(session, rel, stage)
			}
			var mineCalls int
			executor.MineStage = func(context.Context, *plan.Release, release.Stage, []string, []string) (bool, []string, error) {
				mineCalls++
				_, policy, _ := public.FoldLookup(space.Mining.Stages, "build")
				mines := policy.Placement != "local" && space.RunOnly.ResolveBuild() != public.RunOnlyOrchestrator
				return mines, nil, nil
			}
			var preparedFrames int
			if tc.refuse {
				executor.PrepareMinedStage = func(release.MinedStageRequest) *release.MinedStagePlan {
					preparedFrames++
					return nil
				}
			}
			minesGroup := tc.wantMine && tc.groupPhase != ""
			if minesGroup {
				a.bindReleaseMining(executor, session, pl)
				prepare := executor.PrepareMinedStage
				require.NotNil(t, prepare)
				executor.PrepareMinedStage = func(request release.MinedStageRequest) *release.MinedStagePlan {
					require.Equal(t, []string{"before"}, request.Frame.Before)
					frame := selectGroupedMinedFrame(request.Release.Pkg.Space, request.Stage, request.Frame)
					require.NotNil(t, frame)
					require.Empty(t, frame.Commands, "the miner receives a group without flat commands")
					require.Equal(t, space.StageScriptGroups[tc.groupPhase], frame.CommandSpans)
					require.Empty(t, frame.Before, "the host hook stays on the first node")
					require.Equal(t, []string{"after"}, frame.After)

					selected := prepare(request)
					require.NotNil(t, selected)
					require.False(t, selected.IsBeforeMined)
					require.True(t, selected.IsAfterMined)
					selected.Run = func(context.Context) error {
						mineCalls++
						return nil
					}
					return selected
				}
			}
			if tc.worker {
				executor.Remote = bondedStageRefusalWorker{t: t, fallback: tc.fallback}
			}
			result := executor.Run(t.Context(), pl)["core"]
			require.NotNil(t, result)
			if tc.refuse {
				require.Equal(t, release.StatusFailed, result.Status)
				require.ErrorContains(t, result.Err, `a script group cannot be placed on bonded mining in this version (package "core", stage "build"). Use an ordered array or choose a non-bonded placement`)
				require.Empty(t, calls)
				require.Zero(t, mineCalls, "the miner opening path must remain untouched")
				require.Zero(t, preparedFrames, "refusal precedes even preparing the signed frame")
				return
			}
			require.NoError(t, result.Err)
			if tc.wantLocal {
				require.Contains(t, calls, "before")
			} else {
				require.Empty(t, calls)
			}
			if minesGroup {
				require.Equal(t, []string{"before"}, calls, "only the different-runtime hook runs locally")
			}
			if tc.wantMine {
				require.Equal(t, 1, mineCalls)
			} else if tc.worker {
				require.Zero(t, mineCalls)
			} else {
				require.Contains(t, calls, "one")
				require.Contains(t, calls, "two")
			}
		})
	}
}

type bondedStageRefusalWorker struct {
	t        *testing.T
	fallback bool
}

func (bondedStageRefusalWorker) Guard(context.Context, string, string) (func(), error) {
	return func() {}, nil
}

func (w bondedStageRefusalWorker) Stage(ctx context.Context, request release.StageRequest, here release.LocalFrame,
	_ func(context.Context) error) (release.StageOutcome, error) {
	if request.Descriptor.Name != "build" || w.fallback {
		what, err := here(ctx)
		return release.StageOutcome{LocalFailure: what}, err
	}
	w.t.Helper()
	require.Len(w.t, request.Frame.BeforeSpans, 1)
	require.Len(w.t, request.Frame.BeforeSpans[0].Members, 2)
	return release.StageOutcome{Node: "offline-worker"}, nil
}

func TestBondedReleaseGroupUsesEffectiveOfferPolicy(t *testing.T) {
	market := &public.MarketplaceConfig{Enabled: true, Releases: true, Tasks: true, Visibility: "public", OpenMarket: true,
		Rewards: &public.RewardConfig{PerTask: "2 S", MaximumPerRun: "1000 S", MaximumGasPerRun: "1 S"},
		Sonic:   &public.SonicConfig{}, Verification: &public.Verification{RequiredMatches: 2, MaximumMiners: 2},
		Repositories: map[string]public.MiningSource{
			"linked": {URL: "https://example.invalid/fixture.git", Visibility: "private"},
		}, Pools: map[string]public.MinerPool{"pinned": {Visibility: "private"}}}
	cfg := &public.ExecutionConfig{Decentralized: market}
	root := t.TempDir()
	releases := mining.NewSession(root, cfg, zerolog.Nop(), true)
	rule := &public.Mining{Placement: "miner"}
	require.True(t, releases.IsBondedReleaseStage(rule, "", ""))
	require.False(t, releases.IsBondedReleaseStage(rule, "LINKED", root), "the linked source's visibility overrides the root")
	require.False(t, releases.IsBondedReleaseStage(&public.Mining{Placement: "miner", Pool: "pinned"}, "", ""))
	require.False(t, releases.IsBondedReleaseStage(&public.Mining{Placement: "miner", Reward: "0 S"}, "", ""))
	require.False(t, mining.NewSession(root, cfg, zerolog.Nop(), false).IsBondedReleaseStage(rule, "", ""),
		"run sweeps keep their existing paid member path")
}

func TestBondedReleasePlanRefusesLaterGroupBeforeTheRunStarts(t *testing.T) {
	for _, tc := range []struct{ name, flow string }{
		{"grouped command", `"build":"early","test":"checks"`},
		{"grouped hook", `"build":"early","test":"plain","beforeTest":"checks"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			witness := filepath.Join(t.TempDir(), "before-all-ran")
			packageRoot := filepath.Join(root, "packages", "core")
			require.NoError(t, os.MkdirAll(packageRoot, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(packageRoot, "package.json"),
				[]byte(`{"name":"core","version":"1.0.0"}`), 0o600))
			const configSource = `{
  "unsafeDisableLock": true,
  "scripts": {"early": "true", "plain": "true", "one": "true", "two": "true",
              "checks": {"group":["one","two"]}, "witness": %q},
  "run": {"beforeAll": "witness"},
  "execution": {"decentralized": {
    "enabled": true, "releases": true, "openMarket": true, "visibility": "public",
    "verification": {"requiredMatches": 2, "maximumMiners": 2},
    "rewards": {"perTask": "2 S", "maximumPerRun": "1000 S", "maximumGasPerRun": "1 S"},
    "sonic": {"chainId": 146, "rpcEnv": "MISSING_F1_BONDED_PLAN_RPC",
              "signerEnv": "MISSING_F1_BONDED_PLAN_SIGNER", "marketplace": "0x0000000000000000000000000000000000000001"}
  }},
  "spaces": {"libs": {"path": "packages", "mining": {"placement": "miner"}, "flow": {%s}}}
}`
			cfgPath := filepath.Join(root, "dispat.json")
			t.Setenv("MISSING_F1_BONDED_PLAN_RPC", "")
			t.Setenv("MISSING_F1_BONDED_PLAN_SIGNER", "")
			require.NoError(t, os.WriteFile(cfgPath, []byte(fmt.Sprintf(configSource, fmt.Sprintf("touch %q", witness), tc.flow)), 0o600))
			fixtureGit(t, root, "init", "-q")
			fixtureGit(t, root, "config", "user.name", "Test")
			fixtureGit(t, root, "config", "user.email", "test@example.com")
			fixtureGit(t, root, "add", "-A")
			fixtureGit(t, root, "commit", "-qm", "fix(core): release fixture")
			cfg, err := config.Load(cfgPath, nil)
			require.NoError(t, err)
			a := newTestApp(root, cfg, zerolog.Nop())
			results, err := a.Release(t.Context(), ReleaseOptions{})
			require.EqualError(t, err, `a script group cannot be placed on bonded mining in this version (package "core", stage "test"). Use an ordered array or choose a non-bonded placement`)
			require.Nil(t, results, "the earlier ordinary stage was never dispatched")
			require.NoFileExists(t, witness, "planning refused before the run's first hook")
		})
	}
}
