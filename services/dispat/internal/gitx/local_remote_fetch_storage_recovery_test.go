// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLocalFetchLeavesTheDestinationIntactWhenRefFilesAreUnreadable(t *testing.T) {
	f := newFetchFixture(t)
	git, log := newFetchingGitx(f.checkout)
	t.Cleanup(git.CloseObjectReader)
	t.Cleanup(git.CloseLocalRemotes)
	ctx := t.Context()
	const a, b = "dispat-a", "dispat-b"
	require.NoError(t, git.FetchRefs(ctx, f.bare, []string{a}))
	before := map[string]string{TransportRefPrefix + a: f.third}
	require.Equal(t, before, readRefMap(t, f.checkout, TransportRefPrefix))

	for _, test := range []struct {
		name, repo, refDir string
	}{
		{name: "source packed refs cannot be listed", repo: f.bare, refDir: f.bare},
		{name: "destination packed refs cannot be read", repo: f.checkout, refDir: filepath.Join(f.checkout, ".git")},
	} {
		t.Run(test.name, func(t *testing.T) {
			runGit(t, test.repo, "pack-refs", "--all", "--prune")
			packed := filepath.Join(test.refDir, refFilesPackedFileName)
			saved := packed + ".saved"
			require.NoError(t, os.Rename(packed, saved))
			require.NoError(t, os.Mkdir(packed, 0o700))
			t.Cleanup(func() {
				require.NoError(t, os.Remove(packed))
				require.NoError(t, os.Rename(saved, packed))
			})
			log.Reset()
			err := git.FetchRefs(ctx, f.bare, []string{a, b})
			require.Error(t, err)
			require.Contains(t, log.String(), localRemoteFallbackMessage)
			require.Equal(t, 1, log.countVerb("fetch"), "a failed direct read hands off exactly once")
		})
		require.Equal(t, before, readRefMap(t, f.checkout, TransportRefPrefix))
	}

	require.NoError(t, git.FetchRefs(ctx, f.bare, []string{a, b}))
	require.Equal(t, map[string]string{TransportRefPrefix + a: f.third, TransportRefPrefix + b: f.second},
		readRefMap(t, f.checkout, TransportRefPrefix))
	runGit(t, f.checkout, "fsck", "--strict", "--no-dangling")
}

func TestLocalFetchUsesGitForAnAlreadyShallowDestination(t *testing.T) {
	f := newFetchFixture(t)
	const shallowRef = "refs/heads/local-shallow"
	runGit(t, f.checkout, "fetch", "--depth=1", f.bare, "refs/heads/dispat-a:"+shallowRef)
	require.Equal(t, "true\n", runGit(t, f.checkout, "rev-parse", "--is-shallow-repository"))
	git, log := newFetchingGitx(f.checkout)
	t.Cleanup(git.CloseObjectReader)
	t.Cleanup(git.CloseLocalRemotes)

	require.NoError(t, git.FetchRefs(t.Context(), f.bare, []string{"dispat-b"}))
	require.Contains(t, log.String(), localRemoteCheckoutShallowReason)
	require.Equal(t, 1, log.countVerb("fetch"))
	require.Equal(t, f.third+"\n", runGit(t, f.checkout, "rev-parse", shallowRef))
	require.Equal(t, f.second+"\n", runGit(t, f.checkout, "rev-parse", TransportRefPrefix+"dispat-b"))
	runGit(t, f.checkout, "fsck", "--strict", "--no-dangling")
}

func TestLocalRefListingFallsBackForPeeledPatterns(t *testing.T) {
	f := newWriteFixture(t)
	const branch = "release"
	ref := "refs/heads/" + branch
	f.seed(t, map[string]string{ref: f.first})
	git, log := newLoggedGitx(f.root)
	t.Cleanup(git.CloseLocalRemotes)
	ctx := t.Context()
	localRemoteOf(t, git, f.bare)
	heads, err := git.ListRemoteHeads(ctx, f.bare, ref+localRemotePeeledSuffix)
	require.NoError(t, err)
	require.Empty(t, heads, "a branch pointing to a commit has no peeled row")
	require.Contains(t, log.String(), localRemotePeeledPatternReason)
	heads, err = git.ListRemoteHeads(ctx, f.bare, ref)
	require.NoError(t, err)
	require.Equal(t, []RemoteHead{{Name: branch, OID: f.first}}, heads)
}

func TestLocalRemoteOperationsRereadDamagedRepositorySettings(t *testing.T) {
	f := newFetchFixture(t)
	git, log := newFetchingGitx(f.checkout)
	t.Cleanup(git.CloseObjectReader)
	t.Cleanup(git.CloseLocalRemotes)
	ctx := t.Context()
	const branch = "dispat-b"
	require.NoError(t, git.FetchRefs(ctx, f.bare, []string{branch}))
	before := f.refs(t)
	local := localRemoteOf(t, git, f.bare)
	configuration := filepath.Join(f.checkout, ".git", "config")
	data, err := os.ReadFile(configuration)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, os.WriteFile(configuration, data, 0o644)) })
	require.NoError(t, os.WriteFile(configuration, []byte("[incomplete-section"), 0o644))

	err = git.FetchRefs(ctx, f.bare, []string{"dispat-a"})
	require.Error(t, err)
	require.Equal(t, 1, log.countVerb("fetch"))
	err = git.PushAdvance(ctx, f.bare, f.third, branch, f.second)
	require.Error(t, err)
	require.Equal(t, 1, log.countVerb("push"))
	require.Equal(t, before, f.refs(t))
	require.NoError(t, os.WriteFile(configuration, data, 0o644))

	ctxCanceled, cancel := context.WithCancel(ctx)
	cancel()
	heads, err := local.listHeadsFromFiles(ctxCanceled, "refs/heads/dispat-*")
	require.ErrorIs(t, err, errRefFilesLeftToGit)
	require.Empty(t, heads)
	heads, err = local.listHeadsFromFiles(ctx, "refs/heads/dispat-*")
	require.NoError(t, err)
	require.Equal(t, []RemoteHead{{Name: "dispat-a", OID: f.third}, {Name: branch, OID: f.second}}, heads)
	require.NoError(t, git.FetchRefs(ctx, f.bare, []string{"dispat-a"}))
	require.Equal(t, map[string]string{TransportRefPrefix + "dispat-a": f.third, TransportRefPrefix + branch: f.second},
		readRefMap(t, f.checkout, TransportRefPrefix))
}
