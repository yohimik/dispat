//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestInterpretedReleaseCleansPrivateCheckoutAfterGraphBindingFailure(t *testing.T) {
	initial, _, _ := choreographySpecsErrorsFixture(t, "")
	ctx, log := t.Context(), zerolog.Nop()
	path := filepath.Join(initial.root, "dispat.json")
	document, err := os.ReadFile(path)
	require.NoError(t, err)
	var cfg map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(document, &cfg))
	cfg["execution"] = json.RawMessage(`{"maxAttempts":1}`)
	document, err = json.Marshal(cfg)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, document, 0o644))
	fixtureGit(t, initial.root, "add", "dispat.json")
	fixtureGit(t, initial.root, "commit", "-qm", "configure release execution")

	settings, err := config.Load(path, nil)
	require.NoError(t, err)
	a := newTestApp(initial.root, settings, log)
	selected, err := a.selectedPlan(ctx, ReleaseOptions{})
	require.NoError(t, err)
	compiled, err := (&release.Executor{PublishGroup: publishByRepository,
		PublishLanes: a.resolvePublishLanes(nil)}).CompileTaskGraph(selected)
	require.NoError(t, err)
	require.NoError(t, a.includePreparedReleaseGraph(selected, compiled))
	planDigest, err := a.calculatePlanDigest(ctx, selected, ReleaseOptions{})
	require.NoError(t, err)
	head := recordGit(t, a.root, "rev-parse", "HEAD")
	a.plannedHeads = map[string]string{"": head}
	pinned, err := execution.CapturePinnedRunSources(ctx, execution.PinnedSourceCaptureOptions{
		Sources:        a.resolveInputSources(selected)(graphRecoveryCore),
		OpenRepository: func(string) *gitx.LocalGitx { return a.git }, Store: a.git, Log: log,
	})
	require.NoError(t, err)
	t.Cleanup(pinned.Close)
	configFiles, err := a.pinnedConfigFiles()
	require.NoError(t, err)
	invocation, err := a.pinnedInvocation()
	require.NoError(t, err)
	selection, policy, err := a.pinnedReleaseDocuments(ReleaseOptions{})
	require.NoError(t, err)
	bootstrap := execution.RunBootstrap{
		Mode:     string(execution.DistributionInterpretation),
		Protocol: execution.ChoreographyBootstrapProtocol(execution.DistributionInterpretation),
		ChoreographyRunBinding: execution.ChoreographyRunBinding{
			Run: execution.FormatRunID(), Generation: reconcileRecoveryGeneration,
			PlanDigest: planDigest, GraphDigest: compiled.Digest()},
		JoinPolicy: execution.ChoreographyJoinPolicy{MaxAttempts: settings.Execution.ResolveMaxAttempts()},
		PinnedInputs: execution.PinnedRunInputs{
			Repositories: pinned.Repositories, ConfigFiles: configFiles,
			Invocation: invocation, Selection: selection, Options: policy},
	}
	budgets, err := releaseChoreographyBudgets(compiled, settings.BuildConcurrency, settings.PublishConcurrency)
	require.NoError(t, err)
	options := execution.InterpretedRunOptions{
		Bootstrap:      bootstrap,
		Carrier:        execution.ChoreographyGraphCarrier{SemanticGraphDigest: compiled.Digest()},
		Roster:         execution.ChoreographyRuntimeRoster{Nodes: choreographySpecsErrorsRoster(choreographySpecsErrorsCapacity), Budgets: budgets},
		ObjectStoreDir: a.root, CheckoutDir: t.TempDir(),
	}
	for _, tc := range []struct {
		name, want string
		mismatch   bool
		change     func(*execution.InterpretedRunOptions)
	}{
		{"private plan changed", pinnedPlanningPeerGraphMismatchErrorText, true,
			func(o *execution.InterpretedRunOptions) { o.Carrier.SemanticGraphDigest = "foreign-digest" }},
		{"retry policy changed", interpretedRetryPolicyMismatchError, true,
			func(o *execution.InterpretedRunOptions) { o.Bootstrap.JoinPolicy.RetryAfterUncertainAttempt = true }},
		{"signed budget changed", choreographyRetainedReleaseBudgetMismatchErrorText, false,
			func(o *execution.InterpretedRunOptions) {
				o.Roster.Budgets = slices.Clone(o.Roster.Budgets)
				o.Roster.Budgets[0].Capacity++
			}},
		{"unsupported bootstrap protocol", "protocol", false,
			func(o *execution.InterpretedRunOptions) { o.Bootstrap.Protocol = 0 }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fault := options
			tc.change(&fault)
			derived, err := a.prepareInterpretedRelease(ctx, fault)
			require.ErrorContains(t, err, tc.want)
			require.Equal(t, tc.mismatch, execution.IsInterpretedMismatch(err))
			require.Nil(t, derived)
			require.Empty(t, listInterpretedRecoveryCheckouts(t, options.CheckoutDir))
		})
	}
	derived, err := a.prepareInterpretedRelease(ctx, options)
	require.NoError(t, err)
	t.Cleanup(func() {
		if derived != nil {
			require.NoError(t, derived.Close())
		}
	})
	require.DirExists(t, derived.Dir)
	require.Equal(t, compiled.Digest(), derived.SemanticGraphDigest)
	index := slices.IndexFunc(derived.Templates,
		func(template execution.ChoreographyCompiledTemplate) bool {
			return template.Kind == execution.KindBuild
		})
	require.NotEqual(t, -1, index)
	build := derived.Templates[index]
	require.Equal(t, graphRecoveryCore, derived.Contexts[build.Task].Package)
	frame, err := derived.PrepareRequest(build.Task, execution.ChoreographyVerifiedBindingState{})
	require.NoError(t, err)
	require.Equal(t, build.Frame.Commands, frame.Frame.Commands)
	require.Equal(t, derived.Contexts[build.Task].SourceRoot, frame.Dir)
	require.NoError(t, derived.Close())
	derived = nil
	require.Empty(t, listInterpretedRecoveryCheckouts(t, options.CheckoutDir))
}
