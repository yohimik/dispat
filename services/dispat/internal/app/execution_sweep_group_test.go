// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package app

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestSweepMemberFrameBindsTypedExportWithoutPrivateCheckout(t *testing.T) {
	typed := plan.Output{Name: "FILE", Value: "/first/out/a", Source: "core:run:wide"}
	literal := plan.Output{Name: "STRING", Value: typed.Value, Source: "core:run:other"}
	rel := &plan.Release{Pkg: &model.Package{Name: "api", Space: &model.Space{Name: "libs"}},
		Outputs: []plan.Output{typed, literal}}
	opts := release.ComputedSweepFrameEnvOptions{Visible: rel, Package: rel.Pkg.Name, Stage: "run:checks",
		Plan: &plan.Plan{Releases: map[string]*plan.Release{"api": rel}}}
	base := release.ComputedSweepFrameEnv(opts)
	state := execution.ChoreographyVerifiedBindingState{
		VerifiedCarriedExports: make(map[plan.Output]execution.ChoreographyVerifiedCarriedExport)}
	require.Equal(t, base, sweepFrameEnv(opts, state))
	carried := execution.ChoreographyVerifiedCarriedExport{Signed: execution.ExportedValue{
		Name: typed.Name, Source: typed.Source, DeclaredPath: &execution.ExportedDeclaredPath{
			Package: "core", Root: "out", Relative: "a"}}}
	state.VerifiedCarriedExports[typed] = carried
	require.Equal(t, base, sweepFrameEnv(opts, state), "ordinary typed exports retain their frame")
	carried.IsSweepMember = true
	state.VerifiedCarriedExports[typed] = carried
	before := slices.Clone(rel.Outputs)
	first := sweepFrameEnv(opts, state)
	require.Equal(t, before, rel.Outputs)
	require.Contains(t, first, "DISPAT_OUTPUT_FILE=")
	require.Contains(t, first, "DISPAT_ARTIFACT_FILE=")
	require.Contains(t, first, "DISPAT_OUTPUT_STRING="+literal.Value)
	require.Contains(t, first, "DISPAT_ARTIFACT_STRING="+literal.Value)
	require.Contains(t, first, "DISPAT_OUTPUT_SOURCE_FILE="+typed.Source)
	remote := typed
	remote.Value = "/other/out/a"
	rel.Outputs[0] = remote
	require.NotEqual(t, first, sweepFrameEnv(opts, state), "a different unverified value cannot be blanked")
	state.VerifiedCarriedExports[remote] = carried
	require.Equal(t, first, sweepFrameEnv(opts, state))
}
