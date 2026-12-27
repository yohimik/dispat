// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLocalObjectCopyDeclinesLargeFileBeforePublishingAndReopensReader(t *testing.T) {
	f := newCopyFixture(t)
	ctx := t.Context()
	parent := revParse(t, f.root, "HEAD")
	before := f.countObjects(t)
	for _, test := range []struct {
		name  string
		bytes int
	}{
		{name: "object exceeds the closure write budget", bytes: localObjectCopyMaximumBytes + 1},
		{name: "object exceeds the whole reader budget", bytes: localObjectCopyMaximumReadBytes + 1},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := NewPlumbing(f.source)
			blob := p.HashObject(ctx, strings.NewReader(strings.Repeat("x", test.bytes)))
			tree := p.MakeTree(ctx, []TreeEntry{{Mode: TreeModeFile, Type: "blob", OID: blob, Name: "payload"}})
			tip := p.CommitTree(ctx, tree, []string{parent}, test.name)
			require.NoError(t, p.Err())
			err := f.copier().copyClosures(ctx, []string{tip})
			require.ErrorIs(t, err, errLocalCopyOverCeiling)
			require.Equal(t, before, f.countObjects(t), "rejecting the closure must write neither its tree nor its commits")
		})
	}
	require.NoError(t, f.copier().copyClosures(ctx, []string{parent}))
	runGit(t, f.bare, "update-ref", "refs/heads/recovered", parent)
	runGit(t, f.bare, "fsck", "--strict", "--no-dangling")
}

func TestLocalObjectCopyUsesARealDiscoveredBoundaryWithNoInitialRefs(t *testing.T) {
	f := newCopyFixture(t)
	ctx := t.Context()
	const baseRef = "refs/heads/only-destination-base"
	tip, parent := revParse(t, f.root, "HEAD"), revParse(t, f.root, "HEAD^")
	require.NoError(t, f.copier().copyClosures(ctx, []string{parent}))
	runGit(t, f.bare, "update-ref", baseRef, parent)
	copy := f.copier()
	copy.stops = make(map[string]string)
	listings := 0
	copy.widenBoundary = func() map[string]string {
		listings++
		return readRefMap(t, f.bare, "refs/heads/")
	}
	collected, err := copy.collect(ctx, transportObjectFormatSHA1, []string{tip})
	require.NoError(t, err)
	require.Equal(t, 1, listings)
	require.Equal(t, map[string]string{baseRef: parent}, copy.stops)
	require.NotContains(t, collected, parent)
	require.Contains(t, collected, tip)
	require.NoError(t, copy.copyClosures(ctx, []string{tip}))
	runGit(t, f.bare, "update-ref", "refs/heads/tip", tip)
	require.Equal(t, fmt.Sprintf("%s %s\n", tip, parent), runGit(t, f.bare, "rev-list", "--parents", "--max-count=1", tip))
	runGit(t, f.bare, "fsck", "--strict", "--no-dangling")
}
