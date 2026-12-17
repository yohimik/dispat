// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

// contributionEdgeKind is one ordered pair's edge in the exhaustive check:
// none, a kind in publish.blockingKinds, or one outside it (optional).
type contributionEdgeKind int

const (
	contributionNoEdge contributionEdgeKind = iota
	contributionBlockingEdge
	contributionOptionalEdge
	contributionEdgeKindCount
)

// contributionPackageCount is the largest workspace the exhaustive check
// enumerates: 3^6 edge sets, every non-empty set of changed packages and
// every set of failed packages among those planned.
const contributionPackageCount = 4

// smallWorkspace is packages 0..count-1 with edges from a lower index to a
// higher one, every edge propagating, and the packages changed on their own.
// It is the model of SPEC §19.3 the kernel is held to, written forwards and
// from the definition rather than from the kernel's walk.
type smallWorkspace struct {
	count   int
	kinds   [contributionPackageCount][contributionPackageCount]contributionEdgeKind
	sources [contributionPackageCount]bool
}

func (w *smallWorkspace) name(index int) string { return fmt.Sprintf("p%d", index) }

func (w *smallWorkspace) hasEdge(provider, consumer int) bool {
	return w.kinds[provider][consumer] != contributionNoEdge
}

// reaches is a path from one package to another whose packages between the
// two avoid the given set.
func (w *smallWorkspace) reaches(from, to int, avoid [contributionPackageCount]bool) bool {
	reached := [contributionPackageCount]bool{}
	reached[from] = true
	for vertex := from + 1; vertex <= to; vertex++ {
		if avoid[vertex] && vertex != to {
			continue
		}
		for provider := from; provider < vertex; provider++ {
			if reached[provider] && w.hasEdge(provider, vertex) {
				reached[vertex] = true
			}
		}
	}
	return reached[to]
}

func (w *smallWorkspace) planned() [contributionPackageCount]bool {
	var planned [contributionPackageCount]bool
	for consumer := 0; consumer < w.count; consumer++ {
		planned[consumer] = w.sources[consumer]
		for source := 0; source < consumer; source++ {
			if w.sources[source] && w.reaches(source, consumer, [contributionPackageCount]bool{}) {
				planned[consumer] = true
			}
		}
	}
	return planned
}

// blockingAncestors is every package one depends on over blocking edges,
// through any package.
func (w *smallWorkspace) blockingAncestors(of int) [contributionPackageCount]bool {
	var ancestors [contributionPackageCount]bool
	for consumer := of; consumer >= 0; consumer-- {
		if consumer != of && !ancestors[consumer] {
			continue
		}
		for provider := 0; provider < consumer; provider++ {
			if w.kinds[provider][consumer] == contributionBlockingEdge {
				ancestors[provider] = true
			}
		}
	}
	return ancestors
}

// settleBySpecification blocks a planned package with no change of its own
// that did not fail when no cause survives: no direct provider that is
// planned and neither failed nor blocked, and no source that is neither,
// reaching it along a path that avoids every failed or blocked package it
// depends on over blocking edges.
func (w *smallWorkspace) settleBySpecification(failed [contributionPackageCount]bool) [contributionPackageCount]bool {
	planned := w.planned()
	var blocked [contributionPackageCount]bool
	for consumer := 0; consumer < w.count; consumer++ {
		if !planned[consumer] || failed[consumer] || w.sources[consumer] {
			continue
		}
		ancestors := w.blockingAncestors(consumer)
		var dead, cut [contributionPackageCount]bool
		for index := 0; index < w.count; index++ {
			dead[index] = failed[index] || blocked[index]
			cut[index] = dead[index] && ancestors[index]
		}
		hasCause := false
		for provider := 0; provider < consumer; provider++ {
			if w.hasEdge(provider, consumer) && planned[provider] && !dead[provider] {
				hasCause = true
			}
			if w.sources[provider] && !dead[provider] && w.reaches(provider, consumer, cut) {
				hasCause = true
			}
		}
		blocked[consumer] = !hasCause
	}
	return blocked
}

// contributionTestGraph is the workspace as the kernel reads it.
type contributionTestGraph struct {
	blocking    map[string][]string
	propagation map[string][]string
}

func (g contributionTestGraph) BlockingProvidersOf(pkg string) []string    { return g.blocking[pkg] }
func (g contributionTestGraph) PropagationProvidersOf(pkg string) []string { return g.propagation[pkg] }

func (w *smallWorkspace) graph() contributionTestGraph {
	g := contributionTestGraph{blocking: map[string][]string{}, propagation: map[string][]string{}}
	for consumer := 0; consumer < w.count; consumer++ {
		for provider := 0; provider < consumer; provider++ {
			if !w.hasEdge(provider, consumer) {
				continue
			}
			g.propagation[w.name(consumer)] = append(g.propagation[w.name(consumer)], w.name(provider))
			if w.kinds[provider][consumer] == contributionBlockingEdge {
				g.blocking[w.name(consumer)] = append(g.blocking[w.name(consumer)], w.name(provider))
			}
		}
	}
	return g
}

// policy is what the plan gives one package with no change of its own:
// DueTo the changed packages that reach it, Updates its planned providers.
func (w *smallWorkspace) policy(consumer int, g contributionTestGraph) CompiledPackagePolicy {
	planned := w.planned()
	name := w.name(consumer)
	p := CompiledPackagePolicy{Package: name, Providers: g.propagation[name], Propagation: g.propagation[name],
		Direct: g.blocking[name], Blocking: map[string]bool{}}
	for provider := 0; provider < consumer; provider++ {
		if w.sources[provider] && w.reaches(provider, consumer, [contributionPackageCount]bool{}) {
			p.DueTo = append(p.DueTo, w.name(provider))
		}
		if w.hasEdge(provider, consumer) && planned[provider] {
			p.Updates = append(p.Updates, w.name(provider))
		}
	}
	return p
}

func (w *smallWorkspace) settleByKernel(failed [contributionPackageCount]bool) [contributionPackageCount]bool {
	planned, g := w.planned(), w.graph()
	outcomes := map[string]PackageOutcome{}
	var blocked [contributionPackageCount]bool
	for consumer := 0; consumer < w.count; consumer++ {
		name := w.name(consumer)
		switch {
		case !planned[consumer]:
		case failed[consumer]:
			outcomes[name] = OutcomeFailed
		case w.sources[consumer]:
			outcomes[name] = OutcomePublished
		default:
			skip, _ := EvaluateCompiledPackagePolicy(w.policy(consumer, g), g,
				func(provider string) PackageOutcome { return outcomes[provider] })
			blocked[consumer] = skip
			outcomes[name] = OutcomePublished
			if skip {
				outcomes[name] = OutcomeSkipped
			}
		}
	}
	return blocked
}

// plan is the workspace as a hand-built plan, for the speculation index.
func (w *smallWorkspace) plan() *plan.Plan {
	planned, g := w.planned(), w.graph()
	spec := planSpec{OwnBump: map[string]ccme.Bump{}}
	for index := 0; index < w.count; index++ {
		if !planned[index] {
			continue
		}
		spec.Names = append(spec.Names, w.name(index))
		if w.sources[index] {
			spec.OwnBump[w.name(index)] = ccme.BumpPatch
		}
	}
	p := mkPlan(spec)
	p.Providers, p.BlockingProviders, p.PropagationProviders = g.propagation, g.blocking, g.propagation
	for index := 0; index < w.count; index++ {
		if !planned[index] {
			continue
		}
		policy := w.policy(index, g)
		rel := p.Releases[w.name(index)]
		rel.DueTo, rel.Updates = policy.DueTo, nil
		for _, provider := range policy.Updates {
			rel.Updates = append(rel.Updates, plan.ProviderUpdate{Name: provider})
		}
	}
	return p
}

// forEachSmallWorkspace enumerates every edge set over count packages and
// every non-empty set of changed packages.
func forEachSmallWorkspace(count int, visit func(w *smallWorkspace)) {
	pairs := [][2]int{}
	for consumer := 0; consumer < count; consumer++ {
		for provider := 0; provider < consumer; provider++ {
			pairs = append(pairs, [2]int{provider, consumer})
		}
	}
	edgeSets := 1
	for range pairs {
		edgeSets *= int(contributionEdgeKindCount)
	}
	for code := 0; code < edgeSets; code++ {
		w := &smallWorkspace{count: count}
		rest := code
		for _, pair := range pairs {
			w.kinds[pair[0]][pair[1]] = contributionEdgeKind(rest % int(contributionEdgeKindCount))
			rest /= int(contributionEdgeKindCount)
		}
		for mask := 1; mask < 1<<count; mask++ {
			for index := 0; index < count; index++ {
				w.sources[index] = mask&(1<<index) != 0
			}
			visit(w)
		}
	}
}

// failureSets lists every set of failed packages among the planned ones.
func (w *smallWorkspace) failureSets() [][contributionPackageCount]bool {
	planned := w.planned()
	var sets [][contributionPackageCount]bool
	for mask := 0; mask < 1<<w.count; mask++ {
		var failed [contributionPackageCount]bool
		isPlanned := true
		for index := 0; index < w.count; index++ {
			failed[index] = mask&(1<<index) != 0
			isPlanned = isPlanned && (!failed[index] || planned[index])
		}
		if isPlanned {
			sets = append(sets, failed)
		}
	}
	return sets
}

// TestCompiledPackagePolicyBlocksExactlyWhereNoCauseSurvives holds the §19.3
// kernel to the rule on every workspace of up to four packages: a package is
// blocked when none of its picked-up providers is live and every contribution
// it is owed either comes from a dead source or passes a dead package it
// depends on over publish.blockingKinds. Vector 79's shape, the failed
// provider over an optional edge, is one of the cases, and so is vector 70's.
func TestCompiledPackagePolicyBlocksExactlyWhereNoCauseSurvives(t *testing.T) {
	cases := 0
	for count := 1; count <= contributionPackageCount; count++ {
		forEachSmallWorkspace(count, func(w *smallWorkspace) {
			for _, failed := range w.failureSets() {
				cases++
				want, got := w.settleBySpecification(failed), w.settleByKernel(failed)
				if want != got {
					t.Fatalf("edges %v changed %v failed %v: specification blocks %v, kernel blocks %v",
						w.kinds, w.sources, failed, want, got)
				}
			}
		})
	}
	require.Positive(t, cases)
}

// TestPickupSpeculationIsSoundOnEverySmallWorkspace: wherever the index lets
// a consumer's version frame read a provider's planned version, every run in
// which that provider fails or is blocked and the consumer does not fail
// blocks the consumer, so nothing read over the planned version ships.
func TestPickupSpeculationIsSoundOnEverySmallWorkspace(t *testing.T) {
	speculative := 0
	forEachSmallWorkspace(contributionPackageCount, func(w *smallWorkspace) {
		planned := w.planned()
		speculation := newPickupSpeculation(w.plan())
		failureSets := w.failureSets()
		for consumer := 0; consumer < w.count; consumer++ {
			for provider := 0; provider < consumer; provider++ {
				if !planned[consumer] || !planned[provider] || !w.hasEdge(provider, consumer) ||
					!speculation.IsSpeculative(w.name(consumer), w.name(provider)) {
					continue
				}
				speculative++
				for _, failed := range failureSets {
					blocked := w.settleBySpecification(failed)
					if (failed[provider] || blocked[provider]) && !failed[consumer] && !blocked[consumer] {
						t.Fatalf("edges %v changed %v failed %v: %s speculates on %s and proceeds",
							w.kinds, w.sources, failed, w.name(consumer), w.name(provider))
					}
				}
			}
		}
	})
	require.Positive(t, speculative)
}

// TestPickupSpeculationWaitsWhereTheContributionPassesTheProvider: vector
// 79's shape against vector 70's. `docs` is owed `core`'s contribution
// through `ui`; over an optional edge `ui`'s failure leaves it, so `docs`'s
// frame waits for `ui`'s record, and over a required edge it does not, so the
// frame may read `ui`'s planned version.
func TestPickupSpeculationWaitsWhereTheContributionPassesTheProvider(t *testing.T) {
	for kind, isSpeculative := range map[contributionEdgeKind]bool{
		contributionOptionalEdge: false, contributionBlockingEdge: true,
	} {
		w := &smallWorkspace{count: 3}
		w.kinds[0][1], w.kinds[1][2] = contributionBlockingEdge, kind
		w.sources[0] = true
		assert.Equal(t, isSpeculative, newPickupSpeculation(w.plan()).IsSpeculative("p2", "p1"), "kind %d", kind)
		var failed [contributionPackageCount]bool
		failed[1] = true
		assert.Equal(t, isSpeculative, w.settleByKernel(failed)[2], "kind %d", kind)
	}
}

// TestBlockingClosureCrossesEveryPackageOverBlockingEdgesOnly: the closure
// that cuts a contribution is §19.3's full-graph one. It goes on through a
// package whatever that package's outcome, and an optional edge ends it.
func TestBlockingClosureCrossesEveryPackageOverBlockingEdgesOnly(t *testing.T) {
	g := contributionTestGraph{blocking: map[string][]string{
		"app": {"mid"}, "mid": {"base"}, "docs": {}, "base": {},
	}, propagation: map[string][]string{"app": {"mid", "docs"}, "docs": {"base"}}}
	closure := newBlockingClosure("app", g)
	assert.True(t, closure.IsDependedOn("mid"))
	assert.True(t, closure.IsDependedOn("base"), "two blocking hops away is still in the closure")
	assert.False(t, closure.IsDependedOn("docs"), "an optional edge ends the closure")
	assert.False(t, closure.IsDependedOn("app"))
}

// TestOutcomeEvaluatorPassesAFailedOptionalProviderOnAComputedGraph: the
// compiled executor reads the plan's propagation edges, not every declared
// one. A devDependencies path from the source does not carry its
// contribution, so with the optional provider's edge left out of
// propagation.kinds the consumer is blocked.
func TestOutcomeEvaluatorPassesAFailedOptionalProviderOnAComputedGraph(t *testing.T) {
	for name, propagation := range map[string]map[string][]string{
		"optional edge propagates": {"ui": {"core"}, "docs": {"ui"}},
		"optional edge left out":   {"ui": {"core"}},
	} {
		t.Run(name, func(t *testing.T) {
			p := mkPlan(planSpec{Deps: map[string][]string{"ui": {"core"}, "docs": {"ui"}},
				Names: []string{"core", "ui", "docs"}, OwnBump: map[string]ccme.Bump{"core": ccme.BumpMinor}})
			p.Releases["docs"].DueTo = []string{"core"}
			p.BlockingProviders = map[string][]string{"ui": {"core"}}
			p.PropagationProviders = propagation
			compiled, err := newExecutor(execSpec{}).CompileTaskGraph(p)
			require.NoError(t, err)
			evaluator := compiled.NewOutcomeEvaluator()
			require.NoError(t, evaluator.Apply("core", OutcomePublished))
			require.NoError(t, evaluator.Apply("ui", OutcomeFailed))
			skip, _, err := evaluator.ShouldSkip("docs")
			require.NoError(t, err)
			assert.Equal(t, len(propagation["docs"]) == 0, skip)
			for _, policy := range compiled.PackagePolicies() {
				if policy.Package == "docs" {
					assert.Equal(t, propagation["docs"], policy.Propagation, "the signed policy carries the edges")
				}
			}
		})
	}
}

// signedPolicyGraph walks the graph the way a peer does: from the signed
// policies alone, each package's Direct and Propagation lists.
type signedPolicyGraph map[string]CompiledPackagePolicy

func (g signedPolicyGraph) BlockingProvidersOf(pkg string) []string    { return g[pkg].Direct }
func (g signedPolicyGraph) PropagationProvidersOf(pkg string) []string { return g[pkg].Propagation }

// TestSignedPoliciesDecideThroughAPackageThePlanDoesNotRelease: §19.3's
// closure crosses packages the run does not release. `c` depends on `u` and
// `u` on `d` over a blocking kind, and `d` carries `s`'s contribution to `c`
// over an optional edge. With `d` failed the closure reaches it through `u`,
// so `c` is blocked; a peer deciding from the signed policies reaches the
// same answer only if `u`'s edges are signed, though the plan has no release
// for `u`.
func TestSignedPoliciesDecideThroughAPackageThePlanDoesNotRelease(t *testing.T) {
	p := mkPlan(planSpec{Deps: map[string][]string{"d": {"s"}, "c": {"d"}},
		Names: []string{"s", "d", "c"}, OwnBump: map[string]ccme.Bump{"s": ccme.BumpMinor}})
	p.Providers["c"] = []string{"d", "u"}
	p.Providers["u"] = []string{"d"}
	p.Releases["c"].DueTo = []string{"s"}
	p.Releases["c"].Updates = []plan.ProviderUpdate{{Name: "d"}}
	p.BlockingProviders = map[string][]string{"d": {"s"}, "c": {"u"}, "u": {"d"}}
	p.PropagationProviders = map[string][]string{"d": {"s"}, "c": {"d"}}
	compiled, err := newExecutor(execSpec{}).CompileTaskGraph(p)
	require.NoError(t, err)
	evaluator := compiled.NewOutcomeEvaluator()
	require.NoError(t, evaluator.Apply("s", OutcomePublished))
	require.NoError(t, evaluator.Apply("d", OutcomeFailed))
	skip, blocker, err := evaluator.ShouldSkip("c")
	require.NoError(t, err)
	require.True(t, skip, "the full-graph closure reaches d through u")
	assert.Equal(t, "d", blocker)

	signed := make(signedPolicyGraph)
	for _, policy := range compiled.PackagePolicies() {
		signed[policy.Package] = policy
	}
	outcomes := map[string]PackageOutcome{"s": OutcomePublished, "d": OutcomeFailed}
	signedSkip, signedBlocker := EvaluateCompiledPackagePolicy(signed["c"], signed,
		func(name string) PackageOutcome { return outcomes[name] })
	assert.Equal(t, skip, signedSkip, "the peer decides as the executor does")
	assert.Equal(t, blocker, signedBlocker)
	assert.Equal(t, []string{"d"}, signed["u"].Direct, "the plan's graph names u, so its edges are signed")
}
