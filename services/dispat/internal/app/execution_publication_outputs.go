// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"fmt"
	"slices"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

const (
	publicationOutputLiteralPathMagic = ":(top,literal)"
	publicationOutputPathsLogKey      = "paths"
	publicationOutputPublisherLogKey  = "publication"
	publicationOutputFilteredLogText  = "changed paths a publication command wrote in its own folder are its " +
		"output, not a change to what this package was built from"
	publicationOutputUncapturedLogText = "what the publication command left in its folder could not be captured, " +
		"so later checks read its writes there as changes"
	publicationOutputCompareErrorFormat = "comparing the folder %s with what the publication command of %s left: %w"
)

// PublicationCommandStarted tells the coordinator that rel's publication
// command starts here, with the folder it may write and the capture its check
// accepted right before it, so every capture taken meanwhile reads that folder
// as that check did. A package whose check captured nothing tells nothing.
func (r *relevantInputs) PublicationCommandStarted(rel *plan.Release) {
	command, isChecked := r.resolvePublicationCommand(rel)
	if !isChecked {
		return
	}
	r.coordinator.MarkPublicationCommandStarted(command)
}

// PublicationCommandEnded captures what rel's publication command left in
// its folder. A failed capture is a warning, not a failure of the package:
// the command has run, and without the capture a later check only reads the
// command's own writes as changes, which is the stricter answer.
func (r *relevantInputs) PublicationCommandEnded(ctx context.Context, rel *plan.Release) {
	command, isChecked := r.resolvePublicationCommand(rel)
	if !isChecked {
		return
	}
	if err := r.coordinator.CapturePublicationCommandOutput(ctx, command); err != nil {
		r.app.log.Warn().Err(err).Str("package", rel.Pkg.Name).Msg(publicationOutputUncapturedLogText)
	}
}

// resolvePublicationCommand is rel's publication command as the coordinator
// tracks it, and false where its check accepted no capture.
func (r *relevantInputs) resolvePublicationCommand(rel *plan.Release) (execution.PublicationCommand, bool) {
	if r.coordinator == nil || rel == nil || rel.Pkg == nil {
		return execution.PublicationCommand{}, false
	}
	git, root := r.resolveOwner(rel)
	if git == nil {
		return execution.PublicationCommand{}, false
	}
	r.mu.Lock()
	checked, isChecked := r.checked[rel.Pkg.Name]
	r.mu.Unlock()
	if !isChecked {
		return execution.PublicationCommand{}, false
	}
	return execution.PublicationCommand{Package: rel.Pkg.Name, Repository: rel.Pkg.Repository,
		Folder: relativeRepositoryPath(root, rel.Pkg.Dir), Checked: checked}, true
}

// publicationOutputChangeFilter is one check's changed paths, with the two
// captures they were found between.
type publicationOutputChangeFilter struct {
	Git      *gitx.LocalGitx
	Release  *plan.Release
	Baseline string
	Current  string
	Changed  []string
}

// filterPublicationOutputChanges removes the changed paths that are exactly a
// publication command's own writes in its own folder (§28.6): the path is
// under that folder, the build read it as the command's check accepted it,
// and it is now as the command left it. A write by anybody else after the
// command, or a build that read the folder in any other state, keeps the path.
func (r *relevantInputs) filterPublicationOutputChanges(ctx context.Context,
	check publicationOutputChangeFilter) ([]string, error) {
	if len(check.Changed) == compiledRelevantNoPaths || r.coordinator == nil {
		return check.Changed, nil
	}
	remaining := check.Changed
	for _, output := range r.coordinator.PublicationOutputs(check.Release.Pkg.Repository) {
		candidates := collectPathsUnderFolder(remaining, output.Folder)
		if len(candidates) == compiledRelevantNoPaths {
			continue
		}
		owned, err := resolveCommandOwnedPaths(ctx, check, output, candidates)
		if err != nil {
			return nil, err
		}
		if len(owned) == compiledRelevantNoPaths {
			continue
		}
		r.app.log.Debug().Str("package", check.Release.Pkg.Name).
			Str(publicationOutputPublisherLogKey, output.Package).
			Strs(publicationOutputPathsLogKey, owned).Msg(publicationOutputFilteredLogText)
		remaining = slices.DeleteFunc(slices.Clone(remaining), func(changed string) bool {
			return slices.Contains(owned, changed)
		})
	}
	return remaining, nil
}

// resolveCommandOwnedPaths is the candidates that differ neither between the
// check's baseline and output.Checked nor between its current capture and
// output.Post.
func resolveCommandOwnedPaths(ctx context.Context, check publicationOutputChangeFilter,
	output execution.PublicationOutput, candidates []string) ([]string, error) {
	pathspecs := make([]string, compiledRelevantNoPaths, len(candidates))
	for _, candidate := range candidates {
		pathspecs = append(pathspecs, publicationOutputLiteralPathMagic+candidate)
	}
	readOtherwise, err := check.Git.ChangedPathsBetween(ctx, check.Baseline, output.Checked, pathspecs)
	if err != nil {
		return nil, fmt.Errorf(publicationOutputCompareErrorFormat, output.Folder, output.Package, err)
	}
	writtenSince, err := check.Git.ChangedPathsBetween(ctx, check.Current, output.Post, pathspecs)
	if err != nil {
		return nil, fmt.Errorf(publicationOutputCompareErrorFormat, output.Folder, output.Package, err)
	}
	owned := make([]string, compiledRelevantNoPaths, len(candidates))
	for _, candidate := range candidates {
		if !slices.Contains(readOtherwise, candidate) && !slices.Contains(writtenSince, candidate) {
			owned = append(owned, candidate)
		}
	}
	return owned, nil
}

// collectPathsUnderFolder is the paths of changed that lie in folder.
func collectPathsUnderFolder(changed []string, folder string) []string {
	under := make([]string, compiledRelevantNoPaths, len(changed))
	for _, changedPath := range changed {
		if isUnderAnyFolder(changedPath, []string{folder}) {
			under = append(under, changedPath)
		}
	}
	return under
}
