// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package plan

import (
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/kit/pkg/logger"

	"github.com/yohimik/dispat/services/dispat/internal/model"
)

// This file is §9.2, which is a three-phase procedure whose phases MUST NOT be
// merged:
//
//	phase 1  propagateChannels  — the channel axis, proposing a channel per package
//	phase 2  resolveChannels    — §13.8, settling channel(P) for every package
//	phase 3  propagateBumps     — the bump axis, admitted only where the origin's
//	                              release is resolvable by the target (§9.3a)
//
// The order is forced because phase 3 reads channel(P), which phase 2
// produces. There is no circularity in the other direction: phase 1 reads only
// the units and the packages' *baselines*, never a value computed in this run.
//
// The cost is a second pass over the unit list and a second set of graph
// traversals — not a second pass over history, which is walked once in §13.3
// and read by both. In a repository not running a prerelease train no unit
// carries a channel directive at all and phase 1 does nothing.

// propagationDepthLogField names how many edges from its source a package was
// reached. It is not "level": that key is the event's own severity.
const propagationDepthLogField = "depth"

// target is one package reached by a traversal, with the source package it was
// reached from and the number of edges away it sits.
type target struct {
	name  string
	from  string
	level int
}

// walk is reach() from §9.2: a breadth-first traversal down dependency edges
// from a unit's source packages, bounded by depth.
//
// G1 (termination) holds because every package is marked seen at most once, so
// the walk performs at most |V| expansions regardless of depth, cycles or "+*".
// G5 (no blast-radius widening) holds because the traversal depends only on the
// graph at HEAD and the unit's own knobs — never on what any run published — so
// a later run can only ever admit a subset of the first run's targets, as
// windows advance.
//
// Two properties are easy to lose and both are normative. A package reachable
// by several paths is visited once, at its *shortest* depth. And depth is
// measured from the originating source set as a whole, never recomputed from an
// intermediate package: a unit written "+1" reaches exactly the direct
// consumers of its own packages, in this run and in every later catch-up run,
// whatever released in between.
//
// The result is shared and MUST NOT be modified: a traversal depends on the
// graph at HEAD and on (sources, depth, kinds) alone, so it is computed once
// and handed to every unit that asks the same question (CCME §13.11). Two
// cache keys, because they recur differently. A unit written over one package
// is nearly every unit, and its walk at any depth is a prefix of that
// package's unbounded walk, which lists level by level, when that walk is
// already kept, or of the deepest bounded walk kept for that package;
// otherwise it is walked to its own depth, since a unit written "^" needs one
// level and not the whole reach (§13.11, appendix B.7a's chain).
// A unit over several packages is composed from its sources' walks where they
// are few, walked outright where they are many, and kept under its exact key
// either way: a control unit is asked about several times a run.
//
// With tracing on nothing is cached, so that every unit still narrates the
// edges it crossed.
func (cp *computation) walk(sources map[string]bool, depth int, kinds map[model.DepKind]bool) []target {
	if len(sources) == 0 || cp.log.IsEnabled(logger.LevelTrace) {
		return cp.walkLiteral(sources, depth, kinds)
	}
	if cp.walks == nil {
		cp.walks = &walkCache{single: make(map[walkKey][]target), shallow: make(map[sourceKinds]boundedWalk),
			exact: make(map[walkKey][]target)}
	}
	kindsKey := kindsCacheKey(kinds)
	if len(sources) == 1 {
		for s := range sources {
			return cp.walks.within(cp, s, depth, kindsKey, kinds)
		}
	}
	names := sortedKeys(sources)
	key := walkKey{sources: strings.Join(names, "\x00"), depth: depth, kinds: kindsKey}
	if walked, ok := cp.walks.exact[key]; ok {
		return walked
	}
	var walked []target
	if len(names) <= walkComposeLimit {
		walked = cp.walks.compose(cp, names, sources, depth, kindsKey, kinds)
	} else {
		walked = cp.walkLiteral(sources, depth, kinds)
	}
	cp.walks.keep(cp.walks.exact, key, walked)
	return walked
}

// walkComposeLimit is the source-set size up to which a unit's walk is composed
// from its sources' cached walks. Composition costs the summed size of those
// walks, one multi-source walk costs the graph once, so a unit scoped over much
// of the workspace is walked outright.
const walkComposeLimit = 8

// walkCacheBudget bounds the targets the cache retains, under both keys
// together (CCME §13.11). Past it a walk is still computed, just not kept: a
// chain of a few thousand packages holds a quadratic number of targets in its
// unbounded walks alone.
const walkCacheBudget = 4 << 20

// walkKey names one traversal. sources is one package for the single cache and
// the sorted set, NUL-joined, for the exact one.
type walkKey struct {
	sources string
	depth   int
	kinds   string
}

type walkCache struct {
	// single holds the unbounded walks from one source, level by level.
	single map[walkKey][]target
	// shallow holds, per source and kinds, the deepest bounded walk asked of a
	// source whose unbounded walk nobody asked for first. A shallower ask is a
	// prefix of it, so one bounded walk per source is kept, not one per depth.
	shallow map[sourceKinds]boundedWalk
	exact   map[walkKey][]target
	held    int // targets retained under any key, against walkCacheBudget
}

type sourceKinds struct{ source, kinds string }

type boundedWalk struct {
	depth   int
	targets []target
}

// keep retains a walk under its key while the budget allows.
func (wc *walkCache) keep(walks map[walkKey][]target, key walkKey, walked []target) {
	if wc.held+len(walked) > walkCacheBudget {
		return
	}
	wc.held += len(walked)
	walks[key] = walked
}

// from is the unbounded walk from one source package.
func (wc *walkCache) from(cp *computation, source, kindsKey string, kinds map[model.DepKind]bool) []target {
	key := walkKey{sources: source, depth: depthUnbounded, kinds: kindsKey}
	if walked, ok := wc.single[key]; ok {
		return walked
	}
	walked := cp.walkLiteral(map[string]bool{source: true}, depthUnbounded, kinds)
	wc.keep(wc.single, key, walked)
	return walked
}

// within is the walk from one source package to a depth.
func (wc *walkCache) within(cp *computation, source string, depth int, kindsKey string,
	kinds map[model.DepKind]bool) []target {

	if depth == depthUnbounded {
		return wc.from(cp, source, kindsKey, kinds)
	}
	if unbounded, ok := wc.single[walkKey{sources: source, depth: depthUnbounded, kinds: kindsKey}]; ok {
		return withinDepth(unbounded, depth)
	}
	key := sourceKinds{source: source, kinds: kindsKey}
	kept, ok := wc.shallow[key]
	if ok && kept.depth >= depth {
		return withinDepth(kept.targets, depth)
	}
	walked := slices.Clip(cp.walkLiteral(map[string]bool{source: true}, depth, kinds))
	if wc.held-len(kept.targets)+len(walked) <= walkCacheBudget {
		wc.held += len(walked) - len(kept.targets)
		wc.shallow[key] = boundedWalk{depth: depth, targets: walked}
	}
	return walked
}

// withinDepth is the part of an unbounded walk, or of one bounded deeper, a
// walk bounded at depth would have produced. A breadth-first walk lists its
// targets by level, and the walk to depth N is exactly its targets at level N
// or less, so that part is a prefix.
// The capacity is clipped so that nothing appended by a caller can reach the
// shared tail.
func withinDepth(walked []target, depth int) []target {
	if depth == depthUnbounded {
		return walked
	}
	n := sort.Search(len(walked), func(i int) bool { return walked[i].level > depth })
	return walked[:n:n]
}

// reachingSources is, for every target of a unit's walk, the sources of the
// unit within the unit's depth of it, in name order: §9.2's from(d) and
// §13.4a's reaching(u, D). A unit over one package, which is nearly every
// unit, reaches every target from that package, so its answer is that one
// name whatever the target. A unit over several is read off one walk per
// source, the cached walks its composed walk is built from, because the
// composed walk visits a target once and knows only the package it arrived
// from.
func (cp *computation) reachingSources(sources map[string]bool, depth int, kinds map[model.DepKind]bool) reachingSet {
	if len(sources) == 1 {
		return reachingSet{everyTarget: sortedKeys(sources)}
	}
	byTarget := make(map[string][]string)
	for _, s := range sortedKeys(sources) {
		for _, t := range cp.walk(map[string]bool{s: true}, depth, kinds) {
			byTarget[t.name] = append(byTarget[t.name], s)
		}
	}
	return reachingSet{byTarget: byTarget}
}

// reachingSet is reachingSources' answer: one list for every target when a
// single source reaches them all, and a list per target otherwise.
type reachingSet struct {
	everyTarget []string
	byTarget    map[string][]string
}

func (r reachingSet) of(target string) []string {
	if r.byTarget == nil {
		return r.everyTarget
	}
	return r.byTarget[target]
}

// compose is the multi-source walk read off its sources' walks.
//
// A multi-source breadth-first walk with its sources queued in name order
// gives every target its least distance from any source, credits it to the
// least-named source at that distance, and lists each level source by source,
// every source's targets in the order that source's own walk found them. All
// three follow from the queue being first-in first-out: a level is discovered
// by scanning the one before it in order, so each level stays grouped by
// origin in source order, and a target is found by the first node that can
// find it. The sources themselves are never targets (§9.2, seen = sources).
func (wc *walkCache) compose(cp *computation, names []string, sources map[string]bool,
	depth int, kindsKey string, kinds map[model.DepKind]bool) []target {

	type best struct{ level, source int }
	assigned := make(map[string]best)
	walks := make([][]target, len(names))
	deepest := 0
	for i, s := range names {
		walks[i] = wc.within(cp, s, depth, kindsKey, kinds)
		for _, t := range walks[i] {
			if sources[t.name] {
				continue
			}
			if b, ok := assigned[t.name]; !ok || t.level < b.level {
				assigned[t.name] = best{level: t.level, source: i}
			}
			deepest = max(deepest, t.level)
		}
	}
	out := make([]target, 0, len(assigned))
	next := make([]int, len(names)) // how far into each walk the levels so far reach
	for level := 1; level <= deepest; level++ {
		for i, s := range names {
			for ; next[i] < len(walks[i]) && walks[i][next[i]].level == level; next[i]++ {
				t := walks[i][next[i]]
				if b, ok := assigned[t.name]; ok && b.level == level && b.source == i {
					out = append(out, target{name: t.name, from: s, level: level})
				}
			}
		}
	}
	return out
}

// kindsCacheKey names a kind set. nil is every kind and an empty set is none,
// so the two must not share a key (kindSet); and a kind may be the empty
// string, which model.KindDependencies is, so each is quoted: the set holding
// only that kind must not read as the empty set either.
func kindsCacheKey(kinds map[model.DepKind]bool) string {
	if kinds == nil {
		return "*"
	}
	names := make([]string, 0, len(kinds))
	for k, on := range kinds {
		if on {
			names = append(names, strconv.Quote(string(k)))
		}
	}
	sort.Strings(names)
	return "[" + strings.Join(names, ",") + "]"
}

// walkLiteral is reach() written as §9.2 writes it, uncached.
//
// The queue is the sources followed by out itself: everything the walk
// discovers is queued in the order it is output, and carries the source it
// was reached from.
func (cp *computation) walkLiteral(sources map[string]bool, depth int, kinds map[model.DepKind]bool) []target {
	seeds := sortedKeys(sources)
	seen := make(map[string]bool, len(seeds))
	for _, s := range seeds {
		seen[s] = true
	}
	var out []target
	tracing := cp.log.IsEnabled(logger.LevelTrace)
	expand := func(cur target) {
		if depth != depthUnbounded && cur.level >= depth {
			return
		}
		for _, e := range cp.edges[cur.name] {
			if kinds != nil && !kinds[e.kind] {
				continue
			}
			if seen[e.to] {
				continue
			}
			seen[e.to] = true
			next := target{name: e.to, from: cur.from, level: cur.level + 1}
			if tracing {
				cp.log.Trace("plan: propagation edge", logger.Str("from", cur.name), logger.Str("to", e.to),
					logger.Str("origin", next.from), logger.Int(propagationDepthLogField, next.level), logger.Str("kind", string(e.kind)))
			}
			out = append(out, next)
		}
	}
	for _, s := range seeds {
		expand(target{name: s, from: s})
	}
	for i := 0; i < len(out); i++ {
		expand(out[i])
	}
	if cp.stats != nil {
		cp.stats.WalkTargets.Add(int64(len(out)))
	}
	return out
}

// ---------------------------------------------------------------------------
// phase 1: the channel axis (§9.2, §9.3)
// ---------------------------------------------------------------------------

// channelPick is a proposed channel for one package, with the unit that won.
type channelPick struct {
	channel  string
	provider string // the source package the proposal came from
	commit   string
}

func (cp *computation) propagateChannels() {
	for _, rec := range cp.commits { // newest commit first
		// §11.6 order: within a commit, the *last* unit wins, so it is visited
		// first and the first proposal recorded for a package is the winner.
		for i := len(rec.units) - 1; i >= 0; i-- {
			u := rec.units[i]
			if u.IsCancel() {
				continue
			}
			cprop := rec.channelPropagations[i]
			if cprop.inert() {
				continue
			}
			sources := cp.sourcePackages(rec, i)
			if len(sources) == 0 {
				continue
			}
			origin := cp.originChannel(u, sources, rec)

			reached, matched := 0, 0
			walked := cp.walk(sources, cprop.Depth, cprop.kinds)
			for _, t := range walked {
				if !cprop.allowsTarget(t.name) {
					continue
				}
				reached++
				// Admission is the TARGET's window, exactly as on the bump
				// axis (§13.3, fourth row).
				if !cp.inWindow(t.name, rec.key) {
					continue
				}
				if cp.containedInBaseline(t.name, rec.key) {
					// The target's baseline prerelease already answered this
					// proposal — whatever channel it released on is the
					// answer. Re-resolving would re-emit W200/W207 for a
					// decision made when the target published.
					continue
				}
				if cp.cancelledFor(rec.key, t.name) || cp.dropped[dropKey{t.name, rec.key, u.Index}] != nil {
					continue
				}
				base := cp.baselineChannel(t.name)
				p := resolveChannelValue(cprop.Value, base, origin, false)
				if p.target == "" {
					// W199 and an unmatched transition are ordinary
					// non-events and would be noise on every target; W200 is
					// reported because a suppressed graduation is a decision.
					if p.code == CodeChannelNoGraduate || p.code == CodeTransitionInert {
						cp.relWarn(t.name, p.code, rec.key, p.detail)
					}
					continue
				}
				matched++
				cp.proposeChannel(t.name, channelPick{
					channel:  p.target,
					provider: t.from,
					commit:   rec.key,
				})
			}

			if cprop.scoped && len(walked) > 0 && reached == 0 {
				cp.warn(CodeChannelScopeExcludedAll, "", rec.key,
					ccme.FooterPropagateChannelScope+" excluded every dependent this unit reached")
			}
			if cprop.Value.IsTransition() && reached > 0 && matched == 0 {
				cp.warn(CodeTransitionUnmatched, "", rec.key,
					"channel transition "+cprop.Value.String()+" matched no dependent it reached")
			}
		}
	}
}

// proposeChannel records a propagated channel, resolving conflicts by §9.3:
// the unit in the newest commit wins, then the last unit within it. Because
// the traversal visits units in exactly that order, the first proposal wins
// and any later one is the conflict.
func (cp *computation) proposeChannel(pkg string, pick channelPick) {
	// Keep one semantic winner per repository. Older proposals in that same
	// history cannot decide a cross-repository conflict, and retaining them
	// made validation compare every unit with every other unit.
	repository, _ := splitHistoryKey(pick.commit)
	frontier := cp.proposedAll[pkg]
	replaced := false
	for i, candidate := range frontier {
		candidateRepository, _ := splitHistoryKey(candidate.commit)
		if !strings.EqualFold(repository, candidateRepository) {
			continue
		}
		if newer, comparable := cp.commitPrecedence(pick.commit, candidate.commit); comparable && newer {
			frontier[i] = pick
		}
		replaced = true
		break
	}
	if !replaced {
		frontier = append(frontier, pick)
		if cp.stats != nil {
			cp.stats.ChannelFrontierEntries.Add(1)
		}
	}
	cp.proposedAll[pkg] = frontier
	prev, ok := cp.proposed[pkg]
	if !ok {
		cp.proposed[pkg] = pick
		return
	}
	if prev.channel != pick.channel {
		previousChannel := prev.channel
		newer, comparable := cp.commitPrecedence(pick.commit, prev.commit)
		if comparable {
			if newer {
				cp.proposed[pkg] = pick
				prev = pick
			}
			cp.relWarn(pkg, CodePropagatedChannelConflict, pick.commit,
				fmt.Sprintf("conflicting propagated channels %q and %q; the newer %q wins",
					previousChannel, pick.channel, prev.channel))
		}
	} else if newer, comparable := cp.commitPrecedence(pick.commit, prev.commit); comparable && newer {
		cp.proposed[pkg] = pick
	}
}

// originChannel resolves "inherit" per §9.3.
//
// In a catch-up run the originating packages are typically no longer in the
// plan, so "the channel of the origin's release" has to be defined without
// one. Every input is read from the unit and from tags at HEAD, so the result
// does not depend on which earlier run published the origin, and does not
// depend on any other unit.
func (cp *computation) originChannel(u *ccme.Unit, sources map[string]bool, rec *commitRec) string {
	names := sortedKeys(sources)
	if len(names) == 0 {
		return ccme.ChannelStable
	}
	value := func(name string) string {
		base := cp.baselineChannel(name)
		if !u.Directives.ChannelSet {
			return base
		}
		// A direct Channel directive on the unit does graduate its own
		// packages, so it is resolved with graduates=true.
		if p := resolveChannelValue(u.Directives.Channel, base, base, true); p.target != "" {
			return p.target
		}
		return base
	}
	first := value(names[0])
	for _, name := range names[1:] {
		if value(name) != first {
			cp.warn(CodePropagatedChannelConflict, "", rec.key,
				fmt.Sprintf("source packages disagree about the channel to inherit; using %q from %q",
					first, names[0]))
			break
		}
	}
	return first
}

// ---------------------------------------------------------------------------
// phase 2: channel resolution (§13.8)
// ---------------------------------------------------------------------------

// channelCandidate is one direct Channel directive applying to one package.
type channelCandidate struct {
	value  ccme.ChannelValue
	commit string
}

// resolveChannels determines channel(P) for *every* package in the workspace,
// whether or not it will be released.
//
// The candidate lists are built by pushing from units to the packages they
// resolve to, rather than by rescanning the union window once per package: the
// latter is O(P·U) and does that work for the great majority of packages that
// no Channel directive names at all.
func (cp *computation) resolveChannels() {
	// ---- pass 1: push from units, in §11.6 precedence order ----
	cands := make(map[string][]channelCandidate)
	for _, rec := range cp.commits { // newest commit first
		for i := len(rec.units) - 1; i >= 0; i-- { // last unit within it first
			u := rec.units[i]
			if u.IsCancel() || !u.Directives.ChannelSet {
				continue
			}
			// Map order is enough: every effect below is on the one package
			// it names, and cancelledFor only ever sets a flag.
			for name := range rec.scope[i] {
				if !cp.inWindow(name, rec.key) { // §13.4a
					continue
				}
				if cp.containedInBaseline(name, rec.key) {
					// The directive's work is recorded in the baseline tag it
					// produced: the package IS on the channel it asked for.
					// Re-considering it would re-warn "already on beta" (W199)
					// on every run until graduation — reporting the mechanism
					// working as an anomaly.
					continue
				}
				if cp.cancelledFor(rec.key, name) {
					continue
				}
				cands[name] = append(cands[name], channelCandidate{
					value:  u.Directives.Channel,
					commit: rec.key,
				})
			}
		}
	}

	// ---- pass 2: read, once per package ----
	tracing := cp.log.IsEnabled(logger.LevelTrace)
	for _, p := range cp.pkgs {
		base := cp.baselineChannel(p.Name)
		if direct, ok := cp.directChannelFor(p.Name, cands[p.Name], base); ok {
			cp.channel[p.Name] = direct
			if tracing {
				cp.log.Trace("plan: channel resolved", logger.Str("package", p.Name), logger.Str("channel", direct),
					logger.Str("origin", "directive"))
			}
			continue
		}
		// A direct directive beats every propagated one regardless of age;
		// only in its absence does a propagated channel apply.
		if pick, ok := cp.proposed[p.Name]; ok {
			cp.validateChannelPrecedence(p.Name)
			cp.channel[p.Name] = pick.channel
			cp.channelFrom[p.Name] = pick.provider
			if tracing {
				cp.log.Trace("plan: channel resolved", logger.Str("package", p.Name), logger.Str("channel", pick.channel),
					logger.Str("origin", "propagated from "+pick.provider))
			}
			continue
		}
		cp.channel[p.Name] = base
	}
}

// directChannelFor picks the winning direct Channel directive for one package.
//
// The whole candidate list is examined before a winner is returned, because
// W186 counts candidates that actually propose something — a transition that
// does not match, or a value equal to the package's current channel, is not a
// competitor at all and must not be counted.
func (cp *computation) directChannelFor(pkg string, cands []channelCandidate, base string) (string, bool) {
	if len(cands) == 0 { // the overwhelmingly common case
		return "", false
	}
	var proposals []channelPick
	var proposalChannels []string
	for _, c := range cands {
		// graduates=true: a direct directive is the deliberate, reviewable way
		// to end a train, and is the only non-transition form that may (§11.5).
		p := resolveChannelValue(c.value, base, base, true)
		if p.target == "" {
			// A direct directive that proposes nothing is worth reporting:
			// the author wrote it and it did not do what it looks like it
			// does. The propagated case is deliberately quieter — there the
			// same finding would repeat for every target reached.
			//
			// An unmatched transition is the exception on both axes. It is
			// not a failed directive but the mechanism working: a transition
			// is matched against the baseline precisely so that packages
			// which already moved are skipped, which is what makes the same
			// directive correct on the first run and the fifth.
			if p.code != "" && p.code != CodeTransitionUnmatched {
				cp.relWarn(pkg, p.code, c.commit, p.detail)
			}
			continue
		}
		pick := channelPick{channel: p.target, commit: c.commit}
		if len(proposalChannels) < 2 {
			proposalChannels = append(proposalChannels, p.target)
		}
		repository, _ := splitHistoryKey(c.commit)
		replaced := false
		for i, previous := range proposals {
			previousRepository, _ := splitHistoryKey(previous.commit)
			if !strings.EqualFold(repository, previousRepository) {
				continue
			}
			if newer, comparable := cp.commitPrecedence(pick.commit, previous.commit); comparable && newer {
				proposals[i] = pick
			}
			replaced = true
			break
		}
		if !replaced {
			proposals = append(proposals, pick)
		}
	}
	if len(proposals) == 0 {
		return "", false
	}
	winner := proposals[0]
	for _, candidate := range proposals[1:] {
		if newer, comparable := cp.commitPrecedence(candidate.commit, winner.commit); comparable && newer {
			winner = candidate
		}
	}
	if cp.channelFrontierConflict(proposals) {
		cp.err(CodeRepositoryPrecedence, pkg, "",
			"conflicting direct channel directives come from incomparable revisions"+cp.precedenceRemedy())
	}
	if len(proposalChannels) > 1 {
		cp.relWarn(pkg, CodeChannelConflict, winner.commit,
			fmt.Sprintf("conflicting channel directives %q and %q; the newer %q wins",
				proposalChannels[0], proposalChannels[1], winner.channel))
	}
	return winner.channel, true
}

func (cp *computation) validateChannelPrecedence(pkg string) {
	candidates := cp.proposedAll[pkg]
	if cp.channelFrontierConflict(candidates) {
		cp.err(CodeRepositoryPrecedence, pkg, "",
			"conflicting channel directives come from incomparable source revisions"+cp.precedenceRemedy())
	}
}

// channelFrontierConflict decides cross-repository precedence from the
// already-collapsed repository frontier in O(R). Different repositories are
// comparable only when a control revision's gitlink snapshot observes every
// source winner.
func (cp *computation) channelFrontierConflict(candidates []channelPick) bool {
	if len(candidates) < 2 {
		return false
	}
	channels := make(map[string]bool, len(candidates))
	for _, candidate := range candidates {
		channels[candidate.channel] = true
	}
	if len(channels) < 2 {
		return false
	}
	for _, candidate := range candidates {
		repository, _ := splitHistoryKey(candidate.commit)
		if strings.EqualFold(repository, cp.controlRepo) && cp.controlResolves(candidate.commit, candidates) {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------------------
// phase 3: the bump axis (§9.2, §9.3a)
// ---------------------------------------------------------------------------

func (cp *computation) propagateBumps() {
	tracing := cp.log.IsEnabled(logger.LevelTrace) // read once: the loop below is per target
	for _, rec := range cp.commits {
		for i, u := range rec.units {
			if u.IsCancel() || u.Bump == ccme.BumpNone {
				// The bump axis requires a bump: a unit whose type maps to
				// none propagates no bump at any depth. The channel axis does
				// not, which is what makes `release` usable for graduation.
				continue
			}
			prop := rec.propagations[i]
			if prop.inert() { // "^none", "+0" — already warned by the parser
				continue
			}
			sources := cp.sourcePackages(rec, i)
			if len(sources) == 0 { // entirely suppressed
				continue
			}

			// §9.3a, hoisted out of the target loop. The predicate reads the
			// target only in the membership test below; everything else is a
			// function of the source set alone, and re-deriving it per target
			// is the one place in §9.2 where a naive transcription is
			// quadratic in quantities that are both large.
			srcChan := make(map[string]bool, len(sources))
			anyStable := false
			for name := range sources {
				ch := cp.channel[name]
				srcChan[ch] = true
				if ch == ccme.ChannelStable {
					anyStable = true
				}
			}
			// §9.2 attributes to a dependent the sources of the unit within
			// the unit's depth of it, from(d) = {P in sources : dist(P, d)
			// <= depth}, which is §13.4a's reaching(u, D), and never the
			// package the traversal happened to arrive from: a unit written
			// over several packages would credit whichever one the queue
			// served first. Read off the walks, a consumer two edges from one
			// source and one from another is owed by the second alone, and a
			// source that reaches it through no path at all is never a cause
			// of its release.
			walked := cp.walk(sources, prop.Depth, prop.kinds)
			reaching := cp.reachingSources(sources, prop.Depth, prop.kinds)

			reached := 0
			for _, t := range walked {
				if !prop.allowsTarget(t.name) { // Propagate-Scope (§8.5)
					continue
				}
				reached++
				bump, isAdmitted := cp.admitBump(t.name, rec.key, reaching.of(t.name))
				if cp.dropped[dropKey{t.name, rec.key, u.Index}] != nil {
					// A wildcard can discard an incoming contribution even
					// behind the consumer's baseline. Its published train
					// aggregate remains; only the owed release is removed.
					bump.owed = nil
					isAdmitted = bump.isCarried
				}
				if !isAdmitted {
					continue
				}
				if len(bump.owed) > 0 && !(anyStable || srcChan[cp.channel[t.name]]) {
					// §9.3a: a bump is a claim that the dependent has
					// something new to pick up, and across a channel boundary
					// that claim is false: the dependent goes on resolving
					// the origin by its stable range exactly as before.
					cp.relWarn(t.name, CodeBumpSuppressed, rec.key,
						fmt.Sprintf("propagated bump from %s suppressed: %s releases on %q, which %s (on %q) cannot resolve",
							t.from, t.from, cp.channel[t.from], t.name, cp.channel[t.name]))
					if !bump.isCarried {
						continue
					}
					bump.owed = nil
				}
				rel := cp.rel[t.name]
				rel.PropagatedBump = ccme.MaxBump(rel.PropagatedBump, prop.Bump)
				if len(bump.owed) == 0 {
					// Carried by the target's train and owed by nobody: the
					// bump keeps counting toward the train's target (§11.4
					// recomputes it over the whole train), but a delivered
					// blast is not a reason this package releases again: out
					// of Sources it stays clear of DueTo, the catch-up scan
					// and the records, which would otherwise re-report it on
					// every later plan until graduation.
					continue
				}
				rel.NewWork = true
				// One contribution per OWED source package of the unit, not
				// per arrival: all of them forced this bump, and a catch-up
				// record reaches a provider that is not releasing only
				// through this attribution. The level is the target's, which
				// §9.2 measures from the source set as a whole. Owed rather
				// than every source within reach, because §9.2's prov[d] |=
				// owed is what makes DueTo and the records name the providers
				// this release actually picks a version up from: a source
				// whose version the target already carries did not put it
				// here, and one the target does not depend on within the
				// unit's depth never could.
				for _, src := range bump.owed {
					rel.Sources = append(rel.Sources, StaleSource{
						Provider:  src,
						Commit:    rawHistoryKey(rec.key),
						commitKey: rec.key,
						Level:     t.level,
						Bump:      prop.Bump,
					})
				}
				if tracing {
					cp.log.Trace("plan: bump propagated", logger.Str("package", t.name), logger.Str("from", strings.Join(bump.owed, ",")),
						logger.Int(propagationDepthLogField, t.level), logger.Str("bump", prop.Bump.String()),
						logger.Str("commit", rec.key))
				}
			}

			if prop.scoped && len(walked) > 0 && reached == 0 {
				cp.warn(CodeScopeExcludedAll, "", rec.key,
					ccme.FooterPropagateScope+" excluded every dependent this unit reached")
			}
		}
	}

	for _, rel := range cp.rel {
		rel.Sources, rel.DueTo = orderByProvider(rel.Sources)
	}
}

// orderByProvider is a stable sort of one release's contributions by
// provider, each provider's in the order they were made, together with the
// distinct providers in name order. Contributions arrive grouped by unit, not
// by provider, so they are counted per provider and placed after those of
// every provider sorting before them: O(Z + k log k) for Z contributions from
// k providers, where a comparison sort of the contributions is O(Z log Z).
func orderByProvider(sources []StaleSource) ([]StaleSource, []string) {
	if len(sources) == 0 {
		return sources, nil
	}
	if isSortedByProvider(sources) {
		return sources, distinctProviders(sources)
	}
	positions := make(map[string]int)
	for _, source := range sources {
		positions[source.Provider]++
	}
	providers := make([]string, 0, len(positions))
	for provider := range positions {
		providers = append(providers, provider)
	}
	sort.Strings(providers)
	start := 0
	for _, provider := range providers {
		count := positions[provider]
		positions[provider] = start
		start += count
	}
	ordered := make([]StaleSource, len(sources))
	for _, source := range sources {
		ordered[positions[source.Provider]] = source
		positions[source.Provider]++
	}
	return ordered, providers
}

func isSortedByProvider(sources []StaleSource) bool {
	for i := 1; i < len(sources); i++ {
		if sources[i].Provider < sources[i-1].Provider {
			return false
		}
	}
	return true
}

// distinctProviders lists the providers of contributions already ordered by
// provider.
func distinctProviders(sources []StaleSource) []string {
	providers := []string{sources[0].Provider}
	for _, source := range sources[1:] {
		if source.Provider != providers[len(providers)-1] {
			providers = append(providers, source.Provider)
		}
	}
	return providers
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func joinSorted(m map[string]bool) string { return strings.Join(sortedKeys(m), ",") }
