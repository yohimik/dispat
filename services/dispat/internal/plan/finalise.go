// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package plan

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/kit/pkg/logger"
)

// ---------------------------------------------------------------------------
// §13.9 versions, §13.10 emit
// ---------------------------------------------------------------------------

func (cp *computation) finalise() {
	// Members of a shared-versioning space version as one group; their
	// per-package version computation is deferred to the group's.
	groups := cp.fixedGroups()
	shared := make(map[string]bool)
	for _, members := range groups {
		for _, m := range members {
			shared[m] = true
		}
	}

	for _, name := range cp.order {
		rel := cp.rel[name]
		if rel == nil {
			continue
		}
		rel.Bump = ccme.MaxBump(rel.OwnBump, rel.PropagatedBump)
		// A hold suspends a release a none package was never going to make;
		// leaving Held false keeps it out of the held counts and W154, so the
		// one exclusion the graph reports for it is its versioning.
		rel.Held = cp.held[name] && rel.IsReleasable()
		// §13.10: the plan marks its corrected and suppressed entries. Both
		// maps are keyed by unit, and rel.Units holds pointers into the same
		// parsed messages, so the marks travel with the units to every
		// consumer of the release.
		rel.Corrects = cp.corrects[name]
		rel.SuppressedNotes = cp.noteDrops[name]
		rel.Channel = cp.channel[name]
		if rel.Channel == "" {
			rel.Channel = rel.BaselineChannel
		}
		rel.ChannelFrom = cp.channelFrom[name]

		if shared[name] {
			continue // versioned by its group below
		}
		cp.versionOne(name, rel)
	}

	groupNames := make([]string, 0, len(groups))
	for gn := range groups {
		groupNames = append(groupNames, gn)
	}
	sort.Strings(groupNames)
	for _, gn := range groupNames {
		cp.applyFixedGroup(gn, groups[gn])
	}
	// After every version, fixed rides included: whether a release has an
	// entry to attribute is decided by then.
	cp.collectReleaseAuthors()
	cp.shareUnitMarks()

	// Provider version movements, resolved after every version is final. The
	// topological order already guarantees a provider's Next is computed
	// before its consumers are visited, but a second pass keeps the guarantee
	// independent of the loop above ever changing shape.
	for _, name := range cp.order {
		if rel := cp.rel[name]; rel != nil {
			rel.Updates = cp.providerUpdates(rel, name)
		}
	}
	// A picked-up version whose wait would close a cycle with the
	// publication order is left to the consumer's next release (§19.3).
	cp.deferredPickups = cp.resolveDeferredPickups()
	cp.reportDeferredPickups()
	for _, name := range cp.order {
		rel := cp.rel[name]
		if rel == nil {
			continue
		}
		rel.Updates = slices.DeleteFunc(rel.Updates, func(update ProviderUpdate) bool {
			return slices.Contains(cp.deferredPickups[name], update.Name)
		})
		rel.owedBoundaries = cp.collectOwedBoundaries(rel)
	}

	cp.reportCatchUp()
	cp.reportChannelOnly()
}

// shareUnitMarks hands every release the attribution and the commit of the
// units releases hold, beside the other two unit-keyed marks. The maps are
// shared rather than copied per package for the same reason the units
// themselves are: they are read-only from here on, and a unit reaching two
// packages is by the same people in both. They hold only the units some
// release names, in Units, Corrects or SuppressedNotes, which are the only
// keys anything reads them by: the computation's own maps hold every unit of
// the union, and handing those over would keep every parsed message of the
// history alive for as long as the plan.
func (cp *computation) shareUnitMarks() {
	authors := make(map[*ccme.Unit][]Author)
	commits := make(map[*ccme.Unit]string)
	keep := func(u *ccme.Unit) {
		if _, kept := commits[u]; kept {
			return
		}
		commits[u] = cp.unitCommits[u]
		if a, ok := cp.unitAuthors[u]; ok {
			authors[u] = a
		}
	}
	for _, name := range cp.order {
		rel := cp.rel[name]
		if rel == nil {
			continue
		}
		for _, u := range rel.Units {
			keep(u)
		}
		for u := range rel.Corrects {
			keep(u)
		}
		for u := range rel.SuppressedNotes {
			keep(u)
		}
	}
	for _, name := range cp.order {
		if rel := cp.rel[name]; rel != nil {
			rel.UnitAuthors, rel.UnitCommits = authors, commits
		}
	}
}

// newerCommit reports whether commit a is newer than commit b in the examined
// history ("" counts as infinitely old).
func (cp *computation) newerCommit(a, b string) bool {
	if b == "" {
		return a != ""
	}
	ra, oka := cp.byKey[a]
	rb, okb := cp.byKey[b]
	if !oka || !okb {
		return oka
	}
	return ra.rank < rb.rank // newest first: lower rank is newer
}

// logReleases traces what each package resolved to, once the plan is final.
//
// These are the intermediates a wrong plan is diagnosed from and the emitted
// plan does not otherwise carry: which tag became the baseline, how large the
// window was, and what the bump was. Trace rather than debug because it is one
// line per package of the workspace, releasing or not, and the packages that
// did *not* release are half of what a reader is usually checking.
func (cp *computation) logReleases() {
	if cp.log.IsEnabled(logger.LevelTrace) {
		for _, name := range cp.order {
			rel := cp.rel[name]
			if rel == nil {
				continue
			}
			fields := []logger.Field{
				logger.Str("package", name),
				logger.Str("baseline", rel.Baseline.String()),
				logger.Bool("hasBaseline", rel.HasBaseline),
				// The whole pending window since the stable baseline — on a train
				// it spans commits earlier prereleases already shipped, so it is
				// not "commits this release adds"; the name says so.
				logger.Int("windowSinceStable", cp.windowSize(name)),
				logger.Str("bump", rel.Bump.String()),
				logger.Str("channel", rel.Channel),
				logger.Str("next", rel.Next.String()),
				logger.Bool("releasing", rel.IsReleasing()),
			}
			if len(rel.DueTo) > 0 {
				fields = append(fields, logger.Strs("dueTo", rel.DueTo))
			}
			cp.log.Trace("plan: package resolved", fields...)
		}
	}
}

// reportCatchUp emits W193: a release whose entire cause is propagation from
// packages that are not themselves in this run's plan.
//
// The diagnostic MUST carry the origin's *published* version, so that a
// reviewer can see at a glance that the plan is discharging an earlier run's
// unfinished work rather than releasing something new (§13.10).
func (cp *computation) reportCatchUp() {
	inPlan := make(map[string]bool)
	for _, name := range cp.order {
		if rel := cp.rel[name]; rel != nil && rel.IsReleasing() {
			inPlan[name] = true
		}
	}

	for _, name := range cp.order {
		rel := cp.rel[name]
		// freshOwnBump, not OwnBump: own work the train already shipped keeps
		// deciding the target, but it does not explain why the package is
		// releasing again — a package whose only fresh cause is propagation
		// from an already-published provider is a catch-up whatever its train
		// history says.
		if rel == nil || !rel.IsReleasing() || rel.IsFreshOwnBump() {
			continue
		}
		if len(rel.Sources) == 0 {
			continue
		}
		// A releasing dependency explains the package's presence in the plan,
		// so it is an ordinary propagated release rather than a catch-up.
		explained := false
		for _, s := range rel.Sources {
			if inPlan[s.Provider] {
				explained = true
				break
			}
		}
		if explained {
			continue
		}
		rel.CatchUp = true

		origins := make([]string, 0, len(rel.DueTo))
		for _, provider := range rel.DueTo {
			published := "untagged"
			if pr := cp.rel[provider]; pr != nil && pr.HasBaseline {
				published = pr.Baseline.String()
			}
			origins = append(origins, provider+"@"+published)
		}
		cp.pkgWarn(rel, CodeCatchUp, "",
			fmt.Sprintf("catch-up release at %s: discharging work already published by %s",
				rel.Next.String(), strings.Join(origins, ", ")))
	}
}

// reportChannelOnly emits W202 for a package in the plan solely because its
// channel changed. It exists for the same reason W193 does: such a package
// appears with no commits of its own and no bump, and is otherwise
// unexplainable to whoever reviews the plan.
func (cp *computation) reportChannelOnly() {
	for _, name := range cp.order {
		rel := cp.rel[name]
		if rel == nil || !rel.IsReleasing() {
			continue
		}
		// A pinned release is explained by its footer, not by its channel,
		// even when the pinned version happens to move it between lines; a
		// fixed-versioning ride is already explained by W234.
		//
		// Bump is deliberately train-wide here, unlike the catch-up scan's
		// freshOwnBump: a graduation publishes the train's whole window, so
		// any bump in it explains the release even when nothing is fresh.
		if rel.Bump != ccme.BumpNone || rel.Pinned || rel.FixedRide || !rel.IsChannelChanged() {
			continue
		}
		rel.ChannelOnly = true
		cp.pkgWarn(rel, CodeChannelOnly, "",
			fmt.Sprintf("channel-only release at %s: %s",
				rel.Next.String(), rel.ChannelTransition()))
	}
}

// reportHeld emits W154. The engine MUST compute the would-be version for
// every held package anyway and report it, so the value needed to lift the
// hold is available without hand computation (§13.6a). The bump is not lost:
// it is recomputed from the same tuples by whichever run lifts the hold.
func (cp *computation) reportHeld() {
	for _, name := range cp.order {
		rel := cp.rel[name]
		if rel == nil || !rel.Held || !rel.IsChanged() {
			continue
		}
		cp.pkgWarn(rel, CodeHeldVersion, "",
			fmt.Sprintf("held by Release-As: none; would release %s", rel.Next.String()))
	}
}

// reportDeferredPickups tells the user, once per pickup given up, that the
// consumer keeps the provider's version from before the run in this release
// and takes the new one at its next release (§19.3), where W197 reports it.
func (cp *computation) reportDeferredPickups() {
	for _, consumer := range cp.order {
		for _, provider := range cp.deferredPickups[consumer] {
			cp.log.Info("plan: provider's new version given up for this run to avoid a dev-dependency cycle; the package keeps its pre-run version and picks up the new one at its next release (W197)",
				logger.Str("package", consumer), logger.Str("provider", provider))
		}
	}
}
