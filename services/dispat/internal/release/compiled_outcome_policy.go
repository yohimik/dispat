// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

import (
	"slices"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	compiledPackageInitialPolicyCount          = 0
	compiledPackageProviderHasBlockingRelation = true
	compiledPackageProviderHasDeadOutcome      = true
	compiledPackageNoProviderIdentity          = ""
	compiledPackageOutcomeAllowsTask           = false
	compiledPackageOutcomeBlocksTask           = true
	compiledPackageSourceIsLive                = true
	compiledPackageVisited                     = true
	compiledPackageNoSourceCount               = 0
	compiledPackageNoQueueCount                = 0
)

// ContributionTraversable answers the workspace graph §19.3 reads beyond the
// package it decides: every package's providers over publish.blockingKinds
// and over propagation.kinds, packages this run does not release included.
type ContributionTraversable interface {
	BlockingProvidersOf(pkg string) []string
	PropagationProvidersOf(pkg string) []string
}

// planContributionGraph reads the contribution graph off a plan. A hand-built
// plan without the kind-selected indexes reads Providers for both, as the
// rest of the executor does.
type planContributionGraph struct {
	plan *plan.Plan
}

func newPlanContributionGraph(p *plan.Plan) planContributionGraph {
	return planContributionGraph{plan: p}
}

func (g planContributionGraph) BlockingProvidersOf(pkg string) []string {
	if g.plan.BlockingProviders == nil {
		return g.plan.Providers[pkg]
	}
	return g.plan.BlockingProviders[pkg]
}

func (g planContributionGraph) PropagationProvidersOf(pkg string) []string {
	if g.plan.PropagationProviders == nil {
		return g.plan.Providers[pkg]
	}
	return g.plan.PropagationProviders[pkg]
}

// CompiledPackagePolicy is the immutable §19.3 predicate input for one
// package. It is exported from the same plan and reach index as SkipPolicy.
type CompiledPackagePolicy struct {
	Package        string
	Providers      []string
	Propagation    []string
	Reached        []string
	DueTo          []string
	Updates        []string
	ChannelFrom    string
	Direct         []string
	Blocking       map[string]bool
	OwnCause       bool
	ChannelChanged bool
}

func (c *CompiledTaskGraph) PackagePolicies() []CompiledPackagePolicy {
	if c == nil || c.plan == nil {
		return nil
	}
	policies := make([]CompiledPackagePolicy, compiledPackageInitialPolicyCount, len(c.plan.Releases))
	for name, rel := range c.plan.Releases {
		if rel == nil {
			continue
		}
		policies = append(policies, compilePackagePolicy(name, c.plan, c.blocking.Indirect(name)))
	}
	for _, name := range unplannedGraphPackages(c.plan) {
		policies = append(policies, compileGraphPackagePolicy(name, c.plan, c.blocking.Indirect(name)))
	}
	slices.SortFunc(policies, func(a, b CompiledPackagePolicy) int { return compareString(a.Package, b.Package) })
	return policies
}

func compilePackagePolicy(name string, pl *plan.Plan, reached []string) CompiledPackagePolicy {
	rel := pl.Releases[name]
	p := compileGraphPackagePolicy(name, pl, reached)
	p.DueTo, p.ChannelFrom = slices.Clone(rel.DueTo), rel.ChannelFrom
	p.OwnCause, p.ChannelChanged = rel.IsFreshOwnBump() || rel.Pinned, rel.IsChannelChanged()
	for _, update := range rel.Updates {
		p.Updates = append(p.Updates, update.Name)
	}
	return p
}

// compileGraphPackagePolicy is the part of a package's policy the graph alone
// gives: its edges and its providers' relations. §19.3's closure and
// contribution walks cross every package of the workspace graph, so a peer
// deciding from the signed policies needs these for a package the plan does
// not release as much as for one it does.
func compileGraphPackagePolicy(name string, pl *plan.Plan, reached []string) CompiledPackagePolicy {
	graph := newPlanContributionGraph(pl)
	p := CompiledPackagePolicy{Package: name, Providers: slices.Clone(pl.Providers[name]),
		Propagation: slices.Clone(graph.PropagationProvidersOf(name)),
		Reached:     slices.Clone(reached), Direct: slices.Clone(graph.BlockingProvidersOf(name)),
		Blocking: make(map[string]bool)}
	for _, provider := range append(slices.Clone(p.Direct), p.Reached...) {
		if pr := pl.Releases[provider]; pr != nil && pr.Pkg != nil && pr.Pkg.Space != nil &&
			pr.Pkg.Space.ProviderRelation.IsBlocking {
			p.Blocking[provider] = compiledPackageProviderHasBlockingRelation
		}
	}
	return p
}

// unplannedGraphPackages lists the packages the plan's graph names without a
// release of their own, sorted. A computed plan has a release for every
// workspace package, so this is empty there; a plan built by hand can name a
// package only in its edges, and the executor's walk still crosses it.
func unplannedGraphPackages(pl *plan.Plan) []string {
	seen := make(map[string]bool)
	var names []string
	add := func(name string) {
		if seen[name] || pl.Releases[name] != nil {
			return
		}
		seen[name] = compiledPackageVisited
		names = append(names, name)
	}
	for _, edges := range []map[string][]string{pl.Providers, pl.BlockingProviders, pl.PropagationProviders} {
		for consumer, providers := range edges {
			add(consumer)
			for _, provider := range providers {
				add(provider)
			}
		}
	}
	slices.Sort(names)
	return names
}

// EvaluateCompiledPackagePolicy is the shared §19.3 decision kernel for the
// compiled executor and a peer consuming the signed descriptor. The graph
// answers for the packages beyond p, which the contribution walk may cross.
func EvaluateCompiledPackagePolicy(p CompiledPackagePolicy, graph ContributionTraversable,
	outcome func(string) PackageOutcome) (bool, string) {
	badProvider, blockingProvider := compiledPackageNoProviderIdentity, compiledPackageNoProviderIdentity
	bad := make(map[string]bool)
	markDead := func(provider string) {
		if !outcome(provider).dead() {
			return
		}
		bad[provider], badProvider = compiledPackageProviderHasDeadOutcome, provider
	}
	for _, providers := range [][]string{p.Providers, p.Reached, p.DueTo, p.Updates} {
		for _, provider := range providers {
			markDead(provider)
		}
	}
	if p.ChannelFrom != compiledPackageNoProviderIdentity {
		markDead(p.ChannelFrom)
	}
	if badProvider == compiledPackageNoProviderIdentity {
		return compiledPackageOutcomeAllowsTask, compiledPackageNoProviderIdentity
	}
	for _, providers := range [][]string{p.Direct, p.Reached} {
		for _, provider := range providers {
			if !bad[provider] {
				continue
			}
			if outcome(provider) == OutcomeRecordBlocked {
				return compiledPackageOutcomeBlocksTask, provider
			}
			if p.Blocking[provider] {
				blockingProvider = provider
			}
		}
	}
	if blockingProvider != compiledPackageNoProviderIdentity {
		return compiledPackageOutcomeBlocksTask, blockingProvider
	}
	if p.OwnCause || p.ChannelChanged && (p.ChannelFrom == compiledPackageNoProviderIdentity || !bad[p.ChannelFrom]) {
		return compiledPackageOutcomeAllowsTask, compiledPackageNoProviderIdentity
	}
	for _, update := range p.Updates {
		if !bad[update] {
			return compiledPackageOutcomeAllowsTask, compiledPackageNoProviderIdentity
		}
	}
	if hasSurvivingContribution(p.Package, p.DueTo, graph, outcome) {
		return compiledPackageOutcomeAllowsTask, compiledPackageNoProviderIdentity
	}
	return compiledPackageOutcomeBlocksTask, badProvider
}

// hasSurvivingContribution reports whether a contribution the package is owed
// (§13.4a) still reaches it once some packages failed or were blocked: its
// source is not among them, and a path over propagation.kinds runs from the
// source to the package without passing one of them that the package depends
// on over publish.blockingKinds (§19.3). One reached over any other edge kind
// is passed: an optional dependency that failed leaves the package its
// baseline, and the contribution behind it still arrives. A version picked up
// from a live direct provider is counted by the caller; this is the case where
// every direct provider that carried the contribution is dead.
func hasSurvivingContribution(pkg string, dueTo []string, graph ContributionTraversable,
	outcome func(string) PackageOutcome) bool {
	sources := make(map[string]bool, len(dueTo))
	for _, source := range dueTo {
		if !outcome(source).dead() {
			sources[source] = compiledPackageSourceIsLive
		}
	}
	if len(sources) == compiledPackageNoSourceCount {
		return false
	}
	closure := newBlockingClosure(pkg, graph)
	seen := map[string]bool{pkg: compiledPackageVisited}
	queue := []string{pkg}
	for len(queue) > compiledPackageNoQueueCount {
		name := queue[0]
		queue = queue[1:]
		for _, provider := range graph.PropagationProvidersOf(name) {
			if seen[provider] {
				continue
			}
			seen[provider] = compiledPackageVisited
			if outcome(provider).dead() && closure.IsDependedOn(provider) {
				continue
			}
			if sources[provider] {
				return true
			}
			queue = append(queue, provider)
		}
	}
	return false
}

// blockingClosure is every package one package depends on over
// publish.blockingKinds, transitively and through packages this run does not
// release (§19.3's full-graph closure). It is walked on the first question,
// since most contribution walks meet no dead package at all.
type blockingClosure struct {
	root    string
	graph   ContributionTraversable
	members map[string]bool
}

func newBlockingClosure(root string, graph ContributionTraversable) *blockingClosure {
	return &blockingClosure{root: root, graph: graph}
}

// IsDependedOn reports whether the root depends on name over blocking edges.
func (c *blockingClosure) IsDependedOn(name string) bool {
	if c.members == nil {
		c.members = make(map[string]bool)
		queue := []string{c.root}
		for len(queue) > compiledPackageNoQueueCount {
			current := queue[0]
			queue = queue[1:]
			for _, provider := range c.graph.BlockingProvidersOf(current) {
				if c.members[provider] || provider == c.root {
					continue
				}
				c.members[provider] = compiledPackageVisited
				queue = append(queue, provider)
			}
		}
	}
	return c.members[name]
}
