// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package plan

import (
	"slices"
	"sort"
)

// pickupWait is a consumer taking up a releasing provider's new version.
type pickupWait struct {
	provider, consumer string
}

const (
	// pickupWaitPhaseOwnCause and pickupWaitPhaseAny are the two passes of
	// resolveDeferredPickups: the pickups of consumers with a cause of their
	// own first, then every pickup left.
	pickupWaitPhaseOwnCause = true
	pickupWaitPhaseAny      = false
	// pickupNodesPerPackage is a package's version stage, build and record
	// in the graph resolveDeferredPickups reads.
	pickupNodesPerPackage = 3
	pickupVersionNode     = 0
	pickupBuildNode       = 1
	pickupRecordNode      = 2
)

// pickupGraph is the run's task order at the grain resolveDeferredPickups
// needs: three nodes per package, its version stage before its build before
// its record. fixed holds the edges no pickup decides: those within a
// package, the publication and propagation orders and publish.blockingKinds
// between records, and the waits of builds on their providers' builds or
// records under the provider relation (§19.2a).
type pickupGraph struct {
	index map[string]int
	fixed [][]int
}

func (g pickupGraph) node(name string, step int) int {
	return g.index[name]*pickupNodesPerPackage + step
}

// resolveDeferredPickups lists, per consumer and sorted, the providers whose
// new version it does not take up in this run (§19.3, §9.4). Taking up a
// releasing provider's version makes the consumer's version stage wait for
// the provider's record (§19.2a) and, where the consumer has no cause of its
// own that survives every failure, its own record as well. Pickups are given
// up one at a time, in the plan's order, while one of their waits lies on a
// cycle of the run's order and is not already implied by the edges no pickup
// decides: first the pickups of consumers with a cause of their own, which
// give up only their manifests' freshness, then the others. A pickup whose
// waits close no cycle once the earlier ones are given up keeps its version,
// and one given up is taken back at the end where its waits then close none.
// A cycle left afterwards runs through the fixed edges alone, which section
// 13.11 refuses whatever the pickups.
func (cp *computation) resolveDeferredPickups() map[string][]string {
	g := cp.newPickupGraph()
	waits := cp.resolvePickupWaits()
	deferred := make(map[string][]string)
	isDeferred := func(w pickupWait) bool { return slices.Contains(deferred[w.consumer], w.provider) }
	resolveGraph := func() [][]int {
		out := make([][]int, len(g.fixed))
		for i := range g.fixed {
			out[i] = slices.Clone(g.fixed[i])
		}
		for _, w := range waits {
			if isDeferred(w) {
				continue
			}
			for _, edge := range cp.resolvePickupEdges(g, w) {
				out[edge[0]] = append(out[edge[0]], edge[1])
			}
		}
		return out
	}
	// Only a wait inside a strongly connected component can lie on a cycle,
	// and giving pickups up only ever removes edges.
	component, _ := stronglyConnected(resolveGraph())
	for _, phase := range []bool{pickupWaitPhaseOwnCause, pickupWaitPhaseAny} {
		for _, w := range waits {
			if isDeferred(w) || phase == pickupWaitPhaseOwnCause && !cp.hasIndependentCause(cp.rel[w.consumer]) {
				continue
			}
			var out [][]int
			for _, edge := range cp.resolvePickupEdges(g, w) {
				if component[edge[0]] != component[edge[1]] || isReachable(g.fixed, edge[0], edge[1]) {
					continue
				}
				if out == nil {
					out = resolveGraph()
				}
				if isReachable(out, edge[1], edge[0]) {
					deferred[w.consumer] = append(deferred[w.consumer], w.provider)
					break
				}
			}
		}
	}
	cp.restoreDeferredPickups(waits, deferred, resolveGraph)
	for _, names := range deferred {
		sort.Strings(names)
	}
	return deferred
}

// restoreDeferredPickups takes back, in the same order, every pickup given up
// whose waits close no cycle with everything still kept: a pickup examined
// early can lie on a cycle only through a later one that was given up too
// (§19.3). Taking one back never puts another on a cycle that the check
// before it did not see, since a cycle that taking one back closes runs
// through that one's own waits, which its check reads.
func (cp *computation) restoreDeferredPickups(waits []pickupWait, deferred map[string][]string,
	resolveGraph func() [][]int) {
	g := cp.newPickupGraph()
	for _, w := range waits {
		if !slices.Contains(deferred[w.consumer], w.provider) {
			continue
		}
		kept := slices.DeleteFunc(slices.Clone(deferred[w.consumer]), func(p string) bool { return p == w.provider })
		previous := deferred[w.consumer]
		deferred[w.consumer] = kept
		out := resolveGraph()
		isCycle := false
		for _, edge := range cp.resolvePickupEdges(g, w) {
			if isReachable(out, edge[1], edge[0]) {
				isCycle = true
				break
			}
		}
		if isCycle {
			deferred[w.consumer] = previous
			continue
		}
		if len(kept) == 0 {
			delete(deferred, w.consumer)
		}
	}
}

// newPickupGraph builds the fixed edges of the run's order.
func (cp *computation) newPickupGraph() pickupGraph {
	g := pickupGraph{index: make(map[string]int, len(cp.pkgs))}
	for i, p := range cp.pkgs {
		g.index[p.Name] = i
	}
	g.fixed = make([][]int, len(cp.pkgs)*pickupNodesPerPackage)
	add := func(from, to int) { g.fixed[from] = append(g.fixed[from], to) }
	for _, p := range cp.pkgs {
		add(g.node(p.Name, pickupVersionNode), g.node(p.Name, pickupBuildNode))
		add(g.node(p.Name, pickupBuildNode), g.node(p.Name, pickupRecordNode))
	}
	for pair := range cp.orderedPairs {
		add(g.node(pair.provider, pickupRecordNode), g.node(pair.consumer, pickupRecordNode))
	}
	for consumer, providers := range cp.blockingProviders {
		for _, provider := range providers {
			add(g.node(provider, pickupRecordNode), g.node(consumer, pickupRecordNode))
		}
	}
	for consumer, providers := range cp.providers {
		for _, name := range providers {
			provider := cp.byName[name]
			if provider == nil {
				continue
			}
			if provider.Space == nil || provider.Space.ProviderRelation.IsBuildWaitingBuild() {
				add(g.node(name, pickupBuildNode), g.node(consumer, pickupBuildNode))
			}
			if provider.Space != nil && provider.Space.ProviderRelation.IsBuildWaitingPublish() {
				add(g.node(name, pickupRecordNode), g.node(consumer, pickupBuildNode))
			}
		}
	}
	return g
}

// resolvePickupEdges is what a pickup makes its consumer wait for: its
// version stage, where it has one, and its record, where it has no cause of
// its own and no order already puts the provider first.
func (cp *computation) resolvePickupEdges(g pickupGraph, w pickupWait) [][2]int {
	rel := cp.rel[w.consumer]
	var edges [][2]int
	if isVersionFrameWaiting(rel) {
		edges = append(edges, [2]int{g.node(w.provider, pickupRecordNode), g.node(w.consumer, pickupVersionNode)})
	}
	if !cp.hasIndependentCause(rel) && !cp.orderedPairs[dependencyPair{provider: w.provider, consumer: w.consumer}] {
		edges = append(edges, [2]int{g.node(w.provider, pickupRecordNode), g.node(w.consumer, pickupRecordNode)})
	}
	return edges
}

// resolvePickupWaits lists every releasing consumer's pickups of releasing
// providers, dependents in the plan's order and, for one dependent, its
// providers in that order (§19.3).
func (cp *computation) resolvePickupWaits() []pickupWait {
	rank := make(map[string]int, len(cp.order))
	for i, name := range cp.order {
		rank[name] = i
	}
	var waits []pickupWait
	for _, name := range cp.order {
		rel := cp.rel[name]
		if rel == nil || !rel.IsReleasing() {
			continue
		}
		start := len(waits)
		for _, update := range rel.Updates {
			if provider := cp.rel[update.Name]; update.Name != name && provider != nil && provider.IsReleasing() {
				waits = append(waits, pickupWait{provider: update.Name, consumer: name})
			}
		}
		// One dependent's providers in the plan's order too, so the versions
		// given up never depend on the order its manifests list them in.
		slices.SortStableFunc(waits[start:], func(a, b pickupWait) int { return rank[a.provider] - rank[b.provider] })
	}
	return waits
}

// hasIndependentCause is §19.3's own-cause test with every releasing package
// provisionally failed, as the executor's outcome waits ask it: a fresh bump,
// an exact pin, a channel change from a package that does not release, or a
// version picked up from a provider that published in an earlier run.
func (cp *computation) hasIndependentCause(rel *Release) bool {
	if rel.IsFreshOwnBump() || rel.Pinned {
		return true
	}
	if from := cp.rel[rel.ChannelFrom]; rel.IsChannelChanged() && (from == nil || !from.IsReleasing()) {
		return true
	}
	for _, update := range rel.Updates {
		if provider := cp.rel[update.Name]; provider == nil || !provider.IsReleasing() {
			return true
		}
	}
	return false
}

// isVersionFrameWaiting reports whether the release's version stage has a
// frame that writes or reads the versions it takes up, so that it waits for
// their providers' records (§19.2a). A frame that may read a planned version
// waits for nothing; this counts its wait all the same.
func isVersionFrameWaiting(rel *Release) bool {
	space := rel.Pkg.Space
	return space != nil && (space.AutoVersion != nil || len(space.BeforeVersionScript) != 0 ||
		len(space.VersionScript) != 0 || len(space.PostVersionScript) != 0)
}

// isReachable reports whether a path of edges leads from one node to another.
func isReachable(out [][]int, from, to int) bool {
	seen := make([]bool, len(out))
	queue := []int{from}
	seen[from] = true
	for len(queue) != 0 {
		node := queue[0]
		queue = queue[1:]
		if node == to {
			return true
		}
		for _, next := range out[node] {
			if !seen[next] {
				seen[next] = true
				queue = append(queue, next)
			}
		}
	}
	return false
}
