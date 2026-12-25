// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"context"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/model"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/kit/pkg/clock"
)

// speculationGateTimeout bounds how long a provider's publish waits for its
// consumer's build to start. Under a graph that orders the consumer's version
// frame after the provider's record the build never starts first, so the gate
// times out and the test fails instead of hanging.
const speculationGateTimeout = 2 * time.Second

// mkSpeculationPlan is `b` consuming `a`, both releasing, `b`'s space
// reconciling manifests through a version script so its version frame picks
// `a` up. `b` has no cause of its own unless ownCause is set.
func mkSpeculationPlan(relation *models.StageRelation, ownCause bool) *plan.Plan {
	spec := planSpec{Deps: map[string][]string{"b": {"a"}}, Names: []string{"a", "b"}}
	if ownCause {
		spec.OwnBump = map[string]ccme.Bump{"b": ccme.BumpPatch}
	}
	p := mkPlan(spec)
	consumer := *p.Releases["b"].Pkg.Space
	consumer.VersionScript = []string{"version"}
	p.Releases["b"].Pkg.Space = &consumer
	provider := *p.Releases["a"].Pkg.Space
	provider.ProviderRelation = model.NewStageRelation(relation)
	p.Releases["a"].Pkg.Space = &provider
	return p
}

// gateProviderPublishOnConsumerBuild holds `publish a` until `build b` has
// started, which only a speculative version frame makes possible.
func gateProviderPublishOnConsumerBuild(t *testing.T, runner *fakeRunner) {
	t.Helper()
	consumerBuilt := make(chan struct{})
	var once sync.Once
	// The consumer's build signals once it is recorded, so the provider's
	// publish, which waits for it, is recorded after it.
	runner.recorded = func(dir, command string) {
		if command+" "+dir == "build b" {
			once.Do(func() { close(consumerBuilt) })
		}
	}
	runner.guard = func(dir, command string) {
		switch command + " " + dir {
		case "publish a":
			select {
			case <-consumerBuilt:
			case <-time.After(speculationGateTimeout):
				t.Error("the consumer's build did not start before the provider's publish finished")
			}
		}
	}
}

// syncLog is a log sink several task goroutines write to at once.
type syncLog struct {
	mu   sync.Mutex
	text strings.Builder
}

func (l *syncLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.Write(p)
}

func (l *syncLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

func newDebugExecutor(runner *fakeRunner, logs *syncLog) *Executor {
	e := newExecutor(execSpec{Runner: runner, Tagger: &fakeTagger{}, Changelog: &fakeChangelog{}, Build: 4, Publish: 4})
	e.Log = zerolog.New(logs).Level(zerolog.DebugLevel)
	return e
}

func TestPickupSpeculationFollowsWhatAProviderFailureBlocks(t *testing.T) {
	isBlocking := true
	for _, row := range []struct {
		name          string
		relation      *models.StageRelation
		prepare       func(p *plan.Plan)
		isSpeculative bool
	}{
		{name: "build, sole cause", relation: models.StageRelationOf(false), isSpeculative: true},
		{name: "none, sole cause", relation: &models.StageRelation{Build: models.StageWaitNone}, isSpeculative: true},
		{name: "publish, sole cause", relation: models.StageRelationOf(true)},
		{name: "build, fresh own bump", relation: models.StageRelationOf(false), prepare: func(p *plan.Plan) {
			rel := p.Releases["b"]
			rel.OwnBump = ccme.BumpPatch
			rel.FreshUnits = []*ccme.Unit{{Header: ccme.Header{Type: "fix"}, Bump: ccme.BumpPatch, Valid: true}}
		}},
		{name: "build, channel change", relation: models.StageRelationOf(false), prepare: func(p *plan.Plan) {
			p.Releases["b"].Channel = "beta"
		}},
		{name: "build, Release-As pin", relation: models.StageRelationOf(false), prepare: func(p *plan.Plan) {
			p.Releases["b"].Pinned = true
		}},
		{name: "build, a second changed pickup", relation: models.StageRelationOf(false), prepare: func(p *plan.Plan) {
			second := *p.Releases["a"]
			second.Pkg = &model.Package{Name: "c", Dir: "c", Space: p.Releases["a"].Pkg.Space}
			p.Releases["c"] = &second
			p.Releases["b"].Updates = append(p.Releases["b"].Updates, plan.ProviderUpdate{Name: "c"})
		}},
		{name: "build, sole cause, inside another package's folder", relation: models.StageRelationOf(false),
			prepare: func(p *plan.Plan) { relocatePackage(p, "b", "a/b") }},
		{name: "build, sole cause, holding another package's folder", relation: models.StageRelationOf(false),
			prepare: func(p *plan.Plan) { relocatePackage(p, "a", "b/a") }},
		{name: "build, sole cause, sharing a folder", relation: models.StageRelationOf(false),
			prepare: func(p *plan.Plan) { relocatePackage(p, "a", "b") }},
		{name: "build, sole cause, at its repository root", relation: models.StageRelationOf(false),
			prepare: func(p *plan.Plan) { p.Releases["b"].Pkg.RepoRoot = p.Releases["b"].Pkg.Dir }},
		{name: "build, sole cause, beside another package", relation: models.StageRelationOf(false),
			prepare:       func(p *plan.Plan) { relocatePackage(p, "a", "a/a"); relocatePackage(p, "b", "a/b") },
			isSpeculative: true},
		{name: "blocking build, shared folder", relation: &models.StageRelation{Build: models.StageWaitBuild, IsBlocking: &isBlocking},
			prepare: func(p *plan.Plan) { relocatePackage(p, "b", "a/b") }},
		{name: "blocking build, own bump", relation: &models.StageRelation{Build: models.StageWaitBuild, IsBlocking: &isBlocking},
			prepare: func(p *plan.Plan) { p.Releases["b"].Pinned = true }, isSpeculative: true},
		{name: "blocking build, own bump, blocking edge not selected",
			relation: &models.StageRelation{Build: models.StageWaitBuild, IsBlocking: &isBlocking},
			prepare: func(p *plan.Plan) {
				p.Releases["b"].Pinned = true
				p.BlockingProviders = map[string][]string{"b": {}}
			}},
	} {
		t.Run(row.name, func(t *testing.T) {
			p := mkSpeculationPlan(row.relation, false)
			if row.prepare != nil {
				row.prepare(p)
			}
			assert.Equal(t, row.isSpeculative, newPickupSpeculation(p).IsSpeculative("b", "a"))
			waits := waitingPickupProviders(p.Releases["b"], map[string]bool{"a": true, "b": true, "c": true},
				newPickupSpeculation(p))
			assert.Equal(t, !row.isSpeculative, slices.Contains(waits, "a"), "waits %v", waits)
		})
	}
}

// relocatePackage moves one package of a plan to dir, on a copy of its
// package so no other release sharing the value moves with it.
func relocatePackage(p *plan.Plan, name, dir string) {
	moved := *p.Releases[name].Pkg
	moved.Dir = dir
	p.Releases[name].Pkg = &moved
}

func TestSpeculativeVersionFrameDropsOnlyTheRecordWait(t *testing.T) {
	for _, row := range []struct {
		name     string
		ownCause bool
	}{
		{name: "speculative pair"},
		{name: "consumer with a cause of its own", ownCause: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			p := mkSpeculationPlan(models.StageRelationOf(false), row.ownCause)
			// The publication kinds omit the edge, so only the outcome wait
			// can still order the provider's record before the consumer's.
			p.PublishProviders = map[string][]string{}
			p.BlockingProviders = map[string][]string{}
			changed := map[string]bool{"a": true, "b": true}
			plans := newStagePlans(p, changed)
			sched, _ := (&Executor{}).buildTaskGraph(p, changed, plans)
			recordWait := false
			for _, edge := range sched.Edges() {
				if edge.Before == plans["a"].recording && edge.After == (task{"b", taskVersion, ""}) {
					recordWait = true
				}
			}
			assert.Equal(t, row.ownCause, recordWait, "the version frame waits for the record only with a cause of its own")
			if !row.ownCause {
				assert.False(t, isRecordReadyBeforeProviderOutcome(t, sched, plans["a"].recording, plans["b"].recording),
					"a speculative consumer's record still waits for the provider's outcome")
			}
		})
	}
}

func TestRunVersionPickupSpeculatesWhenProviderFailureBlocksConsumer(t *testing.T) {
	p := mkSpeculationPlan(models.StageRelationOf(false), false)
	runner := &fakeRunner{}
	gateProviderPublishOnConsumerBuild(t, runner)
	logs := &syncLog{}
	res := newDebugExecutor(runner, logs).Run(context.Background(), p)

	require.Equal(t, StatusPublished, res["a"].Status, "%v", res["a"].Err)
	require.Equal(t, StatusPublished, res["b"].Status, "%v", res["b"].Err)
	assert.Less(t, runner.indexOf("build b"), runner.indexOf("publish a"),
		"the consumer builds while the provider publishes")
	assert.Less(t, runner.indexOf("publish a"), runner.indexOf("publish b"),
		"the consumer still publishes after the provider's record")
	assert.Equal(t, "1.0.1", envValue(t, runner.envs["version b"], "DISPAT_UPDATED_A_NEW_VERSION"),
		"the speculative frame writes the provider's planned version")
	assert.Contains(t, logs.String(), "version frame starts over the provider's planned version, before its record")
	assert.Contains(t, logs.String(), pickupSoleCauseReason)
}

func TestRunOwnCauseVersionPickupWaitsForProviderRecord(t *testing.T) {
	p := mkSpeculationPlan(models.StageRelationOf(false), true)
	runner := &fakeRunner{}
	logs := &syncLog{}
	res := newDebugExecutor(runner, logs).Run(context.Background(), p)

	require.Equal(t, StatusPublished, res["b"].Status, "%v", res["b"].Err)
	assert.Less(t, runner.indexOf("publish a"), runner.indexOf("version b"),
		"a consumer that would proceed past a failed provider reads only its settled outcome")
	assert.Less(t, runner.indexOf("build a"), runner.indexOf("build b"))
	assert.Contains(t, logs.String(), "version frame waited for the provider's record")
	assert.Contains(t, logs.String(), pickupOwnCauseReason)
}

func TestRunPublishRelationVersionFrameWaitsForProviderRecord(t *testing.T) {
	p := mkSpeculationPlan(models.StageRelationOf(true), false)
	runner := &fakeRunner{}
	res := newDebugExecutor(runner, &syncLog{}).Run(context.Background(), p)

	require.Equal(t, StatusPublished, res["b"].Status, "%v", res["b"].Err)
	assert.Less(t, runner.indexOf("publish a"), runner.indexOf("version b"),
		"under publish the consumer's build reads the provider's publication, so nothing speculates")
}

func TestSpeculativeConsumerBlockedWhenProviderPublishFails(t *testing.T) {
	p := mkSpeculationPlan(models.StageRelationOf(false), false)
	p.Releases["b"].Pkg.Space.RevertOnFail = true
	runner := &fakeRunner{fail: map[string]bool{"publish a": true}}
	gateProviderPublishOnConsumerBuild(t, runner)
	logs := &syncLog{}
	reverter := &fakeReverter{}
	tagger := &fakeTagger{}
	e := newDebugExecutor(runner, logs)
	e.Reverter, e.Tagger = reverter, tagger
	res := e.Run(context.Background(), p)

	require.Equal(t, StatusFailed, res["a"].Status)
	require.Equal(t, StatusSkipped, res["b"].Status)
	assert.Equal(t, "a", res["b"].BlockedBy)
	require.NotEqual(t, -1, runner.indexOf("build b"), "the consumer built speculatively")
	assert.Equal(t, -1, runner.indexOf("publish b"), "nothing of the consumer is published")
	assert.Empty(t, tagger.tags, "no release is recorded for either package")
	assert.Contains(t, reverter.dirs, "b", "revertOnFail restores the consumer's speculative manifest edits")
	assert.Contains(t, logs.String(), `"code":"W194"`)
	assert.Contains(t, logs.String(), "this package had already built over a's planned version")
}

func TestSpeculativeConsumerBlockedWhenProviderRecordFails(t *testing.T) {
	p := mkPlan(planSpec{Names: []string{"provider", "consumer"},
		Deps:    map[string][]string{"consumer": {"provider"}},
		OwnBump: map[string]ccme.Bump{"provider": ccme.BumpMinor}})
	consumer := *p.Releases["consumer"].Pkg.Space
	consumer.VersionScript = []string{"version"}
	p.Releases["consumer"].Pkg.Space = &consumer
	runner := &fakeRunner{}
	versioned := make(chan struct{})
	var once sync.Once
	runner.guard = func(dir, command string) {
		switch command + " " + dir {
		case "version consumer":
			once.Do(func() { close(versioned) })
		case "publish provider":
			select {
			case <-versioned:
			case <-time.After(speculationGateTimeout):
				t.Error("the consumer's version frame did not start before the provider's publish")
			}
		}
	}
	logs := &syncLog{}
	e := NewExecutor(clock.System{}, Executor{Runner: runner, Recorders: []ReleaseRecorderx{failingSourceRecorder{}},
		BlockOnRecordFailure: true, Reverter: &fakeReverter{}, Log: zerolog.New(logs),
		BuildConcurrency: 2, PublishConcurrency: 2})
	res := e.Run(context.Background(), p)

	require.Equal(t, StatusPublished, res["provider"].Status, "a published provider stays published")
	require.True(t, res["provider"].RecordBlocked)
	require.Equal(t, StatusSkipped, res["consumer"].Status)
	assert.True(t, res["consumer"].RecordBlocked)
	require.NotEqual(t, -1, runner.indexOf("version consumer"), "the consumer's version frame ran speculatively")
	assert.Equal(t, -1, runner.indexOf("publish consumer"))
	assert.Contains(t, logs.String(), "has incomplete release records")
	assert.Contains(t, logs.String(), "provider's planned version (§19.2a)")
}

func TestSpeculativeSiblingShipsWhenTheOtherConsumerFails(t *testing.T) {
	p := mkPlan(planSpec{Deps: map[string][]string{"b": {"a"}, "c": {"a"}}, Names: []string{"a", "b", "c"}})
	space := *p.Releases["b"].Pkg.Space
	space.VersionScript = []string{"version"}
	for _, name := range []string{"b", "c"} {
		p.Releases[name].Pkg.Space = &space
	}
	runner := &fakeRunner{fail: map[string]bool{"build c": true}}
	res := newDebugExecutor(runner, &syncLog{}).Run(context.Background(), p)

	require.Equal(t, StatusPublished, res["a"].Status, "%v", res["a"].Err)
	require.Equal(t, StatusFailed, res["c"].Status)
	require.Equal(t, StatusPublished, res["b"].Status, "%v", res["b"].Err)
	assert.Less(t, runner.indexOf("publish a"), runner.indexOf("publish b"))
}

func TestCancelledSpeculativeBuildNeverPublishes(t *testing.T) {
	p := mkSpeculationPlan(models.StageRelationOf(false), false)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	runner := &fakeRunner{}
	runner.guard = func(dir, command string) {
		if command+" "+dir == "build b" {
			cancel()
		}
	}
	tagger := &fakeTagger{}
	e := newDebugExecutor(runner, &syncLog{})
	e.Tagger = tagger
	res := e.Run(ctx, p)

	require.Equal(t, StatusCancelled, res["b"].Status, "a cancelled speculative build is cancelled, not failed")
	assert.Equal(t, -1, runner.indexOf("publish b"))
	assert.NotContains(t, tagger.tags, "b@1.0.1")
	assert.NotEqual(t, StatusFailed, res["a"].Status, "cancellation is no failure of the provider")
}

// TestSpeculativePairAloneMovesTheGraphDigest: a waiting consumer is the graph
// the previous release compiled for every pair, so giving the consumer's
// folder a nested package reproduces that graph here. The digest differs exactly when
// the plan holds a speculative pair, which is why a run is compiled, joined
// and retired by one release: a peer or a retirement on the other release
// recomputes another digest and refuses the run.
func TestSpeculativePairAloneMovesTheGraphDigest(t *testing.T) {
	for _, row := range []struct {
		name        string
		ownCause    bool
		isDifferent bool
	}{
		{name: "speculative pair", isDifferent: true},
		{name: "consumer with a cause of its own", ownCause: true},
	} {
		t.Run(row.name, func(t *testing.T) {
			speculating := mkSpeculationPlan(models.StageRelationOf(false), row.ownCause)
			waiting := mkSpeculationPlan(models.StageRelationOf(false), row.ownCause)
			// A package that does not release, inside the consumer's folder,
			// adds no task: it only makes the folder one the consumer shares.
			waiting.Releases["nested"] = &plan.Release{Current: ccme.Version{Major: 1}, Next: ccme.Version{Major: 1},
				Pkg: &model.Package{Name: "nested", Dir: "b/nested", Space: waiting.Releases["a"].Pkg.Space}}
			current, err := (&Executor{}).CompileTaskGraph(speculating)
			require.NoError(t, err)
			previous, err := (&Executor{}).CompileTaskGraph(waiting)
			require.NoError(t, err)
			assert.Equal(t, row.isDifferent, current.Digest() != previous.Digest())
		})
	}
}

// TestRunConsumerOwedByTwoProvidersProceedsPastOneFailure is vector 80g:
// neither provider's failure alone blocks the consumer, so its version frame
// reads neither planned version early, and when one provider fails it
// proceeds on the other's publication.
func TestRunConsumerOwedByTwoProvidersProceedsPastOneFailure(t *testing.T) {
	for _, relation := range []*models.StageRelation{models.StageRelationOf(false), {Build: models.StageWaitNone}} {
		t.Run(string(relation.Build), func(t *testing.T) {
			p := mkPlan(planSpec{Deps: map[string][]string{"c": {"p1", "p2"}}, Names: []string{"p1", "p2", "c"}})
			consumer := *p.Releases["c"].Pkg.Space
			consumer.VersionScript = []string{"version"}
			p.Releases["c"].Pkg.Space = &consumer
			for _, name := range []string{"p1", "p2"} {
				provider := *p.Releases[name].Pkg.Space
				provider.ProviderRelation = model.NewStageRelation(relation)
				p.Releases[name].Pkg.Space = &provider
			}
			speculation := newPickupSpeculation(p)
			assert.False(t, speculation.IsSpeculative("c", "p1"), "p2's contribution survives p1's failure")
			assert.False(t, speculation.IsSpeculative("c", "p2"), "p1's contribution survives p2's failure")

			runner := &fakeRunner{fail: map[string]bool{"publish p1": true}}
			res := newDebugExecutor(runner, &syncLog{}).Run(context.Background(), p)

			require.Equal(t, StatusFailed, res["p1"].Status)
			require.Equal(t, StatusPublished, res["c"].Status, "%v", res["c"].Err)
			assert.Less(t, runner.indexOf("publish p2"), runner.indexOf("version c"),
				"the frame waited for the provider that published")
			assert.Equal(t, "1.0.1", envValue(t, runner.envs["version c"], "DISPAT_UPDATED_P2_NEW_VERSION"))
			assert.NotContains(t, runner.envs["version c"], "DISPAT_UPDATED_P1_NEW_VERSION=1.0.1",
				"the frame names no version of the provider that failed")
		})
	}
}
