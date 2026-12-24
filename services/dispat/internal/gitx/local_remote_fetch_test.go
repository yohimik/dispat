// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fetchFixture is a bare repository holding the write fixture's commits under
// two branches, and an empty checkout that fetches them.
type fetchFixture struct {
	*writeFixture
	checkout string
}

func newFetchFixture(t *testing.T) *fetchFixture {
	t.Helper()
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-a": f.third, "refs/heads/dispat-b": f.second})
	checkout := filepath.Join(t.TempDir(), "checkout")
	out, err := exec.Command("git", "init", "-q", checkout).CombinedOutput()
	require.NoError(t, err, "git init: %s", out)
	return &fetchFixture{writeFixture: f, checkout: checkout}
}

// newFetchingGitx is a checkout handle as a mailbox keeps it: with a shared
// object reader, which the loose object writer requires.
func newFetchingGitx(dir string) (*LocalGitx, *localRemoteLog) {
	git, log := newLoggedGitx(dir)
	git.RememberImmutableObjects()
	return git, log
}

// TestLocalRemoteFetchLeavesWhatAFetchLeaves: a fetch of a repository named by
// its path sets the same transport refs, with every object they reach, as a
// fetch over file://, so a fetched commit resolves and its tree reads the
// same; a branch the repository lacks fails both; and the path starts no
// fetch or upload-pack.
func TestLocalRemoteFetchLeavesWhatAFetchLeaves(t *testing.T) {
	type answer struct {
		refs    map[string]string
		entries []TreeEntry
		absent  bool
	}
	answers := map[string]answer{}
	for _, strategy := range remoteStrategies {
		f := newFetchFixture(t)
		git, log := newFetchingGitx(f.checkout)
		remote := strategy.address(f.bare)
		ctx := t.Context()

		require.NoError(t, git.FetchRefs(ctx, remote, []string{"dispat-a", "dispat-b"}), strategy.name)
		runGit(t, f.root, "push", "-q", "-f", f.bare, f.first+":refs/heads/dispat-b")
		require.NoError(t, git.FetchRefs(ctx, remote, []string{"dispat-b"}), strategy.name)
		require.NoError(t, git.ResolveFetchedCommit(ctx, TransportRefPrefix+"dispat-a", f.third, 1))
		require.NoError(t, git.ResolveFetchedCommit(ctx, TransportRefPrefix+"dispat-b", f.first, 1))
		tree := strings.TrimSpace(runGit(t, f.checkout, "rev-parse", f.third+"^{tree}"))
		var entries []TreeEntry
		require.NoError(t, git.UseObjectReader(ctx, func(reader *ObjectReader) error {
			var err error
			entries, err = reader.ReadTreeEntries(tree)
			return err
		}))
		if strategy.isDirect {
			log.requireNoTransport(t)
		}
		absentErr := git.FetchRefs(ctx, remote, []string{"dispat-a", "dispat-absent"})
		runGit(t, f.checkout, "fsck", "--strict", "--no-dangling")
		answers[strategy.name] = answer{
			refs:    labelRefs(f.writeFixture, readRefMap(t, f.checkout, TransportRefPrefix)),
			entries: entries,
			absent:  absentErr != nil,
		}
		assert.NoFileExists(t, filepath.Join(f.checkout, ".git", "FETCH_HEAD"))
		assert.NoFileExists(t, filepath.Join(f.checkout, ".git", "objects", "info", "alternates"))
		git.CloseLocalRemotes()
		git.CloseObjectReader()
	}
	assert.True(t, answers["local"].absent, "a branch the repository lacks fails the fetch")
	assert.Equal(t, answers["transport"], answers["local"])
}

// readRefMap is every ref of a repository below prefix with its object.
func readRefMap(t *testing.T, dir, prefix string) map[string]string {
	t.Helper()
	refs := map[string]string{}
	for line := range strings.Lines(runGit(t, dir, "for-each-ref", "--format=%(refname) %(objectname)", prefix)) {
		ref, oid, _ := strings.Cut(strings.TrimSpace(line), " ")
		refs[ref] = oid
	}
	return refs
}

// TestLocalRemoteFetchRefusesACorruptObject: an object of the repository
// whose content does not hash to its name fails the fetch, as index-pack
// fails it, and no transport ref is set.
func TestLocalRemoteFetchRefusesACorruptObject(t *testing.T) {
	f := newFetchFixture(t)
	blob := strings.TrimSpace(runGit(t, f.root, "rev-parse", f.third+":payload/nested/file.txt"))
	other := writeLooseBlob(t, f.bare, "something else\n")
	looseFile := func(oid string) string { return filepath.Join(f.bare, "objects", oid[:2], oid[2:]) }
	content, err := os.ReadFile(looseFile(other))
	require.NoError(t, err)
	require.NoError(t, os.Chmod(looseFile(blob), 0o644))
	require.NoError(t, os.WriteFile(looseFile(blob), content, 0o644))
	git, log := newFetchingGitx(f.checkout)

	err = git.FetchRefs(t.Context(), f.bare, []string{"dispat-a"})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "does not hash to its name")
	log.requireNoTransport(t)
	assert.Empty(t, strings.TrimSpace(runGit(t, f.checkout, "for-each-ref", TransportRefPrefix)))
	git.CloseLocalRemotes()
	git.CloseObjectReader()
}

// TestLocalRemoteFetchGate: a checkout that checks fetched objects, or one
// whose store only git may write, is fetched into by git.
func TestLocalRemoteFetchGate(t *testing.T) {
	cases := map[string]func(t *testing.T, f *fetchFixture) *LocalGitx{
		"fsckObjects": func(t *testing.T, f *fetchFixture) *LocalGitx {
			runGit(t, f.checkout, "config", "fetch.fsckObjects", "true")
			git, _ := newFetchingGitx(f.checkout)
			return git
		},
		"unshared reader": func(t *testing.T, f *fetchFixture) *LocalGitx {
			git, _ := newLoggedGitx(f.checkout)
			return git
		},
		"reference-transaction hook": func(t *testing.T, f *fetchFixture) *LocalGitx {
			writeHook(t, filepath.Join(f.checkout, ".git"), "reference-transaction", "#!/bin/sh\ncat >/dev/null\nexit 0\n")
			git, _ := newFetchingGitx(f.checkout)
			return git
		},
		"reference-transaction hook in hooksPath": func(t *testing.T, f *fetchFixture) *LocalGitx {
			folder := filepath.Join(t.TempDir(), "hooks")
			require.NoError(t, os.MkdirAll(folder, 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(folder, "reference-transaction"),
				[]byte("#!/bin/sh\ncat >/dev/null\nexit 0\n"), 0o755))
			runGit(t, f.checkout, "config", "core.hooksPath", folder)
			git, _ := newFetchingGitx(f.checkout)
			return git
		},
	}
	for name, open := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFetchFixture(t)
			git := open(t, f)
			log := &localRemoteLog{}
			git.Log = git.Log.Output(log)
			require.NoError(t, git.FetchRefs(t.Context(), f.bare, []string{"dispat-a"}))
			assert.Equal(t, 1, log.countVerb("fetch"), log.String())
			require.NoError(t, git.ResolveFetchedCommit(t.Context(), TransportRefPrefix+"dispat-a", f.third, 1))
			git.CloseLocalRemotes()
			git.CloseObjectReader()
		})
	}
}

// TestLocalRemoteFetchOfABranchThatMovedAfterItsListing: a branch the listing
// read at one commit and that is at another when its objects are copied is
// fetched at the commit the listing read, with every object it reaches, as a
// fetch whose advertisement came before the push. The listing's view is made
// here by a parse of packed-refs that still holds the old value.
func TestLocalRemoteFetchOfABranchThatMovedAfterItsListing(t *testing.T) {
	f := newFetchFixture(t)
	runGit(t, f.bare, "pack-refs", "--all", "--prune")
	git, log := newFetchingGitx(f.checkout)
	defer git.CloseObjectReader()
	defer git.CloseLocalRemotes()
	local := localRemoteOf(t, git, f.bare)
	_, err := local.refFiles.readPackedRefs()
	require.NoError(t, err)
	local.refFiles.mu.Lock()
	local.refFiles.packed.refs["refs/heads/dispat-a"] = f.second
	local.refFiles.packed.parsedAt = time.Now().Add(time.Hour)
	local.refFiles.mu.Unlock()

	require.NoError(t, git.FetchRefs(t.Context(), f.bare, []string{"dispat-a"}))
	log.requireNoTransport(t)
	assert.Equal(t, f.second, readRefMap(t, f.checkout, TransportRefPrefix)[TransportRefPrefix+"dispat-a"])
	runGit(t, f.checkout, "fsck", "--strict", "--no-dangling")
}
