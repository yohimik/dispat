// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// The questions asked of a fleet link checkout before it is moved to its
// branch tip. Moving it is a checkout, and a checkout is only harmless when
// nothing in the old one exists nowhere else: no uncommitted change and no
// commit its remote lacks.

import (
	"context"
	"strings"
)

// UncommittedPaths lists the tracked paths whose content differs from HEAD,
// staged or not. Untracked files are left out because a checkout keeps them,
// and submodules are left out because the gitlinks of a checkout's own fleet
// links move whenever those links follow their branches, which is not work
// anybody wrote.
func (c *LocalGitx) UncommittedPaths(ctx context.Context) ([]string, error) {
	out, err := c.run(ctx, "status", "--porcelain=v1", "--untracked-files=no", "--ignore-submodules=all")
	if err != nil {
		return nil, err
	}
	var paths []string
	for _, line := range strings.Split(out, "\n") {
		const porcelainStatusColumns = 3
		if len(line) <= porcelainStatusColumns {
			continue
		}
		paths = append(paths, line[porcelainStatusColumns:])
	}
	return paths, nil
}

// FetchBranches updates every remote-tracking branch of remote, which is what
// lets IsHeadPublished answer from what the remote holds now. Tags are
// followed as a plain fetch follows them, because a link checkout's release
// tags are what a plan reads from it.
func (c *LocalGitx) FetchBranches(ctx context.Context, remote string) error {
	_, err := c.run(ctx, "fetch", "--quiet", "--", remote)
	return err
}

// IsHeadPublished reports whether HEAD is contained in a remote-tracking branch
// of remote: whether every commit of this checkout can be fetched again after
// HEAD moves elsewhere.
func (c *LocalGitx) IsHeadPublished(ctx context.Context, remote string) (bool, error) {
	out, err := c.run(ctx, "for-each-ref", "--count=1", "--contains", "HEAD", "--format=%(refname)",
		"refs/remotes/"+remote+"/")
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(out) != "", nil
}
