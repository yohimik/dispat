// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"strconv"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestATreeLeftToLsTreeNamesTheBoundAsABound: the line of a tree whose blobs
// weigh more than the shared reader reads names the bound it passed as the
// bound, not as the tree's weight.
func TestATreeLeftToLsTreeNamesTheBoundAsABound(t *testing.T) {
	git, _ := newTreeListingFixture(t)
	log := &localRemoteLog{}
	git.Log = zerolog.New(log).Level(zerolog.TraceLevel)
	git.RememberImmutableObjects()
	plumbing := NewPlumbing(git)
	large := plumbing.HashObject(t.Context(), strings.NewReader(strings.Repeat("x", treeListingSharedMaximumBlobBytes+1)))
	largeTree := plumbing.MakeTree(t.Context(), []TreeEntry{{Mode: TreeModeFile, Type: "blob", OID: large, Name: "large"}})
	require.NoError(t, plumbing.Err())
	_, isListed := git.listTreeOnSharedReader(t.Context(), largeTree)
	require.False(t, isListed)
	lines := findLogLines(log.String(), treeListingSharedFallbackMessage)
	require.Len(t, lines, 1, log.String())
	assert.Contains(t, lines[0], `"maxBlobBytes":`+strconv.Itoa(treeListingSharedMaximumBlobBytes))
}
