// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	dispatchCoveragePackage = "core"
	dispatchCoverageOutput  = "dist"
	dispatchCoverageRepo    = "external"
)

func TestDispatchRefusesForeignOutputRoots(t *testing.T) {
	root := t.TempDir()
	a := newTestApp(root, &config.File{}, zerolog.Nop())
	validDir := filepath.Join(root, dispatchCoveragePackage)
	pkg := &model.Package{Name: dispatchCoveragePackage, Dir: validDir, Repository: dispatchCoverageRepo,
		Space: &model.Space{BuildOutputs: []string{dispatchCoverageOutput}}}
	pl := &plan.Plan{Releases: map[string]*plan.Release{pkg.Name: {Pkg: pkg}}}
	c := &execution.Coordinator{}

	err := a.openDispatch(t.Context(), c, pl)
	require.ErrorContains(t, err, "source repository of core is absent from its input closure")
	pkg.Repository = ""
	pkg.Dir = t.TempDir()
	err = a.openDispatch(t.Context(), c, pl)
	require.ErrorContains(t, err, "output roots of core lie outside source repository")

	pkg.Dir = validDir
	roots, packages, err := a.dispatchOutputRoots(pl, a.resolveInputSources(pl))
	require.NoError(t, err)
	relative := filepath.ToSlash(filepath.Join(pkg.Name, dispatchCoverageOutput))
	require.Equal(t, map[string][]string{root: {relative}}, roots)
	require.Equal(t, map[string][]string{pkg.Name: {relative}}, packages)
}
