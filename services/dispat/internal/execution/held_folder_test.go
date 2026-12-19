// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

// TestResolveHeldFoldersLeavesNestedPackageFoldersOut: a package holds its
// folder less the nearest package folders nested in it, at any depth and for
// the root package too; packages sharing a folder hold it together, and a
// folder whose name only begins with another's is not nested in it.
func TestResolveHeldFoldersLeavesNestedPackageFoldersOut(t *testing.T) {
	held := ResolveHeldFolders(map[string]string{
		"root": ".", "outer": "libs/outer", "inner": "libs/outer/inner", "deepest": "libs/outer/inner/a/deepest",
		"twin": "libs/outer/inner", "sibling": "libs/outer-two", "lone": "tools/lone",
	})

	assert.Equal(t, map[string]HeldFolder{
		"root":    {Folder: ".", Nested: []string{"libs/outer", "libs/outer-two", "tools/lone"}},
		"outer":   {Folder: "libs/outer", Nested: []string{"libs/outer/inner"}},
		"inner":   {Folder: "libs/outer/inner", Nested: []string{"libs/outer/inner/a/deepest"}},
		"twin":    {Folder: "libs/outer/inner", Nested: []string{"libs/outer/inner/a/deepest"}},
		"deepest": {Folder: "libs/outer/inner/a/deepest"},
		"sibling": {Folder: "libs/outer-two"},
		"lone":    {Folder: "tools/lone"},
	}, held)
	for _, tc := range []struct {
		name   string
		path   string
		holder string
	}{
		{name: "a root file", path: "pnpm-lock.yaml", holder: "root"},
		{name: "the outer manifest", path: "libs/outer/package.json", holder: "outer"},
		{name: "the inner manifest", path: "libs/outer/inner/package.json", holder: "inner"},
		{name: "a folder between two packages", path: "libs/outer/inner/a/notes.md", holder: "inner"},
		{name: "three levels deep", path: "libs/outer/inner/a/deepest/package.json", holder: "deepest"},
		{name: "a sibling sharing a prefix", path: "libs/outer-two/package.json", holder: "sibling"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var holders []string
			for _, name := range []string{"root", "outer", "inner", "deepest", "sibling", "lone"} {
				if held[name].IsHolding(tc.path) {
					holders = append(holders, name)
				}
			}
			assert.Equal(t, []string{tc.holder}, holders, "exactly one package holds a path")
		})
	}
}

// TestRunningKeepsLeaveNestedPackageFoldersToTheWorkingTree: the keep of a
// running command's folder excepts the package folders nested in it, so a
// capture reads them as they are.
func TestRunningKeepsLeaveNestedPackageFoldersToTheWorkingTree(t *testing.T) {
	var writes folderWrites
	writes.startWindow(PublicationWindow{Package: "outer", Repository: "owner", Folder: ".",
		Nested: []string{"libs/inner"}, Checked: "outer-checked"})
	writes.startWindow(PublicationWindow{Package: "inner", Repository: "owner", Folder: "libs/inner",
		Checked: "inner-checked"})

	assert.Equal(t, []gitx.TreeKeep{
		{Tree: "inner-checked", Paths: []string{"libs/inner"}},
		{Tree: "outer-checked", Paths: []string{"."}, Except: []string{"libs/inner"}},
	}, writes.resolveRunningKeeps("owner", folderWriteNoExceptedPackage))
	assert.False(t, PublicationWindow{Folder: ".", Nested: []string{"libs/inner"}}.IsHolding("libs/inner/package.json"))
}
