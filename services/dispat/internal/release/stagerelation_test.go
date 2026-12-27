// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"sort"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

// The three relations, seen from the task graph and from the skip cascade.
//
// Two claims are checked separately because they fail separately. The
// orderings a relation imposes are read out of the fake runner's recorded
// order, which is evidence independent of any timing: an edge either kept a
// task back or it did not. The ordering a relation does NOT impose cannot be
// read that way at all, because the absence of an edge shows up as work
// happening at once, so it is read out of the peak number of builds in flight,
// which is how every other budget claim in this file is checked.

// relationOf builds the resolved relation a space states, the way the ladder
// would have resolved it, so the fixtures below state configuration rather
// than the two values it folds down to.
func relationOf(t *testing.T, build models.StageWait, isBlocking *bool) *model.StageRelation {
	t.Helper()
	resolved := model.NewStageRelation(&models.StageRelation{Build: build, IsBlocking: isBlocking})
	return &resolved
}

// TestStageRelationChainLaunchOrder walks a three-deep chain (a <- b <- c)
// under each relation. The publish chain is the invariant: it holds under all
// three, because publishing against a version that was never published is
// invalid whatever the builds did.
func TestStageRelationChainLaunchOrder(t *testing.T) {
	chain := func(t *testing.T, build models.StageWait, r *fakeRunner) {
		t.Helper()
		p := mkPlan(planSpec{
			Relation: relationOf(t, build, nil),
			Deps:     map[string][]string{"b": {"a"}, "c": {"b"}},
			Names:    []string{"a", "b", "c"},
		})
		res := newExecutor(execSpec{Runner: r, Tagger: &fakeTagger{}, Build: 4, Publish: 4}).
			Run(context.Background(), p)
		for _, name := range []string{"a", "b", "c"} {
			require.Equal(t, StatusPublished, res[name].Status, "%s: %v", name, res[name].Err)
		}
		assert.Less(t, r.indexOf("publish a"), r.indexOf("publish b"), "the publish chain holds")
		assert.Less(t, r.indexOf("publish b"), r.indexOf("publish c"), "the publish chain holds")
	}

	t.Run("none lets the whole chain build at once", func(t *testing.T) {
		r := &fakeRunner{overlap: &fakeRunnerOverlap{test: t, command: "build", target: 3}}
		chain(t, models.StageWaitNone, r)
		assert.Equal(t, 3, r.maxCur["build"],
			"no build waits for a provider, so all three are in flight together")
	})

	t.Run("build serialises the builds", func(t *testing.T) {
		r := &fakeRunner{delay: 30 * time.Millisecond}
		chain(t, models.StageWaitBuild, r)
		assert.Less(t, r.indexOf("build a"), r.indexOf("build b"))
		assert.Less(t, r.indexOf("build b"), r.indexOf("build c"))
		assert.Equal(t, 1, r.maxCur["build"], "each build waits for the one before it")
	})

	t.Run("publish holds each build behind the provider's publish", func(t *testing.T) {
		r := &fakeRunner{delay: 30 * time.Millisecond}
		chain(t, models.StageWaitPublish, r)
		assert.Less(t, r.indexOf("publish a"), r.indexOf("build b"))
		assert.Less(t, r.indexOf("publish b"), r.indexOf("build c"))
	})
}

// TestStageRelationDiamondLaunchOrder walks a fan-out/fan-in shape
// (a <- b, a <- c, {b,c} <- d) under each relation. The two independent
// consumers are what makes the diamond worth its own fixture: under `build`
// they may overlap each other while both wait for a, and under `none` they
// overlap a as well.
func TestStageRelationDiamondLaunchOrder(t *testing.T) {
	diamond := func(t *testing.T, build models.StageWait, r *fakeRunner) {
		t.Helper()
		p := mkPlan(planSpec{
			Relation: relationOf(t, build, nil),
			Deps:     map[string][]string{"b": {"a"}, "c": {"a"}, "d": {"b", "c"}},
			Names:    []string{"a", "b", "c", "d"},
		})
		res := newExecutor(execSpec{Runner: r, Tagger: &fakeTagger{}, Build: 4, Publish: 4}).
			Run(context.Background(), p)
		for _, name := range []string{"a", "b", "c", "d"} {
			require.Equal(t, StatusPublished, res[name].Status, "%s: %v", name, res[name].Err)
		}
		for _, after := range []string{"b", "c"} {
			assert.Less(t, r.indexOf("publish a"), r.indexOf("publish "+after), "the publish order holds")
			assert.Less(t, r.indexOf("publish "+after), r.indexOf("publish d"), "and converges")
		}
	}

	t.Run("none lets every build run at once", func(t *testing.T) {
		r := &fakeRunner{overlap: &fakeRunnerOverlap{test: t, command: "build", target: 4}}
		diamond(t, models.StageWaitNone, r)
		assert.Equal(t, 4, r.maxCur["build"], "no build waits for a provider")
	})

	t.Run("build waits for the providers' builds only", func(t *testing.T) {
		r := &fakeRunner{
			delay:   30 * time.Millisecond,
			overlap: &fakeRunnerOverlap{test: t, command: "build", dirs: []string{"b", "c"}, target: 2},
		}
		diamond(t, models.StageWaitBuild, r)
		for _, after := range []string{"b", "c"} {
			assert.Less(t, r.indexOf("build a"), r.indexOf("build "+after))
			assert.Less(t, r.indexOf("build "+after), r.indexOf("build d"))
		}
		assert.Equal(t, 2, r.maxCur["build"],
			"the two independent consumers overlap each other and nothing else")
	})

	t.Run("publish waits for the providers' publishes", func(t *testing.T) {
		r := &fakeRunner{delay: 30 * time.Millisecond}
		diamond(t, models.StageWaitPublish, r)
		for _, after := range []string{"b", "c"} {
			assert.Less(t, r.indexOf("publish a"), r.indexOf("build "+after))
			assert.Less(t, r.indexOf("publish "+after), r.indexOf("build d"))
		}
	})
}

// mkReachPlan builds a workspace whose packages each sit in their own space,
// so every edge can carry its own relation, and whose `changed` set is only
// the packages named as releasing. It is what the build-order walk needs and
// mkPlan cannot express: a package in the graph that this run does not build.
func mkReachPlan(relations map[string]models.StageWait, providers map[string][]string,
	releasing ...string) (*plan.Plan, map[string]bool) {
	p := &plan.Plan{Releases: map[string]*plan.Release{}, Providers: providers}
	for name, wait := range relations {
		p.Releases[name] = &plan.Release{Pkg: &model.Package{Name: name, Dir: name,
			Space: &model.Space{Name: name,
				BuildScript: []string{"build"}, PublishScript: []string{"publish"},
				ProviderRelation: model.NewStageRelation(&models.StageRelation{Build: wait})}}}
		p.Order = append(p.Order, name)
	}
	sort.Strings(p.Order)
	changed := make(map[string]bool, len(releasing))
	for _, name := range releasing {
		changed[name] = true
	}
	return p, changed
}

// TestStageRelationOrdersBuildsThroughAPackageThatDoesNotBuild walks the three
// rows of the specification's vector 80c: app -> ui -> core, where app and
// core build in this run and ui does not, so the only thing that can order
// them is the graph rather than the plan. The relation of a hop is the
// provider side's, so `app -> ui` is ui's and `ui -> core` is core's.
func TestStageRelationOrdersBuildsThroughAPackageThatDoesNotBuild(t *testing.T) {
	for name, c := range map[string]struct {
		toUI, toCore models.StageWait
		isOrdered    bool
	}{
		"a readable chain orders the far build": {
			models.StageWaitBuild, models.StageWaitBuild, true},
		"a none hop behind the gap ends the path": {
			models.StageWaitBuild, models.StageWaitNone, false},
		"a none hop at the gap ends it too": {
			models.StageWaitNone, models.StageWaitBuild, false},
		"a publish hop is still a readable hop": {
			models.StageWaitPublish, models.StageWaitPublish, true},
	} {
		t.Run(name, func(t *testing.T) {
			p, changed := mkReachPlan(
				map[string]models.StageWait{"app": models.StageWaitBuild, "ui": c.toUI, "core": c.toCore},
				map[string][]string{"app": {"ui"}, "ui": {"core"}},
				"app", "core")
			assert.Equal(t, c.isOrdered, isHeldBehind(p, changed, task{"core", taskBuild, ""}, task{"app", taskBuild, ""}))
		})
	}
}

// TestStageRelationBuildReachConvergesThroughTwoGaps: a diamond whose two arms
// are both packages that do not build. The consumer's build waits for both
// far providers, and for the provider it names itself.
func TestStageRelationBuildReachConvergesThroughTwoGaps(t *testing.T) {
	p, changed := mkReachPlan(
		map[string]models.StageWait{
			"app": models.StageWaitBuild, "left": models.StageWaitBuild, "right": models.StageWaitBuild,
			"core": models.StageWaitBuild, "util": models.StageWaitBuild, "direct": models.StageWaitBuild,
		},
		map[string][]string{
			"app":   {"left", "right", "direct"},
			"left":  {"core"},
			"right": {"util", "core"},
		},
		"app", "core", "util", "direct")

	for _, provider := range []string{"core", "util", "direct"} {
		assert.True(t, isHeldBehind(p, changed, task{provider, taskBuild, ""}, task{"app", taskBuild, ""}), provider)
	}
	assert.False(t, isHeldBehind(p, changed, task{"util", taskBuild, ""}, task{"core", taskBuild, ""}),
		"a package with no providers waits for nothing")
}

// isHeldBehind reports whether the task graph keeps waiting back while held
// has not completed: it completes every task it can except held, and answers
// whether waiting was never handed out.
func isHeldBehind(p *plan.Plan, changed map[string]bool, held, waiting task) bool {
	sched, _ := (&Executor{}).buildTaskGraph(p, changed, newStagePlans(p, changed))
	inFlight := sched.Ready()
	for next := 0; next < len(inFlight); next++ {
		if inFlight[next] == waiting {
			return false
		}
		if inFlight[next] != held {
			inFlight = append(inFlight, sched.Done(inFlight[next])...)
		}
	}
	return true
}

// TestStageRelationBlockingOutranksOwnWork is the skip cascade's half of the
// relation: a provider that failed skips its consumers unconditionally when
// its relation blocks, and leaves a consumer's own release reason standing
// when it does not. `none` blocks by default because the consumer's
// publication is the whole of what was supposed to follow the provider's;
// `build` does not, which is what the key's `false` has always done.
func TestStageRelationBlockingOutranksOwnWork(t *testing.T) {
	for name, c := range map[string]struct {
		build      models.StageWait
		isBlocking *bool
		isSkipped  bool
	}{
		"none leaves the reason standing":   {models.StageWaitNone, nil, false},
		"none may be asked to block":        {models.StageWaitNone, models.Bool(true), true},
		"build leaves the reason standing":  {models.StageWaitBuild, nil, false},
		"build may be asked to block":       {models.StageWaitBuild, models.Bool(true), true},
		"publish blocks":                    {models.StageWaitPublish, nil, true},
		"publish blocks when written twice": {models.StageWaitPublish, models.Bool(true), true},
	} {
		t.Run(name, func(t *testing.T) {
			units := []*ccme.Unit{{Bump: ccme.BumpMinor, Valid: true}}
			consumer := &plan.Release{
				Pkg:        &model.Package{Name: "app", Space: &model.Space{Name: "apps"}},
				OwnBump:    ccme.BumpMinor,
				Units:      units,
				FreshUnits: units, // a release reason of the consumer's own
				Next:       ccme.Version{Minor: 3},
			}
			provider := &plan.Release{Pkg: &model.Package{Name: "core", Space: &model.Space{
				Name: "libs", ProviderRelation: *relationOf(t, c.build, c.isBlocking)}}}
			p := &plan.Plan{
				Releases:  map[string]*plan.Release{"app": consumer, "core": provider},
				Providers: map[string][]string{"app": {"core"}},
			}
			results := map[string]*Result{"core": {Status: StatusFailed, FailedStage: "publish"}}

			skip, blocker := shouldSkip("app", p, results, nil)
			assert.Equal(t, c.isSkipped, skip, "a fresh own bump beside a provider that failed after it built")
			if c.isSkipped {
				assert.Equal(t, "core", blocker)
			}

			// Without a reason of its own the consumer is skipped under every
			// relation, which is the rule a relation can only ever strengthen.
			consumer.FreshUnits = nil
			consumer.OwnBump = ccme.BumpNone
			consumer.Units = nil
			skip, blocker = shouldSkip("app", p, results, nil)
			assert.True(t, skip, "nothing of its own to release")
			assert.Equal(t, "core", blocker)
		})
	}
}

// TestStageRelationSkipReasonNamesWhatFailed: the sentence an operator reads
// in place of the release has to stay true for each relation separately.
func TestStageRelationSkipReasonNamesWhatFailed(t *testing.T) {
	for name, c := range map[string]struct {
		relation        model.StageRelation
		isRecordBlocked bool
		want            string
	}{
		"a publish relation names the input": {
			model.NewStageRelation(models.StageRelationOf(true)), false,
			"this package's build takes its publish as input"},
		"a blocking relation names the publication order": {
			model.NewStageRelation(&models.StageRelation{Build: models.StageWaitNone, IsBlocking: models.Bool(true)}), false,
			"its consumers publish only after it published"},
		"a build relation names the missing reason": {
			model.NewStageRelation(models.StageRelationOf(false)), false,
			"the package has no changes of its own"},
		"an incomplete record outranks every relation": {
			model.NewStageRelation(models.StageRelationOf(true)), true,
			"repair its records before releasing dependents"},
	} {
		t.Run(name, func(t *testing.T) {
			reason := formatSkipReason("core", c.relation, c.isRecordBlocked)
			assert.Contains(t, reason, c.want)
			assert.Contains(t, reason, "provider core", "the sentence names what failed")
		})
	}
}
