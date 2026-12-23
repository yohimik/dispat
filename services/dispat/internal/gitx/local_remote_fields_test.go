// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestALocalRemoteNamesItsRepositoryAsDir: the repository a path mailbox is
// read in is named `dir`, as every other line of the package names one.
func TestALocalRemoteNamesItsRepositoryAsDir(t *testing.T) {
	f := newLocalRemoteFixture(t)
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()
	_, err := git.ListRemoteHeads(t.Context(), f.bare, "refs/heads/dispat-*")
	require.NoError(t, err)
	lines := findLogLines(log.String(), localRemoteJudgedLocalMessage)
	require.Len(t, lines, 1, log.String())
	assert.Contains(t, lines[0], `"dir":"`)
	assert.NotContains(t, lines[0], `"repository":`)
}
