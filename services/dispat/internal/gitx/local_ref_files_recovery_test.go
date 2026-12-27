// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRefFileReaderDiscardsPartialResultsAndRecoversAfterPackedRefsReplacement(t *testing.T) {
	root, git := initRepo(t)
	bare := addBareRemote(t, root)
	head, err := git.HeadSHA(t.Context())
	require.NoError(t, err)
	const packed = "refs/heads/packed"
	const loose = "refs/heads/loose"
	rootHeads := "refs/heads/"
	runGit(t, root, "push", "-q", "origin", "HEAD:"+packed)
	runGit(t, bare, "pack-refs", "--all", "--prune")
	runGit(t, root, "push", "-q", "origin", "HEAD:"+loose)
	packedFile := filepath.Join(bare, "packed-refs")
	good, err := os.ReadFile(packedFile)
	require.NoError(t, err)
	reader := newRefFileReader(bare)
	refs := []string{loose, packed}
	want := map[string]string{loose: head, packed: head}

	got, err := reader.readRefs(refs, false)
	require.NoError(t, err)
	require.Equal(t, want, got)
	replace := func(t *testing.T, data []byte) {
		t.Helper()
		next := packedFile + ".replacement"
		require.NoError(t, os.WriteFile(next, data, 0o600))
		require.NoError(t, os.Rename(next, packedFile))
	}
	for _, test := range []struct {
		name    string
		corrupt func(*testing.T)
		want    string
	}{
		{name: "corrupt entry after a valid record", corrupt: func(t *testing.T) {
			replace(t, append(append([]byte(nil), good...), []byte("not an object\n")...))
		}, want: refFilesPackedReasonText},
		{name: "entry exceeds the scan bound", corrupt: func(t *testing.T) {
			replace(t, []byte(head+" "+rootHeads+strings.Repeat("x", MaxTreeEntryBytes)+"\n"))
		}, want: "token too long"},
		{name: "packed file exceeds the read bound", corrupt: func(t *testing.T) {
			replace(t, nil)
			require.NoError(t, os.Truncate(packedFile, refFilesPackedMaximumBytes+1))
		}, want: refFilesPackedReasonText},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.corrupt(t)
			t.Cleanup(func() { replace(t, good) })
			got, err := reader.readRefs(refs, false)
			require.ErrorIs(t, err, errRefFilesLeftToGit)
			require.ErrorContains(t, err, test.want)
			require.Nil(t, got)
			listed, err := reader.listRefs(rootHeads, func(string) bool { return true })
			require.ErrorIs(t, err, errRefFilesLeftToGit)
			require.Nil(t, listed)
			onlyLoose, err := reader.readRefs([]string{loose}, false)
			require.NoError(t, err)
			require.Equal(t, map[string]string{loose: head}, onlyLoose)
		})
		got, err := reader.readRefs(refs, false)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
}

func TestRefFileReaderBoundsLooseFilesAndHandlesRefDirectoryCollisions(t *testing.T) {
	root, git := initRepo(t)
	bare := addBareRemote(t, root)
	head, err := git.HeadSHA(t.Context())
	require.NoError(t, err)
	const folder = "refs/heads/folder"
	const leaf = "refs/heads/leaf"
	runGit(t, root, "push", "-q", "origin", "HEAD:"+folder+"/child", "HEAD:"+leaf)
	reader := newRefFileReader(bare)
	refs := []string{folder, folder + "/child", leaf, leaf + "/child"}
	want := map[string]string{folder + "/child": head, leaf: head}
	got, err := reader.readRefs(refs, true)
	require.NoError(t, err)
	require.Equal(t, want, got)
	require.Equal(t, gitRefs(t, bare, refs...), got)

	leafFile := filepath.Join(bare, filepath.FromSlash(leaf))
	require.NoError(t, os.WriteFile(leafFile, []byte(head+"\n"+strings.Repeat(" ", refFilesLooseMaximumBytes)), 0o600))
	got, err = reader.readRefs(refs, false)
	require.ErrorIs(t, err, errRefFilesLeftToGit)
	require.ErrorContains(t, err, "exceeds")
	require.Nil(t, got)

	require.NoError(t, os.WriteFile(leafFile, []byte(head+"\n"), 0o600))
	got, err = reader.readRefs(refs, false)
	require.NoError(t, err)
	require.Equal(t, want, got)
}
