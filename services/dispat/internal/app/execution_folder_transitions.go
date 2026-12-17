// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

// What a check admits of the writes the run's trusted writers made in their
// own package folders: a publication command (§28.6), the restoration of a
// failed or skipped package's folder (§19.2a), and a sign or version frame read
// by another member of its version group. A changed path in such a folder
// is no change to what a consumer was built from when the consumer read the
// path as the first of those writers found it, and it is now as the last of
// them left it, with nothing written there between one writer and the next.
// A write by anybody else, before, between or after them, keeps the path.

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	folderTransitionLiteralPathMagic    = ":(top,literal)"
	folderTransitionPathsLogKey         = "paths"
	folderTransitionWritersLogKey       = "writers"
	folderTransitionWriterFormat        = "%s of %s"
	folderTransitionGroupKeySeparator   = ","
	folderTransitionGroupKeyIndexFormat = "%d"
	folderTransitionFilteredLogText     = "changed paths that the run's own writers of a package folder wrote " +
		"there are no change to what this package was built from"
	folderTransitionCompareErrorFormat = "comparing the folder %s with what the %s of %s did to it: %w"
	folderRestorationUncapturedLogText = "the restoration of the package's folder could not be captured, so " +
		"later checks read what it rewrote as changes"
	preparationFrameUncapturedLogText = "what the frame wrote in its package's folder could not be captured, so " +
		"the checks of its version group's other members read it as a change"
	folderTransitionFirstIndex = 0
	folderTransitionCountOfOne = 1
)

// FolderRestorationStarted tells the coordinator that rel's folder is about
// to be restored, so every capture taken meanwhile reads the folder as the
// restoration found it.
func (r *relevantInputs) FolderRestorationStarted(ctx context.Context, rel *plan.Release) {
	restoration, isResolved := r.resolveFolderRestoration(rel)
	if !isResolved {
		return
	}
	if err := r.coordinator.MarkFolderRestorationStarted(ctx, restoration); err != nil {
		r.app.log.Warn().Err(err).Str("package", rel.Pkg.Name).Msg(folderRestorationUncapturedLogText)
	}
}

// FolderRestorationEnded captures what the restoration left in rel's folder.
// A failed capture is a warning: the folder is restored, and without the
// capture a later check only reads the restoration as a change, which is the
// stricter answer.
func (r *relevantInputs) FolderRestorationEnded(ctx context.Context, rel *plan.Release) {
	restoration, isResolved := r.resolveFolderRestoration(rel)
	if !isResolved {
		return
	}
	if err := r.coordinator.CaptureFolderRestorationOutput(ctx, restoration); err != nil {
		r.app.log.Warn().Err(err).Str("package", rel.Pkg.Name).Msg(folderRestorationUncapturedLogText)
	}
}

// resolveFolderRestoration is rel's restoration as the coordinator tracks it,
// and false where the run has no coordinator or no owner for its folder.
func (r *relevantInputs) resolveFolderRestoration(rel *plan.Release) (execution.FolderRestoration, bool) {
	if r.coordinator == nil || rel == nil || rel.Pkg == nil {
		return execution.FolderRestoration{}, false
	}
	git, root := r.resolveOwner(rel)
	if git == nil {
		return execution.FolderRestoration{}, false
	}
	return execution.FolderRestoration{Package: rel.Pkg.Name, Repository: rel.Pkg.Repository,
		Folder: relativeRepositoryPath(root, rel.Pkg.Dir)}, true
}

// PreparationFrameStarted captures rel's repository as its sign or version
// frame finds it, while the frame holds its guard, where another releasing
// member of rel's version group reads rel's folder: nothing orders the frame
// before that member's build. Elsewhere every reader of the folder is ordered
// after the frame, and nothing is captured.
func (r *relevantInputs) PreparationFrameStarted(ctx context.Context, rel *plan.Release, stage string) {
	frame, isResolved := r.resolvePreparationFrame(rel, stage)
	if !isResolved {
		return
	}
	if err := r.coordinator.MarkPreparationFrameStarted(ctx, frame); err != nil {
		r.app.log.Warn().Err(err).Str("package", rel.Pkg.Name).Str("stage", stage).
			Msg(preparationFrameUncapturedLogText)
	}
}

// PreparationFrameEnded captures what rel's sign or version frame left. A
// failed capture is a warning: later checks only read the frame's writes as
// changes, which is the stricter answer.
func (r *relevantInputs) PreparationFrameEnded(ctx context.Context, rel *plan.Release, stage string) {
	frame, isResolved := r.resolvePreparationFrame(rel, stage)
	if !isResolved {
		return
	}
	if err := r.coordinator.CapturePreparationFrameOutput(ctx, frame); err != nil {
		r.app.log.Warn().Err(err).Str("package", rel.Pkg.Name).Str("stage", stage).
			Msg(preparationFrameUncapturedLogText)
	}
}

// resolvePreparationFrame is rel's frame as the coordinator tracks it, and
// false where no other releasing member of rel's version group publishes
// into rel's repository.
func (r *relevantInputs) resolvePreparationFrame(rel *plan.Release, stage string) (execution.PreparationFrame, bool) {
	if r.coordinator == nil || rel == nil || rel.Pkg == nil || !r.isReadByAGroupSibling(rel) {
		return execution.PreparationFrame{}, false
	}
	git, root := r.resolveOwner(rel)
	if git == nil {
		return execution.PreparationFrame{}, false
	}
	return execution.PreparationFrame{Package: rel.Pkg.Name, Repository: rel.Pkg.Repository,
		Folder: relativeRepositoryPath(root, rel.Pkg.Dir), Stage: stage}, true
}

// isReadByAGroupSibling reports whether another releasing member of rel's
// version group publishes into rel's repository, so its check reads rel's
// folder (see resolveRelevantPackages).
func (r *relevantInputs) isReadByAGroupSibling(rel *plan.Release) bool {
	group := rel.Pkg.VersionGroupIdentity()
	if group == compiledRelevantNoIdentity {
		return false
	}
	for name, other := range r.plan.Releases {
		if name == rel.Pkg.Name || other == nil || other.Pkg == nil || !other.IsReleasing() {
			continue
		}
		if other.Pkg.VersionGroupIdentity() == group && other.Pkg.Repository == rel.Pkg.Repository {
			return true
		}
	}
	return false
}

// folderTransitionChangeFilter is one check's changed paths, with the two
// captures they were found between.
type folderTransitionChangeFilter struct {
	Git      *gitx.LocalGitx
	Release  *plan.Release
	Baseline string
	Current  string
	Changed  []string
}

// folderTransitionGroup is the changed paths that lie in the folders of the
// same writers, with those writers' transitions in the order they ended.
type folderTransitionGroup struct {
	transitions []execution.FolderTransition
	paths       []string
}

// filterFolderTransitionChanges removes the changed paths that are exactly
// the writes of the run's own writers of the folders they lie in.
func (r *relevantInputs) filterFolderTransitionChanges(ctx context.Context,
	check folderTransitionChangeFilter) ([]string, error) {
	if len(check.Changed) == compiledRelevantNoPaths || r.coordinator == nil {
		return check.Changed, nil
	}
	transitions := r.coordinator.FolderTransitions(check.Release.Pkg.Repository)
	if len(transitions) == compiledRelevantNoPaths {
		return check.Changed, nil
	}
	admitted := make(map[string]bool, len(check.Changed))
	for _, group := range groupPathsByFolderTransitions(check.Changed, transitions) {
		owned, err := resolveTransitionOwnedPaths(ctx, check, group)
		if err != nil {
			return nil, err
		}
		if len(owned) == compiledRelevantNoPaths {
			continue
		}
		r.app.log.Debug().Str("package", check.Release.Pkg.Name).
			Strs(folderTransitionWritersLogKey, formatFolderWriters(group.transitions)).
			Strs(folderTransitionPathsLogKey, owned).Msg(folderTransitionFilteredLogText)
		for _, path := range owned {
			admitted[path] = true
		}
	}
	return slices.DeleteFunc(slices.Clone(check.Changed), func(changed string) bool {
		return admitted[changed]
	}), nil
}

// groupPathsByFolderTransitions groups the changed paths that lie in some
// writer's folder by the writers whose folders hold them, in the order the
// groups are first met.
func groupPathsByFolderTransitions(changed []string,
	transitions []execution.FolderTransition) []folderTransitionGroup {
	var groups []folderTransitionGroup
	indexByKey := make(map[string]int)
	for _, changedPath := range changed {
		var indexes []string
		var holding []execution.FolderTransition
		for index, transition := range transitions {
			if isUnderAnyFolder(changedPath, []string{transition.Folder}) {
				indexes = append(indexes, fmt.Sprintf(folderTransitionGroupKeyIndexFormat, index))
				holding = append(holding, transition)
			}
		}
		if len(holding) == compiledRelevantNoPaths {
			continue
		}
		key := strings.Join(indexes, folderTransitionGroupKeySeparator)
		position, isKnown := indexByKey[key]
		if !isKnown {
			position = len(groups)
			indexByKey[key] = position
			groups = append(groups, folderTransitionGroup{transitions: holding})
		}
		groups[position].paths = append(groups[position].paths, changedPath)
	}
	return groups
}

// folderTransitionDiffs is, for one group, what differs at its paths between
// the check's baseline and each transition's start (starts), between each
// transition's end and the next one's start (links), and between each
// transition's end and the check's current capture (ends).
type folderTransitionDiffs struct {
	starts []map[string]bool
	links  []map[string]bool
	ends   []map[string]bool
}

// resolveTransitionOwnedPaths is the paths of group that one run of
// consecutive transitions explains whole: the consumer read the path as the
// first of them found it, nothing changed it between one and the next, and it
// is now as the last of them left it.
func resolveTransitionOwnedPaths(ctx context.Context, check folderTransitionChangeFilter,
	group folderTransitionGroup) ([]string, error) {
	diffs, err := resolveFolderTransitionDiffs(ctx, check, group)
	if err != nil {
		return nil, err
	}
	owned := make([]string, compiledRelevantNoPaths, len(group.paths))
	for _, path := range group.paths {
		if diffs.isExplained(path) {
			owned = append(owned, path)
		}
	}
	return owned, nil
}

func resolveFolderTransitionDiffs(ctx context.Context, check folderTransitionChangeFilter,
	group folderTransitionGroup) (folderTransitionDiffs, error) {
	pathspecs := make([]string, compiledRelevantNoPaths, len(group.paths))
	for _, path := range group.paths {
		pathspecs = append(pathspecs, folderTransitionLiteralPathMagic+path)
	}
	count := len(group.transitions)
	diffs := folderTransitionDiffs{starts: make([]map[string]bool, count), ends: make([]map[string]bool, count),
		links: make([]map[string]bool, count-folderTransitionCountOfOne)}
	diff := func(transition execution.FolderTransition, from, to string) (map[string]bool, error) {
		changed, err := check.Git.ChangedPathsBetween(ctx, from, to, pathspecs)
		if err != nil {
			return nil, fmt.Errorf(folderTransitionCompareErrorFormat, transition.Folder, transition.Writer,
				transition.Package, err)
		}
		set := make(map[string]bool, len(changed))
		for _, path := range changed {
			set[path] = true
		}
		return set, nil
	}
	for index, transition := range group.transitions {
		var err error
		if diffs.starts[index], err = diff(transition, check.Baseline, transition.Before); err != nil {
			return folderTransitionDiffs{}, err
		}
		if diffs.ends[index], err = diff(transition, transition.After, check.Current); err != nil {
			return folderTransitionDiffs{}, err
		}
		if index == folderTransitionFirstIndex {
			continue
		}
		previous := group.transitions[index-folderTransitionCountOfOne]
		if diffs.links[index-folderTransitionCountOfOne], err = diff(transition, previous.After,
			transition.Before); err != nil {
			return folderTransitionDiffs{}, err
		}
	}
	return diffs, nil
}

// isExplained reports whether some run of consecutive transitions takes path
// from what the consumer read to what it is now.
func (d folderTransitionDiffs) isExplained(path string) bool {
	for first := range d.starts {
		if d.starts[first][path] {
			continue
		}
		for last := first; last < len(d.ends); last++ {
			if !d.ends[last][path] {
				return true
			}
			if last == len(d.links) || d.links[last][path] {
				break
			}
		}
	}
	return false
}

// formatFolderWriters names the writers of a group for the debug line.
func formatFolderWriters(transitions []execution.FolderTransition) []string {
	writers := make([]string, compiledRelevantNoPaths, len(transitions))
	for _, transition := range transitions {
		writers = append(writers, fmt.Sprintf(folderTransitionWriterFormat, transition.Writer, transition.Package))
	}
	return writers
}
