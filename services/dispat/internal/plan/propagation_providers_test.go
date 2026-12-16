// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package plan

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/model"
)

// TestPropagationProvidersAreTheEdgesAContributionTravels: vector 79's
// workspace, `docs` consuming `ui` under optionalDependencies and `ui`
// consuming `core`, with a test-only edge and one pair declared twice. The
// plan from `feat(core)^^` owes `docs` `core`'s contribution through `ui`;
// the propagation index holds the optional edge, which publish.blockingKinds
// leaves out, and neither the devDependencies edge nor a second copy of the
// pair, so §19.3 can follow the contribution from `core` to `docs`.
func TestPropagationProvidersAreTheEdgesAContributionTravels(t *testing.T) {
	libs := &model.Space{Name: "libs"}
	pkgs := []*model.Package{
		{Name: "core", Dir: "/r/core", Space: libs},
		{Name: "ui", Dir: "/r/ui", Space: libs},
		{Name: "docs", Dir: "/r/docs", Space: libs},
		{Name: "tool", Dir: "/r/tool", Space: libs},
	}
	deps := []model.Dependency{
		{Consumer: "ui", Provider: "core"},
		{Consumer: "ui", Provider: "core", Kind: model.KindPeerDependencies},
		{Consumer: "docs", Provider: "ui", Kind: model.KindOptionalDependencies},
		{Consumer: "docs", Provider: "tool", Kind: model.KindDevDependencies},
	}
	git := newFakeGit(
		commit{sha: "c1", message: "chore: base"},
		commit{sha: "c2", message: "feat(core)^^: x"},
	).tag("core", "1.0.0", "c1").tag("ui", "1.0.0", "c1").tag("docs", "1.0.0", "c1").tag("tool", "1.0.0", "c1")
	p, err := Compute(context.Background(), git, Options{Packages: pkgs, Dependencies: deps, Root: "/r"})
	require.NoError(t, err)

	assert.Equal(t, []string{"core"}, p.PropagationProviders["ui"], "one pair under two kinds is one edge")
	assert.Equal(t, []string{"ui"}, p.PropagationProviders["docs"], "the optional edge propagates, the dev one does not")
	assert.Empty(t, p.BlockingProviders["docs"], "the optional edge does not block")
	docs := p.Releases["docs"]
	require.True(t, docs.IsReleasing())
	assert.Equal(t, []string{"core"}, docs.DueTo)
}
