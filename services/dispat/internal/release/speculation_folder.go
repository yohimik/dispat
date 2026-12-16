// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package release

// Which package folders a speculative version frame may write.
//
// A consumer blocked after its version frame read a provider's planned
// version has that frame's edits taken back by the restore of its folder
// (isRevertedOnSkip). Two kinds of folder are never restored that way,
// because a restore there would reach another package's files: the
// repository root and a folder holding another package's folder. A folder
// that lies inside another package's folder is the third case: when that
// package publishes, the release commit stages its whole folder, and with it
// whatever a cancelled or blocked consumer inside it left behind. A consumer
// in any of the three keeps the wait for its provider's record, so nothing
// it wrote ever names a version that did not ship.
//
// The answer reads package folders alone, never the working tree or the
// commit policy, so every node of a distributed run derives the same task
// graph and the same digest from the same plan.

import (
	"path/filepath"

	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

// packageFolders indexes the folders of every package of a plan, releasing
// or not, for the three questions above.
type packageFolders struct {
	// owners counts, per cleaned folder, the packages that live in it.
	owners map[string]int
	// holders are the folders that strictly contain some package's folder.
	holders map[string]bool
}

func newPackageFolders(p *plan.Plan) packageFolders {
	folders := packageFolders{owners: make(map[string]int), holders: make(map[string]bool)}
	for _, rel := range p.Releases {
		if rel == nil || rel.Pkg == nil {
			continue
		}
		dir := filepath.Clean(rel.Pkg.Dir)
		folders.owners[dir]++
		for parent := filepath.Dir(dir); parent != dir; dir, parent = parent, filepath.Dir(parent) {
			folders.holders[parent] = true
		}
	}
	return folders
}

// IsShared reports whether a package's folder is one a skip cannot take back
// alone or a published neighbour's release commit can stage: its
// repository's root, a folder another package shares, holds or lies in.
func (f packageFolders) IsShared(rel *plan.Release) bool {
	dir := filepath.Clean(rel.Pkg.Dir)
	if rel.Pkg.RepoRoot != "" && dir == filepath.Clean(rel.Pkg.RepoRoot) {
		return true
	}
	if f.owners[dir] > folderOwnPackageCount || f.holders[dir] {
		return true
	}
	for parent := filepath.Dir(dir); parent != dir; dir, parent = parent, filepath.Dir(parent) {
		if f.owners[parent] > folderNoPackageCount {
			return true
		}
	}
	return false
}
