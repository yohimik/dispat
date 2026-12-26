// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Local publication and output routing for computation stages. Release
// effects and native records remain on the orchestrator.

import (
	"context"
	"path"

	"github.com/yohimik/dispat/services/dispat/internal/release"
)

// publishHere runs the publish frame in this process, as a release with no
// worker link runs it.
//
// It takes no node slot, deliberately. The publication already holds the
// package's run-wide publish budget and its owner's publication lane, and
// adding a third bound would change what a repository's `execution.concurrency`
// means for the one stage that is serialized anyway.
func (c *Coordinator) publishHere(ctx context.Context, here release.LocalFrame) (release.StageOutcome, error) {
	what, err := here(ctx)
	if err != nil {
		// The executor's own sentence, unchanged: a publication that failed on
		// this machine fails its package exactly as it did before any of this
		// existed, hook, revalidation, revert and onFail included.
		return release.StageOutcome{LocalFailure: what}, err
	}
	return release.StageOutcome{}, nil
}

// resolveAnchoredPath is where one package's folder sits in the checkout a node
// materializes: its repository's place under the run's anchor, and the
// package's place inside that repository.
func resolveAnchoredPath(sources []Source, repository, dir string) string {
	for _, source := range sources {
		if source.Name == repository {
			return path.Join(source.Path, dir)
		}
	}
	return dir
}
