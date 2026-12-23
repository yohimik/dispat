// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fileListedPatterns are patterns with no `*`: a branch by its full name, by
// the end of its name, a folder of branches, and an absent one.
var fileListedPatterns = []string{
	"refs/heads/dispat-a", "dispat-a", "refs/heads/dispat-b", "refs/heads/other", "refs/heads/absent",
	"refs/heads/dangling", "refs/heads/" + strings.Repeat("a", 40),
}

// TestLocalRemoteListsALiteralPatternFromItsRefFiles: a listing whose pattern
// holds no `*` (a branch by its full name, by the end of its name, a folder of
// branches, an absent one) starts no git process, and answers as ls-remote
// does in each repository shape the listing edges cover: those whose refs are
// not plain files (a dangling symbolic ref, a reftable) are left to git.
func TestLocalRemoteListsALiteralPatternFromItsRefFiles(t *testing.T) {
	f := newLocalRemoteFixture(t)
	git, log := newLoggedGitx(f.root)
	for _, pattern := range fileListedPatterns {
		_, err := git.ListRemoteHeads(t.Context(), f.bare, pattern)
		require.NoError(t, err, pattern)
	}
	assert.Zero(t, log.countVerb("for-each-ref"), "no listing was left to git:\n%s", log.String())

	for _, scenario := range listingParityScenarios {
		t.Run(scenario.name, func(t *testing.T) {
			f := newLocalRemoteFixture(t)
			scenario.prepare(t, f)
			answers := map[string][]listingAnswer{}
			for _, strategy := range remoteStrategies {
				git, _ := newLoggedGitx(f.root)
				remote := strategy.address(f.bare)
				for _, pattern := range fileListedPatterns {
					heads, err := git.ListRemoteHeads(t.Context(), remote, pattern)
					answers[strategy.name] = append(answers[strategy.name], newListingAnswer(heads, err, remote))
				}
			}
			assert.Equal(t, answers["transport"], answers["local"])
		})
	}
}

// TestLocalRemoteFileListingNamesABranchWhoseObjectIsMissing: ls-remote
// lists a branch whose object the repository does not hold, and so does the
// listing read from the ref files, where for-each-ref would leave it out.
func TestLocalRemoteFileListingNamesABranchWhoseObjectIsMissing(t *testing.T) {
	f := newLocalRemoteFixture(t)
	missing := strings.Repeat("e", len(f.first))
	require.NoError(t, os.WriteFile(filepath.Join(f.bare, "refs", "heads", "missing"), []byte(missing+"\n"), 0o644))
	answers := map[string]listingAnswer{}
	for _, strategy := range remoteStrategies {
		git, _ := newLoggedGitx(f.root)
		remote := strategy.address(f.bare)
		heads, err := git.ListRemoteHeads(t.Context(), remote, "refs/heads/missing")
		answers[strategy.name] = newListingAnswer(heads, err, remote)
	}
	require.Equal(t, answers["transport"], answers["local"])
	assert.Equal(t, []RemoteHead{{Name: "missing", OID: missing}}, answers["local"].heads)
}

// TestLocalRemoteFileListingIsBounded: a pattern without a star that matches
// more branches than MaxRemoteHeads, through ls-remote's tail rule, is
// refused with ErrTransportLimit as the transport refuses it.
func TestLocalRemoteFileListingIsBounded(t *testing.T) {
	f := newLocalRemoteFixture(t)
	refs := make(map[string]string, MaxRemoteHeads+1)
	for i := 0; i <= MaxRemoteHeads; i++ {
		refs["refs/heads/many/"+strconv.Itoa(i)+"/refs/heads/tail"] = f.first
	}
	f.setRefs(t, refs)
	for _, strategy := range remoteStrategies {
		git, log := newLoggedGitx(f.root)
		_, err := git.ListRemoteHeads(t.Context(), strategy.address(f.bare), "refs/heads/tail")
		require.ErrorIs(t, err, ErrTransportLimit, strategy.name)
		if strategy.isDirect {
			assert.Zero(t, log.countVerb("for-each-ref"), "the bound applies to the file listing")
		}
	}
}
