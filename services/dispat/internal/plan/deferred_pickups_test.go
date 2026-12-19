// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package plan

import (
	"context"
	"fmt"
	"slices"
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
// `feat(core)^^`, none of them with a cause of its own. A pickup whose wait
// closes a cycle with the publication order is given up: `lib` leaves
// `testutils`'s version, and of `a` and `b`, which would wait for each other,
// `a`, the first in the plan's order, leaves `b`'s, after which `b` waits for
// `a` and keeps its version. The ordered edge of the cycle and the dev edge on
// no cycle keep their pickups.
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
	assert.Equal(t, map[string][]string{"lib": {"testutils"}, "a": {"b"}}, p.DeferredPickups)
	assert.True(t, p.IsPickupDeferred("lib", "testutils"))
	assert.False(t, p.IsPickupDeferred("testutils", "lib"), "the ordered edge of the cycle")
	assert.Equal(t, []string{"core"}, updateNames(p.Releases["lib"]))
	assert.Equal(t, []string{"lib"}, updateNames(p.Releases["testutils"]))
	assert.Equal(t, []string{"core"}, updateNames(p.Releases["a"]))
	assert.Equal(t, []string{"core", "a"}, updateNames(p.Releases["b"]))
	assert.Equal(t, []string{"core", "lib"}, updateNames(p.Releases["x"]), "a dev edge on no cycle keeps its pickup")
}

// computeDeferralFixture computes the plan of packages in their spaces, every
// package tagged 1.0.0 at c1, with the given dependencies and the messages of
// the commits after it.
func computeDeferralFixture(t *testing.T, spaces map[string]*model.Space, deps []model.Dependency,
	messages ...string) *Plan {
	t.Helper()
	var pkgs []*model.Package
	names := make([]string, 0, len(spaces))
	for name := range spaces {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		pkgs = append(pkgs, &model.Package{Name: name, Dir: "/r/" + name, Space: spaces[name]})
	}
	commits := []commit{{sha: "c1", message: "chore: base"}}
	for i, message := range messages {
		commits = append(commits, commit{sha: fmt.Sprintf("c%d", i+2), message: message})
	}
	git := newFakeGit(commits...)
	for _, name := range names {
		git = git.tag(name, "1.0.0", "c1")
	}
	p, err := Compute(context.Background(), git, Options{Packages: pkgs, Dependencies: deps, Root: "/r"})
	require.NoError(t, err)
	require.False(t, p.IsFatal(), "diagnostics: %+v", p.Diagnostics)
	return p
}

// TestDeferredPickupsFollowTheWaitsTheyWouldClose: checker C's case. `app`
// depends on `core`, `app` and `fixtures` dev-depend on each other, and the
// plan comes from `feat(fixtures)` and `feat(core)^`, so `app` has no cause of
// its own and waits for `fixtures`'s outcome. Where `fixtures`'s version stage
// writes nothing, nothing of `fixtures` waits for `app`: no cycle forms and
// both keep their pickups. Where it reconciles manifests, it waits for `app`'s
// record, a cycle forms, and `fixtures`, which has a cause of its own, gives
// up its pickup of `app`, while `app` keeps `fixtures`'s. Where `app`'s own
// version stage reconciles manifests too and `fixtures`'s build waits for
// `app`'s under the default relation, `app`'s version stage cannot wait for
// `fixtures`'s record either, so `app` gives its pickup up; `fixtures`, which
// gave its own up first, takes it back at the end, since with `app`'s given
// up its wait closes no cycle.
func TestDeferredPickupsFollowTheWaitsTheyWouldClose(t *testing.T) {
	none := model.NewStageRelation(&models.StageRelation{Build: models.StageWaitNone})
	deps := []model.Dependency{
		{Consumer: "app", Provider: "core"},
		{Consumer: "app", Provider: "fixtures", Kind: model.KindDevDependencies},
		{Consumer: "fixtures", Provider: "app", Kind: model.KindDevDependencies},
	}
	for _, c := range []struct {
		name                       string
		isFixturesReconciling      bool
		isAppReconciling           bool
		deferred                   map[string][]string
		appUpdates, fixturesUpdate []string
	}{
		{name: "fixtures writes nothing", deferred: map[string][]string{},
			appUpdates: []string{"core", "fixtures"}, fixturesUpdate: []string{"app"}},
		{name: "fixtures reconciles", isFixturesReconciling: true,
			deferred: map[string][]string{"fixtures": {"app"}}, appUpdates: []string{"core", "fixtures"}},
		{name: "both reconcile", isFixturesReconciling: true, isAppReconciling: true,
			deferred: map[string][]string{"app": {"fixtures"}}, appUpdates: []string{"core"},
			fixturesUpdate: []string{"app"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			libs := &model.Space{Name: "libs"}
			tools := &model.Space{Name: "tools", ProviderRelation: none}
			if c.isFixturesReconciling {
				tools.AutoVersion = &model.AutoVersion{}
			}
			if c.isAppReconciling {
				libs.AutoVersion = &model.AutoVersion{}
			}
			p := computeDeferralFixture(t, map[string]*model.Space{"core": libs, "app": libs, "fixtures": tools}, deps,
				"feat(fixtures): x", "feat(core)^: y")
			assert.Equal(t, c.deferred, p.DeferredPickups)
			assert.ElementsMatch(t, c.appUpdates, updateNames(p.Releases["app"]))
			assert.ElementsMatch(t, c.fixturesUpdate, updateNames(p.Releases["fixtures"]))
		})
	}
}

// TestDeferredPickupsKeepAProviderTheOrdersPutFirst: checker C's second case.
// `core` -> `ui` -> `app` over `dependencies`, `app` and `core` dev-depend on
// each other, and the plan comes from `feat(base)^^` through `core`, so
// neither has a cause of its own and each waits for the other's outcome. The
// path through `ui` puts `core` before `app`, so `app` keeps `core`'s version;
// `core` gives up `app`'s, which no order puts first.
func TestDeferredPickupsKeepAProviderTheOrdersPutFirst(t *testing.T) {
	libs := &model.Space{Name: "libs",
		ProviderRelation: model.NewStageRelation(&models.StageRelation{Build: models.StageWaitNone})}
	deps := []model.Dependency{
		{Consumer: "core", Provider: "base"},
		{Consumer: "ui", Provider: "core"},
		{Consumer: "app", Provider: "ui"},
		{Consumer: "app", Provider: "core", Kind: model.KindDevDependencies},
		{Consumer: "core", Provider: "app", Kind: model.KindDevDependencies},
	}
	p := computeDeferralFixture(t, map[string]*model.Space{"base": libs, "core": libs, "ui": libs, "app": libs}, deps,
		"feat(base)^^: x")
	assert.Equal(t, map[string][]string{"core": {"app"}}, p.DeferredPickups)
	assert.ElementsMatch(t, []string{"core", "ui"}, updateNames(p.Releases["app"]))
}

// TestDeferredPickupsGoInTheDependentsOrder: vector 100a with both packages
// changed. Each version stage waits for the other's record, so one version
// is given up: the one `alpha`, first in the plan's order as a dependent,
// would take from `beta`. `beta` keeps `alpha`'s new version, whatever order
// the manifests list the edges in (§19.3).
func TestDeferredPickupsGoInTheDependentsOrder(t *testing.T) {
	pair := []model.Dependency{
		{Consumer: "alpha", Provider: "beta", Kind: model.KindDevDependencies},
		{Consumer: "beta", Provider: "alpha", Kind: model.KindDevDependencies},
	}
	for _, deps := range [][]model.Dependency{pair, {pair[1], pair[0]}} {
		space := &model.Space{Name: "libs", AutoVersion: &model.AutoVersion{},
			ProviderRelation: model.NewStageRelation(&models.StageRelation{Build: models.StageWaitNone})}
		p := computeDeferralFixture(t, map[string]*model.Space{"alpha": space, "beta": space}, deps,
			"feat(alpha): x", "feat(beta): y")
		assert.Equal(t, map[string][]string{"alpha": {"beta"}}, p.DeferredPickups)
		assert.Empty(t, updateNames(p.Releases["alpha"]))
		assert.ElementsMatch(t, []string{"alpha"}, updateNames(p.Releases["beta"]))
	}
}

// TestDeferredPickupsTakeBackWhatNoLongerClosesACycle: #99f. `a` and `b`
// dev-depend on each other, each with a fix; `a`'s space builds its
// consumers under `none`, `b`'s under `build`. `a`'s version of `b` is given
// up first, then `b`'s of `a` for the cycle with `b`'s build wait; at the end
// `a` takes `b`'s back, since with `b`'s given up its wait closes no cycle.
func TestDeferredPickupsTakeBackWhatNoLongerClosesACycle(t *testing.T) {
	none := &model.Space{Name: "nonespace", AutoVersion: &model.AutoVersion{},
		ProviderRelation: model.NewStageRelation(&models.StageRelation{Build: models.StageWaitNone})}
	build := &model.Space{Name: "buildspace", AutoVersion: &model.AutoVersion{}}
	deps := []model.Dependency{
		{Consumer: "a", Provider: "b", Kind: model.KindDevDependencies},
		{Consumer: "b", Provider: "a", Kind: model.KindDevDependencies},
	}
	p := computeDeferralFixture(t, map[string]*model.Space{"a": none, "b": build}, deps, "fix(a): x", "fix(b): y")
	assert.Equal(t, map[string][]string{"b": {"a"}}, p.DeferredPickups)
	assert.ElementsMatch(t, []string{"b"}, updateNames(p.Releases["a"]))
}

// TestDeferredPickupsDoNotDependOnTheManifestOrder: `x` dev-depends on `y`
// and `z`, which both dev-depend on `x`, all changed; one dependent with two
// providers. The pickups given up are the same whichever order the edges are
// listed in (674895d2): a cycle through one provider's wait never needs
// another wait into the same dependent, so a dependent's providers are
// independent of each other and the order only fixes the iteration.
func TestDeferredPickupsDoNotDependOnTheManifestOrder(t *testing.T) {
	deps := []model.Dependency{
		{Consumer: "x", Provider: "y", Kind: model.KindDevDependencies},
		{Consumer: "x", Provider: "z", Kind: model.KindDevDependencies},
		{Consumer: "y", Provider: "x", Kind: model.KindDevDependencies},
		{Consumer: "z", Provider: "x", Kind: model.KindDevDependencies},
	}
	var first map[string][]string
	for _, order := range [][]int{{0, 1, 2, 3}, {1, 0, 3, 2}, {3, 2, 1, 0}} {
		listed := make([]model.Dependency, 0, len(order))
		for _, i := range order {
			listed = append(listed, deps[i])
		}
		space := &model.Space{Name: "libs", AutoVersion: &model.AutoVersion{},
			ProviderRelation: model.NewStageRelation(&models.StageRelation{Build: models.StageWaitNone})}
		p := computeDeferralFixture(t, map[string]*model.Space{"x": space, "y": space, "z": space}, listed,
			"feat(x): a", "feat(y): b", "feat(z): c")
		if first == nil {
			first = p.DeferredPickups
			assert.Equal(t, map[string][]string{"x": {"y", "z"}}, first)
			continue
		}
		assert.Equal(t, first, p.DeferredPickups, "order %v", order)
	}
}
