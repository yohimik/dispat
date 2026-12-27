//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/script"
)

func TestInterpretedSweepHandoffDiscardsCheckoutAfterFramePolicyRefusal(t *testing.T) {
	ctx := t.Context()
	f := newInterpretedRecoveryFixture(t)
	base := interpretedRecoveryOptions(t, f)
	planning := interpretedPlanningOptions(base)
	planning.Clock, planning.MaxPackBytes = f.ahead.app.clk, 1<<20
	for _, tc := range []struct {
		name, reason string
		alter        func(*peerSweepPlan, *execution.InterpretedRunOptions)
	}{
		{"mode cannot authorize input identity", "distribution-mode", func(_ *peerSweepPlan, o *execution.InterpretedRunOptions) {
			o.Bootstrap.Mode = "unknown-mode"
		}},
		{"selection damaged since derivation", pinnedPlanningSweepSelectionInvalidErrorText, func(_ *peerSweepPlan, o *execution.InterpretedRunOptions) {
			o.Bootstrap.PinnedInputs.Selection = []byte("{")
		}},
		{"private build cannot derive its local runtime frame", "invalid Docker image reference", func(peer *peerSweepPlan, _ *execution.InterpretedRunOptions) {
			pkg := peer.plan.Releases[interpretedRecoveryPackage].Pkg
			space := *pkg.Space
			// The private plan has not applied the pin this runtime requires.
			space.Runtime = &public.Runtime{Type: public.RuntimeDocker, Image: "golang:unresolved"}
			pkg.Space = &space
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			peer, _, err := derivePeerSweep(ctx, planning)
			require.NoError(t, err)
			require.DirExists(t, peer.inputs.root)
			opts := base
			tc.alter(peer, &opts)
			prepared, err := finishInterpretedSweep(peer, opts)
			require.ErrorContains(t, err, tc.reason)
			require.Nil(t, prepared)
			require.NoDirExists(t, peer.inputs.root)
		})
	}
	peer, _, err := derivePeerSweep(ctx, planning)
	require.NoError(t, err)
	prepared, err := finishInterpretedSweep(peer, base)
	require.NoError(t, err)
	require.DirExists(t, prepared.Dir)
	_, err = prepared.PrepareRequest(interpretedRecoveryTask, execution.ChoreographyVerifiedBindingState{})
	require.NoError(t, err)
	require.NoError(t, prepared.Close())
	require.NoDirExists(t, prepared.Dir)
}

func TestInterpretedSweepCannotExposeAFrameWithoutItsProviderOrScript(t *testing.T) {
	ctx := t.Context()
	f := newInterpretedRecoveryFixture(t)
	options := interpretedRecoveryOptions(t, f)
	planning := interpretedPlanningOptions(options)
	planning.Clock, planning.MaxPackBytes = f.ahead.app.clk, 1<<20
	peer, _, err := derivePeerSweep(ctx, planning)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, peer.close()) })
	const provider, providerTask = "provider", "provider:run"
	consumer := peer.plan.Releases[interpretedRecoveryPackage]
	providerPkg := *consumer.Pkg
	providerPkg.Name = provider
	peer.plan.Releases[provider] = &plan.Release{Pkg: &providerPkg}
	peer.plan.Providers = map[string][]string{interpretedRecoveryPackage: {provider}}
	peer.covered = append(peer.covered, provider)
	prepared, err := buildInterpretedSweepPlan(peer, options)
	require.NoError(t, err)

	request, err := prepared.PrepareRequest(interpretedRecoveryTask, execution.ChoreographyVerifiedBindingState{})
	require.ErrorContains(t, err, providerTask)
	require.Empty(t, request.Frame.Commands)

	state := execution.ChoreographyVerifiedBindingState{PredecessorOutputs: map[string][]plan.Output{providerTask: nil}}
	originalScripts := consumer.Pkg.Space.Scripts
	consumer.Pkg.Space.Scripts = nil
	request, err = prepared.PrepareRequest(interpretedRecoveryTask, state)
	require.ErrorContains(t, err, interpretedRecoveryTask)
	require.ErrorContains(t, err, "script")
	require.Empty(t, request.Frame.Commands)
	consumer.Pkg.Space.Scripts = originalScripts
	request, err = prepared.PrepareRequest(interpretedRecoveryTask, state)
	require.NoError(t, err)
	require.Equal(t, []string{script.AppendArgs(interpretedRecoveryCommand, []string{interpretedRecoveryArgument})}, request.Frame.Commands)
	require.Equal(t, consumer.Pkg.Dir, request.Dir)
}

func TestInterpretedSweepHandoffRetainsCanonicalEmptyArguments(t *testing.T) {
	ctx := t.Context()
	f := newInterpretedRecoveryFixture(t)
	options := interpretedRecoveryOptions(t, f)
	planning := interpretedPlanningOptions(options)
	planning.Clock, planning.MaxPackBytes = f.ahead.app.clk, 1<<20
	peer, _, err := derivePeerSweep(ctx, planning)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, peer.close()) })
	selection, _, err := peer.app.pinnedSweepDocuments(interpretedRecoveryScript,
		RunOptions{Args: []string{}, Window: WindowOptions{Since: options.Bootstrap.PinnedInputs.SinceAnchor.OID}}, peer.covered)
	require.NoError(t, err)
	options.Bootstrap.PinnedInputs.Selection = selection
	options.Carrier.Templates[0].Frame.Commands = []string{interpretedRecoveryCommand}
	built, err := buildInterpretedSweepPlan(peer, options)
	require.NoError(t, err)
	request, err := built.PrepareRequest(interpretedRecoveryTask, execution.ChoreographyVerifiedBindingState{})
	require.NoError(t, err)
	require.Equal(t, []string{interpretedRecoveryCommand}, request.Frame.Commands)

	var signed pinnedPlanningSelection
	require.NoError(t, json.Unmarshal(selection, &signed))
	signed.ArgsSHA256 = strings.Repeat("d", len(signed.ArgsSHA256))
	options.Bootstrap.PinnedInputs.Selection, err = json.Marshal(signed)
	require.NoError(t, err)
	built, err = buildInterpretedSweepPlan(peer, options)
	require.EqualError(t, err, interpretedSweepArgumentsMismatch)
	require.Nil(t, built)
}
