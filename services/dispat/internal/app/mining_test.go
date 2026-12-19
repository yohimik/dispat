// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"testing"
)

func TestMiningClosureRefusesUnknownAndTransitivePrivateInputs(t *testing.T) {
	p := &plan.Plan{Releases: map[string]*plan.Release{}, Providers: map[string][]string{"app": {"api"}, "api": {"lib"}}}
	for _, name := range []string{"app", "api", "lib", "unrelated"} {
		p.Releases[name] = &plan.Release{Pkg: &model.Package{Name: name, Repository: "public", RepoRoot: "/repo"}}
	}
	app := p.Releases["app"]
	p.Releases["unrelated"].Pkg.Repository = "private"
	require.NoError(t, checkMiningClosure(p, app))
	p.Releases["lib"].Pkg.Repository = "private"
	require.Error(t, checkMiningClosure(p, app))
	delete(p.Releases, "lib")
	require.Error(t, checkMiningClosure(p, app))
	app.Pkg.Repository = ""
	require.Error(t, checkMiningClosure(p, app))
}
