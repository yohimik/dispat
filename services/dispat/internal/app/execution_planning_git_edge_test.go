// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/kit/pkg/clock"
)

const (
	planningGitRecoveryConfig = "GIT_CONFIG_GLOBAL"
	planningGitRecoveryTag    = "core/v1.0.0"
	planningGitRecoveryHook   = "post-checkout"
	planningGitRecoveryAlias  = "different-source"
)

func TestPeerPlanningCheckoutRecoversFromLocalGitCheckoutAndRefFailures(t *testing.T) {
	f := newPeerSweepFixture(t)
	head := f.inputs.Repositories[0].PlannedHead
	recordGit(t, f.root, "tag", planningGitRecoveryTag, head)
	for _, tc := range []struct {
		name, hookBody, diagnostic string
	}{
		{name: "configured checkout hook refused", hookBody: "echo 'private checkout refused by test hook' >&2\nexit 1\n",
			diagnostic: "private planning Git checkout"},
		{name: "detached HEAD is locked", hookBody: "touch .git/HEAD.lock\n", diagnostic: "private planning Git reset"},
		{name: "pinned tag ref is locked", hookBody: "mkdir -p .git/refs/tags/core\ntouch .git/refs/tags/core/v1.0.0.lock\n",
			diagnostic: "private planning Git update-ref"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent, hooks := t.TempDir(), t.TempDir()
			configPath := filepath.Join(t.TempDir(), "gitconfig")
			require.NoError(t, os.WriteFile(filepath.Join(hooks, planningGitRecoveryHook),
				[]byte("#!/bin/sh\nset -eu\n"+tc.hookBody), 0o700))
			recordGit(t, f.root, "config", "--file", configPath, "core.hooksPath", hooks)
			t.Setenv(planningGitRecoveryConfig, configPath)
			options := planningMaterializationOptions{repositories: f.inputs.Repositories, sourceDirs: map[string]string{"": f.root},
				refs: []execution.PinnedNativeRef{{Name: planningGitRecoveryTag, Object: head}}, parentDir: parent, log: zerolog.Nop()}
			private, err := materializePlanningInputs(t.Context(), options)
			require.ErrorContains(t, err, tc.diagnostic)
			require.Nil(t, private)
			requirePlanningValidationEmptyCheckout(t, parent)
			require.Equal(t, head, recordGit(t, f.root, "rev-parse", "HEAD"))
			require.Equal(t, head, recordGit(t, f.root, "rev-parse", "refs/tags/"+planningGitRecoveryTag))

			require.NoError(t, os.Remove(filepath.Join(hooks, planningGitRecoveryHook)))
			private, err = materializePlanningInputs(t.Context(), options)
			require.NoError(t, err)
			defer func() { require.NoError(t, private.close()) }()
			require.Equal(t, head, recordGit(t, private.root, "rev-parse", "HEAD"))
			require.Equal(t, head, recordGit(t, private.root, "rev-parse", "refs/tags/"+planningGitRecoveryTag))
		})
	}
}

func TestPeerPlanningRefusesADifferentRepositoryOwnerOrCheckoutPath(t *testing.T) {
	f := newPlanningImportFixture(t)
	files, err := f.app.pinnedConfigFiles()
	require.NoError(t, err)
	invocation, err := f.app.pinnedInvocation()
	require.NoError(t, err)
	coordinates, err := f.app.capturePlanningRemotes(t.Context())
	require.NoError(t, err)
	f.app.planningRemotes = coordinates
	baseline := peerReleasePlanningOptions{
		Inputs: execution.PinnedRunInputs{Repositories: f.pinned.Repositories, RootRepository: config.ControlRepository,
			ConfigFiles: files, Invocation: invocation, RepositoryCoordinates: f.app.pinnedRepositoryCoordinates()},
		SourceDirs: f.roots, MaxPackBytes: planningImportBytes, Clock: clock.System{}, Log: zerolog.Nop(),
	}
	for _, tc := range []struct {
		name, want string
		edit       func(*testing.T, *peerReleasePlanningOptions)
	}{
		{name: "source belongs to a different owner", want: fmt.Sprintf(pinnedPlanningRepositoryOwnerMismatchErrorFormat, planningImportSource),
			edit: func(t *testing.T, o *peerReleasePlanningOptions) {
				o.Inputs.Repositories[1].Name = planningGitRecoveryAlias
				o.SourceDirs = map[string]string{config.ControlRepository: f.roots[config.ControlRepository],
					planningGitRecoveryAlias: f.roots[planningImportSource]}
				flags, err := parsePinnedInvocation(o.Inputs.Invocation)
				require.NoError(t, err)
				flags.Imports[0].Repository = planningGitRecoveryAlias
				o.Inputs.Invocation, err = json.Marshal(flags)
				require.NoError(t, err)
			}},
		{name: "a different signed spelling names the same checkout", want: fmt.Sprintf(pinnedPlanningRepositoryPathMismatchErrorFormat, planningImportSource),
			edit: func(_ *testing.T, o *peerReleasePlanningOptions) { o.Inputs.Repositories[1].Path += "/." }},
		{name: "imported config depends on an ambient reference", want: "escapes captured sources",
			edit: func(t *testing.T, o *peerReleasePlanningOptions) {
				ambient := filepath.Join(t.TempDir(), planningImportPolicy)
				writePlanningClosureFile(t, ambient, planningImportPolicyDocument)
				sourceConfig := filepath.Join(f.roots[planningImportSource], planningImportConfig)
				writePlanningClosureRef(t, sourceConfig, ambient)
				t.Cleanup(func() { writePlanningClosureRef(t, sourceConfig, planningImportPolicy) })
				sources, err := f.app.prePlanningSources(t.Context())
				require.NoError(t, err)
				capture, err := execution.CapturePinnedRunSources(t.Context(), execution.PinnedSourceCaptureOptions{
					Sources: sources, OpenRepository: f.app.openRepository, Store: f.app.git, Log: zerolog.Nop()})
				require.NoError(t, err)
				t.Cleanup(capture.Close)
				o.Inputs.Repositories = capture.Repositories
			}},
		{name: "captured concurrency disagrees with signed effective values", want: pinnedPlanningConcurrencyMismatch,
			edit: func(t *testing.T, o *peerReleasePlanningOptions) {
				flags, err := parsePinnedInvocation(o.Inputs.Invocation)
				require.NoError(t, err)
				flags.Concurrency, flags.ConcurrencySet = []int{2, 1}, true
				flags.EffectiveConcurrency = []int{1, 1}
				o.Inputs.Invocation, err = json.Marshal(flags)
				require.NoError(t, err)
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			options := baseline
			options.CheckoutDir = t.TempDir()
			options.Inputs.Repositories = slices.Clone(baseline.Inputs.Repositories)
			tc.edit(t, &options)
			peer, err := openPeerPlanningEnvironment(t.Context(), options)
			require.ErrorContains(t, err, tc.want)
			require.Nil(t, peer)
			requirePlanningValidationEmptyCheckout(t, options.CheckoutDir)
		})
	}
	baseline.CheckoutDir = t.TempDir()
	peer, err := openPeerPlanningEnvironment(t.Context(), baseline)
	require.NoError(t, err)
	require.Len(t, peer.app.workspace.Repositories, len(f.pinned.Repositories))
	require.NoError(t, peer.inputs.close())
	requirePlanningValidationEmptyCheckout(t, baseline.CheckoutDir)
}
