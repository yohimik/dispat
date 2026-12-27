// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLocalExactRefReaderKeepsOnlyTheRequestedNamesAcrossChunks(t *testing.T) {
	f := newWriteFixture(t)
	const exact = "refs/heads/build"
	const nested = "refs/heads/build/later"
	const peer = "refs/heads/peer"
	first := f.first + " " + exact + "\n"
	second := f.second + " " + peer + "\n"
	descendant := f.third + " " + nested + "\n"
	newReader := func() *exactRefReader {
		return &exactRefReader{wanted: []string{exact, peer}, found: make(map[string]string)}
	}
	reader := newReader()
	for _, chunk := range []string{descendant, first[:len(f.first)/2], first[len(f.first)/2:] + second} {
		n, err := io.WriteString(reader, chunk)
		require.NoError(t, err)
		require.Equal(t, len(chunk), n)
	}
	require.Equal(t, map[string]string{exact: f.first, peer: f.second}, reader.found)
	require.Zero(t, reader.pending.Len())
	for _, test := range []struct {
		name, damaged string
		wantLimit     bool
	}{
		{name: "invalid object identity", damaged: "not-an-object " + peer + "\n"},
		{name: "ref line exceeds the transfer limit", damaged: strings.Repeat("x", MaxTreeEntryBytes+1), wantLimit: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			reader := newReader()
			_, err := io.WriteString(reader, first)
			require.NoError(t, err)
			_, err = io.WriteString(reader, test.damaged)
			if test.wantLimit {
				require.ErrorIs(t, err, ErrTransportLimit)
			} else {
				require.EqualError(t, err, localRemoteRefLineErrorText)
			}
			_, again := io.WriteString(reader, second)
			require.Equal(t, err, again)
			require.Equal(t, map[string]string{exact: f.first}, reader.found)
		})
	}
}

func TestRefReaderPreservesExactNamesAndDistinguishesPackedReadFailure(t *testing.T) {
	f := newWriteFixture(t)
	const exact = "refs/heads/Release/Current"
	const differentCase = "refs/heads/release/Current"
	f.seed(t, map[string]string{exact: f.first})
	reader := newRefFileReader(f.bare)
	isExact, err := reader.isExactlyNamed(exact)
	require.NoError(t, err)
	require.True(t, isExact)
	isExact, err = reader.isExactlyNamed(differentCase)
	require.NoError(t, err)
	require.False(t, isExact)
	got, err := reader.readRefs([]string{differentCase, exact}, true)
	require.NoError(t, err)
	require.Equal(t, map[string]string{exact: f.first}, got)

	runGit(t, f.bare, "pack-refs", "--all", "--prune")
	packed := filepath.Join(f.bare, refFilesPackedFileName)
	saved := packed + ".saved"
	require.NoError(t, os.Rename(packed, saved))
	require.NoError(t, os.Mkdir(packed, 0o700))
	got, err = reader.readRefs([]string{exact}, false)
	require.ErrorIs(t, err, errRefFilesLeftToGit)
	require.Empty(t, got)
	data, err := readBoundedFile(packed, 1024)
	require.Error(t, err)
	require.Empty(t, data)
	require.NoError(t, os.Remove(packed))
	require.NoError(t, os.Rename(saved, packed))
	got, err = reader.readRefs([]string{exact}, false)
	require.NoError(t, err)
	require.Equal(t, map[string]string{exact: f.first}, got)

	data, err = readBoundedFile(saved, 1024)
	require.ErrorIs(t, err, fs.ErrNotExist)
	require.Empty(t, data)
}
