// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package plan

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/model"
)

// updateNames lists the providers a release takes up, in order.
func updateNames(rel *Release) []string {
	var names []string
	for _, update := range rel.Updates {
		names = append(names, update.Name)
	}
	return names
}

// TestDeferredPickupsBreakEveryCycleOutsideThePublicationOrder: vector 99d's
// cycle, `lib` depending on `core`, `testutils` on `lib` and `lib` dev-depending
// on `testutils`, beside two packages that dev-depend on each other and one
// that dev-depends on `lib` with no cycle, all in the plan from
// `feat(core)^^`. A provider on a cycle with its consumer that the publication
// order does not put first is not taken up: `lib` leaves `testutils`'s version,
// and `a` and `b` leave each other's. The ordered edge of the cycle and the
// dev edge on no cycle keep their pickups.
func TestDeferredPickupsBreakEveryCycleOutsideThePublicationOrder(t *testing.T) {
	// Under `none` no build waits over the dev edges, so the workspace is
	// realisable (section 13.11, condition 4).
	libs := &model.Space{Name: "libs",
		ProviderRelation: model.NewStageRelation(&models.StageRelation{Build: models.StageWaitNone})}
	names := []string{"core", "lib", "testutils", "a", "b", "x"}
	pkgs := make([]*model.Package, 0, len(names))
	for _, name := range names {
		pkgs = append(pkgs, &model.Package{Name: name, Dir: "/r/" + name, Space: libs})
	}
	deps := []model.Dependency{
		{Consumer: "lib", Provider: "core"},
		{Consumer: "testutils", Provider: "lib"},
		{Consumer: "lib", Provider: "testutils", Kind: model.KindDevDependencies},
		{Consumer: "a", Provider: "core"},
		{Consumer: "b", Provider: "core"},
		{Consumer: "a", Provider: "b", Kind: model.KindDevDependencies},
		{Consumer: "b", Provider: "a", Kind: model.KindDevDependencies},
		{Consumer: "x", Provider: "core"},
		{Consumer: "x", Provider: "lib", Kind: model.KindDevDependencies},
	}
	git := newFakeGit(
		commit{sha: "c1", message: "chore: base"},
		commit{sha: "c2", message: "feat(core)^^: x"},
	)
	for _, name := range names {
		git = git.tag(name, "1.0.0", "c1")
	}
	p, err := Compute(context.Background(), git, Options{Packages: pkgs, Dependencies: deps, Root: "/r"})
	require.NoError(t, err)
	require.False(t, p.IsFatal(), "diagnostics: %+v", p.Diagnostics)

	for _, name := range names[1:] {
		require.True(t, p.Releases[name].IsReleasing(), name)
	}
	assert.Equal(t, map[string][]string{"lib": {"testutils"}, "a": {"b"}, "b": {"a"}}, p.DeferredPickups)
	assert.True(t, p.IsPickupDeferred("lib", "testutils"))
	assert.False(t, p.IsPickupDeferred("testutils", "lib"), "the ordered edge of the cycle")
	assert.Equal(t, []string{"core"}, updateNames(p.Releases["lib"]))
	assert.Equal(t, []string{"lib"}, updateNames(p.Releases["testutils"]))
	assert.Equal(t, []string{"core"}, updateNames(p.Releases["a"]))
	assert.Equal(t, []string{"core"}, updateNames(p.Releases["b"]))
	assert.Equal(t, []string{"core", "lib"}, updateNames(p.Releases["x"]), "a dev edge on no cycle keeps its pickup")
}
