// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
)

// TestFolderTransitionsExplainOnlyTheirOwnWrites: a changed path is the
// writers' own write when one run of consecutive transitions takes it from
// what the consumer read to what it is now, and a write before, between or
// after them keeps it a change.
func TestFolderTransitionsExplainOnlyTheirOwnWrites(t *testing.T) {
	const path = "packages/ui/package.json"
	changedAt := func(paths ...string) map[string]bool {
		set := map[string]bool{}
		for _, changed := range paths {
			set[changed] = true
		}
		return set
	}
	for _, tc := range []struct {
		name        string
		diffs       folderTransitionDiffs
		isExplained bool
	}{
		{name: "one writer took it from what was read to what it is",
			diffs:       folderTransitionDiffs{starts: []map[string]bool{changedAt()}, ends: []map[string]bool{changedAt()}},
			isExplained: true},
		{name: "the consumer read it otherwise than the writer found it",
			diffs: folderTransitionDiffs{starts: []map[string]bool{changedAt(path)}, ends: []map[string]bool{changedAt()}}},
		{name: "written again after the writer",
			diffs: folderTransitionDiffs{starts: []map[string]bool{changedAt()}, ends: []map[string]bool{changedAt(path)}}},
		{name: "a publication command, then the restoration",
			diffs: folderTransitionDiffs{starts: []map[string]bool{changedAt(), changedAt(path)},
				links: []map[string]bool{changedAt()}, ends: []map[string]bool{changedAt(path), changedAt()}},
			isExplained: true},
		{name: "written between the two writers",
			diffs: folderTransitionDiffs{starts: []map[string]bool{changedAt(), changedAt(path)},
				links: []map[string]bool{changedAt(path)}, ends: []map[string]bool{changedAt(path), changedAt()}}},
		{name: "the second writer alone",
			diffs: folderTransitionDiffs{starts: []map[string]bool{changedAt(path), changedAt()},
				links: []map[string]bool{changedAt(path)}, ends: []map[string]bool{changedAt(path), changedAt()}},
			isExplained: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.isExplained, tc.diffs.isExplained(path))
		})
	}
}

// TestFolderTransitionGroupsFollowTheFoldersHoldingAPath: changed paths are
// grouped by the writers whose folders hold them, in the order those writers
// ended, and a path no writer's folder holds is left out.
func TestFolderTransitionGroupsFollowTheFoldersHoldingAPath(t *testing.T) {
	transitions := []execution.FolderTransition{
		{Package: "ui", Folder: "packages/ui", Writer: execution.FolderWriterPublicationCommand},
		{Package: "site", Folder: "site", Writer: execution.FolderWriterRestoration},
		{Package: "ui", Folder: "packages/ui", Writer: execution.FolderWriterRestoration},
		{Package: "kit", Folder: "site/kit", Writer: execution.FolderWriterRestoration},
	}

	groups := groupPathsByFolderTransitions([]string{"packages/ui/package.json", "packages/core/a.txt",
		"site/kit/x.txt", "packages/ui/b.txt", "site/index.html", "packages/uikit/c.txt"}, transitions)

	require.Len(t, groups, 3)
	assert.Equal(t, []string{"packages/ui/package.json", "packages/ui/b.txt"}, groups[0].paths)
	assert.Equal(t, []execution.FolderTransition{transitions[0], transitions[2]}, groups[0].transitions)
	assert.Equal(t, []string{"site/kit/x.txt"}, groups[1].paths)
	assert.Equal(t, []execution.FolderTransition{transitions[1], transitions[3]}, groups[1].transitions)
	assert.Equal(t, []string{"site/index.html"}, groups[2].paths)
	assert.Equal(t, []execution.FolderTransition{transitions[1]}, groups[2].transitions)
	assert.Equal(t, []string{"restoration of site", "restoration of kit"}, formatFolderWriters(groups[1].transitions))
}
