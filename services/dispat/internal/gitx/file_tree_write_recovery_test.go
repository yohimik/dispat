// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	fileTreeRecoveryFolder = "bin"
	fileTreeRecoveryScript = "bin/run"
	fileTreeRecoveryAsset  = "assets/data"
	fileTreeRecoveryBytes  = "staged file data"
	fileTreeRecoveryExec   = "staged script"
)

func TestFileTreeDeclinesConflictingPathsBeforeWritingAnyObject(t *testing.T) {
	f := newLooseObjectFixture(t, transportObjectFormatSHA1)
	ctx := t.Context()
	folderAsFile := TreeFile{Path: fileTreeRecoveryFolder, Content: []byte(fileTreeRecoveryBytes)}
	executable := TreeFile{Path: fileTreeRecoveryScript, Content: []byte(fileTreeRecoveryExec), IsExecutable: true}
	other := TreeFile{Path: fileTreeRecoveryAsset, Content: []byte(fileTreeRecoveryBytes)}
	before := f.objects(t)
	for _, files := range [][]TreeFile{
		{other, folderAsFile, executable},
		{other, executable, folderAsFile},
		{other, executable, executable},
		{other, TreeFile{Path: executable.Path, Content: make([]byte, looseObjectMaximumBytes+1)}},
	} {
		oid, listing, err := f.git.WriteFileTree(ctx, files)
		require.ErrorIs(t, err, ErrFileTreeLeftToGit)
		require.Empty(t, oid)
		require.Empty(t, listing)
		require.Equal(t, before, f.objects(t))
	}

	root, listing, err := f.git.WriteFileTree(ctx, []TreeFile{executable, other})
	require.NoError(t, err)
	require.Len(t, listing, 2)
	require.Equal(t, other.Path, listing[0].Name)
	require.Equal(t, executable.Path, listing[1].Name)
	require.Equal(t, transportTreeExecutableFileMode, listing[1].Mode)
	require.Equal(t, fileTreeRecoveryExec, runGit(t, f.root, "cat-file", "blob", root+":"+executable.Path))
}

func TestFileTreeWriteRecoversAfterAnObjectDirectoryIsRepaired(t *testing.T) {
	f := newLooseObjectFixture(t, transportObjectFormatSHA1)
	writer := f.writer(t)
	ctx := t.Context()
	file := TreeFile{Path: fileTreeRecoveryAsset, Content: []byte(fileTreeRecoveryBytes)}
	object := newTransportObject(transportObjectFormatSHA1, transportBlobKind, file.Content)
	fanout := filepath.Dir(writer.formatObjectPath(object.oid))
	require.NoError(t, os.WriteFile(fanout, nil, 0o600))
	before := f.objects(t)

	oid, listing, err := f.git.WriteFileTree(ctx, []TreeFile{file})
	require.Error(t, err)
	require.ErrorContains(t, err, object.oid)
	require.Empty(t, oid)
	require.Empty(t, listing)
	require.Equal(t, before, f.objects(t))

	require.NoError(t, os.Remove(fanout))
	oid, listing, err = f.git.WriteFileTree(ctx, []TreeFile{file})
	require.NoError(t, err)
	require.Len(t, listing, 1)
	require.Equal(t, object.oid, listing[0].OID)
	require.Equal(t, fileTreeRecoveryBytes, runGit(t, f.root, "cat-file", "blob", oid+":"+file.Path))
}
