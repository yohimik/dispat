// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"compress/zlib"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestCacheJudgmentHandlesAFileVanishingBeforeOpenOrRemoval(t *testing.T) {
	f := newLooseObjectFixture(t, transportObjectFormatSHA1)
	writer := f.writer(t)
	path := writer.formatObjectPath(f.blob)
	valid, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.Chmod(path, 0o600))
	for _, vanishesAfterJudgment := range []bool{false, true} {
		require.NoError(t, os.WriteFile(path, []byte("damaged loose object"), 0o600))
		named, err := os.Lstat(path)
		require.NoError(t, err)
		if vanishesAfterJudgment {
			judged, err := judgeLooseFile(path, named, f.blob, transportObjectFormatSHA1)
			require.NoError(t, err)
			require.NoError(t, os.Remove(path))
			require.ErrorIs(t, removeJudgedFile(path, judged), fs.ErrNotExist)
		} else {
			require.NoError(t, os.Remove(path))
			judged, err := judgeLooseFile(path, named, f.blob, transportObjectFormatSHA1)
			require.ErrorIs(t, err, fs.ErrNotExist)
			require.Nil(t, judged)
		}
	}
	require.NoError(t, os.WriteFile(path, valid, 0o600))
	err = removeCorruptLooseFile(path, f.blob, transportObjectFormatSHA1)
	require.EqualError(t, err, cacheCorruptObjectWholeText)
	contents, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, valid, contents)
}

func TestLooseCommitHintsRecoverOnlyAfterTheOriginalObjectIsReadable(t *testing.T) {
	f := newLooseObjectFixture(t, transportObjectFormatSHA1)
	writer := f.writer(t)
	ctx := t.Context()
	path := writer.formatObjectPath(f.second)
	original, err := os.ReadFile(path)
	require.NoError(t, err)

	var cutoff bytes.Buffer
	z := zlib.NewWriter(&cutoff)
	_, err = z.Write([]byte("commit 100"))
	require.NoError(t, err)
	require.NoError(t, z.Close())
	for _, damage := range [][]byte{[]byte("not compressed"), cutoff.Bytes()} {
		require.NoError(t, os.Chmod(path, 0o600))
		require.NoError(t, os.WriteFile(path, damage, 0o600))
		kind, known := writer.readLooseObjectType(f.second)
		require.False(t, known)
		require.Empty(t, kind)
		require.False(t, writer.holdsReadableCommit(ctx, f.second))
		require.False(t, writer.holdsLooseCommit(f.second))
	}

	require.NoError(t, os.Remove(path))
	require.NoError(t, os.Mkdir(path, 0o700))
	kind, known := writer.readLooseObjectType(f.second)
	require.False(t, known)
	require.Empty(t, kind)
	require.False(t, writer.holdsLooseCommit(f.second))
	require.NoError(t, os.Remove(path))

	folder := filepath.Dir(path)
	saved := folder + ".saved"
	require.NoError(t, os.Rename(folder, saved))
	t.Cleanup(func() {
		if _, err := os.Stat(saved); err == nil {
			require.NoError(t, os.Remove(folder))
			require.NoError(t, os.Rename(saved, folder))
		}
	})
	require.NoError(t, os.WriteFile(folder, nil, 0o600))
	require.False(t, writer.holdsReadableCommit(ctx, f.second))
	require.False(t, writer.holdsLooseCommit(f.second))
	require.NoError(t, os.Remove(folder))
	require.NoError(t, os.Rename(saved, folder))

	require.NoError(t, os.WriteFile(path, original, 0o600))
	kind, known = writer.readLooseObjectType(f.second)
	require.True(t, known)
	require.Equal(t, "commit", kind)
	require.True(t, writer.holdsReadableCommit(ctx, f.second))
	require.True(t, writer.holdsLooseCommit(f.second))
	runGit(t, f.root, "update-ref", "refs/heads/recovered", f.second)
	runGit(t, f.root, "fsck", "--strict", "--no-dangling")
}
