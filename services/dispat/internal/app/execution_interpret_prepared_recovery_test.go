// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	interpretedPreparedProvider = "assets"
	interpretedPreparedTask     = "assets:prepare"
	interpretedPreparedConsumer = "core"
	interpretedPreparedStage    = "build"
	interpretedPreparedCommand  = "echo build"
	interpretedPreparedOutput   = "artifact"
	interpretedPreparedIncoming = "from-predecessor"
	interpretedPreparedOwn      = "from-provider"
	interpretedPreparedManifest = `{"name":"core","version":"0.0.0"}`
	interpretedPreparedConfig   = `{
	  "execution":{"maxAttempts":1},
	  "scripts":{"build":"echo build"},
	  "spaces":{"libs":{"path":["packages"],"flow":{"build":["build"]}}}
	}`
)

func TestHeldInterpretedReleaseRendersAnUnreleasingPreparedProvider(t *testing.T) {
	root, _ := guardRepo(t, &config.File{})
	coreDir := filepath.Join(root, "packages", interpretedPreparedConsumer)
	require.NoError(t, os.MkdirAll(coreDir, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "dispat.json"), []byte(interpretedPreparedConfig), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(coreDir, "package.json"), []byte(interpretedPreparedManifest), 0o644))
	fixtureGit(t, root, "add", "-A")
	fixtureGit(t, root, "commit", "-qm", "fix(core): add the release consumer")
	cfg, err := config.Load(filepath.Join(root, "dispat.json"), nil)
	require.NoError(t, err)
	a := newTestApp(root, cfg, zerolog.Nop())
	selected, err := a.selectedPlan(t.Context(), ReleaseOptions{})
	require.NoError(t, err)
	compiled, err := (&release.Executor{}).CompileTaskGraph(selected)
	require.NoError(t, err)
	core := selected.Releases[interpretedPreparedConsumer]
	require.NotNil(t, core)
	provider := &plan.Release{Pkg: &model.Package{Name: interpretedPreparedProvider,
		Dir: filepath.Join(root, "packages", interpretedPreparedProvider), Space: core.Pkg.Space, BuildWeight: interpretedRecoveryCapacity}}
	require.NoError(t, includeDiscoveredPreparedReleaseGraph(compiled, []execution.ChoreographyPreparedTask{{
		ReservationTask: execution.ReservationTask{Task: interpretedPreparedTask, Kind: execution.KindPrepare,
			Placement: execution.PlacementAnyNode},
		Package: interpretedPreparedProvider, Release: provider, Weight: interpretedRecoveryCapacity,
		Consumers: []execution.ChoreographyPreparedConsumer{{Package: interpretedPreparedConsumer, Stage: interpretedPreparedStage}},
	}}))
	require.NotContains(t, selected.Releases, interpretedPreparedProvider)
	budgets, err := releaseChoreographyBudgets(compiled, cfg.BuildConcurrency, cfg.PublishConcurrency)
	require.NoError(t, err)
	options := execution.InterpretedRunOptions{
		Bootstrap: execution.RunBootstrap{Mode: interpretedModeName,
			Protocol:   execution.ChoreographyBootstrapProtocol(execution.DistributionInterpretation),
			JoinPolicy: execution.ChoreographyJoinPolicy{MaxAttempts: cfg.Execution.ResolveMaxAttempts()}},
		Roster: execution.ChoreographyRuntimeRoster{Budgets: budgets, Nodes: []execution.ChoreographyRuntimeNode{
			{Name: interpretedRecoveryNode, Capacity: interpretedRecoveryCapacity, First: true,
				Platform: "linux/amd64", AuthorityID: interpretedRecoveryAuthority},
		}},
	}
	result, err := a.holdReleasePlan(selected, compiled)(options)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.NoError(t, result.Close())
	require.Equal(t, provider.Pkg.Dir, result.Contexts[interpretedPreparedTask].SourceRoot)
	state := execution.ChoreographyVerifiedBindingState{PredecessorOutputs: map[string][]plan.Output{
		"previous": {{Name: interpretedPreparedOutput, Value: interpretedPreparedIncoming}},
	}}
	request, err := result.PrepareRequest(interpretedPreparedTask, state)
	require.NoError(t, err)
	require.Equal(t, provider.Pkg.Name, request.Release.Pkg.Name)
	require.Equal(t, []string{interpretedPreparedCommand}, request.Frame.Commands)
	require.Equal(t, []plan.Output{{Name: interpretedPreparedOutput, Value: interpretedPreparedIncoming}}, request.Release.Outputs)
	outputs, err := result.Accumulate(interpretedPreparedTask, state.PredecessorOutputs,
		[]plan.Output{{Name: interpretedPreparedOutput, Value: interpretedPreparedOwn}})
	require.NoError(t, err)
	require.Equal(t, []plan.Output{{Name: interpretedPreparedOutput, Value: interpretedPreparedOwn}}, outputs)
	require.Empty(t, provider.Outputs)

	options.Bootstrap.JoinPolicy.MaxAttempts = interpretedRecoveryNextAttempt
	refused, err := a.holdReleasePlan(selected, compiled)(options)
	require.ErrorContains(t, err, interpretedRetryPolicyMismatchError)
	require.True(t, execution.IsInterpretedMismatch(err))
	require.Nil(t, refused)
}
