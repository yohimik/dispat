// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"compress/zlib"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	cacheRecoveryBlob              = "the cache object restored from its source"
	cacheRecoveryHeaderWithoutNUL  = "blob 2"
	cacheRecoveryNondecimalLength  = "blob two\x00ab"
	cacheRecoveryUnknownType       = "unknown 2\x00ab"
	cacheRecoveryShortBody         = "blob 2\x00a"
	cacheRecoveryHeaderWithoutSize = "blob\x00ab"
)

func TestCacheLooseObjectRepairRecognizesMalformedHeadersAndShortBodies(t *testing.T) {
	f := newLooseObjectFixture(t, transportObjectFormatSHA1)
	oid := writeLooseBlob(t, f.root, cacheRecoveryBlob)
	path := filepath.Join(f.root, ".git", "objects", oid[:2], oid[2:])
	original, err := os.ReadFile(path)
	require.NoError(t, err)
	dir := t.TempDir()

	for _, test := range []struct {
		name  string
		bytes string
		want  string
	}{
		{"missing header terminator", cacheRecoveryHeaderWithoutNUL, looseFileHeaderErrorText},
		{"invalid file length", cacheRecoveryNondecimalLength, looseFileHeaderErrorText},
		{"missing file length", cacheRecoveryHeaderWithoutSize, looseFileHeaderErrorText},
		{"unknown object type", cacheRecoveryUnknownType, "unknown"},
		{"short compressed body", cacheRecoveryShortBody, looseFileLengthErrorText},
	} {
		t.Run(test.name, func(t *testing.T) {
			var compressed bytes.Buffer
			encoder := zlib.NewWriter(&compressed)
			_, err := encoder.Write([]byte(test.bytes))
			require.NoError(t, err)
			require.NoError(t, encoder.Close())
			writeLooseFile(t, dir, oid, compressed.Bytes())
			cached := filepath.Join(dir, oid[:2], oid[2:])
			file, err := os.Open(cached)
			require.NoError(t, err)
			_, readErr := readLooseFile(file, transportObjectFormatSHA1, int64(compressed.Len()))
			require.NoError(t, file.Close())
			require.ErrorContains(t, readErr, test.want)
			var unreadable *looseFileReadError
			require.False(t, errors.As(readErr, &unreadable), "the file was readable and its object was malformed")
			require.NoError(t, removeCorruptLooseFile(cached, oid, transportObjectFormatSHA1))
			require.NoFileExists(t, cached)
			require.ErrorIs(t, removeCorruptLooseFile(cached, oid, transportObjectFormatSHA1), os.ErrNotExist)
		})
	}

	writeLooseFile(t, dir, oid, original)
	cached := filepath.Join(dir, oid[:2], oid[2:])
	require.EqualError(t, removeCorruptLooseFile(cached, oid, transportObjectFormatSHA1), cacheCorruptObjectWholeText)
	kept, err := os.ReadFile(cached)
	require.NoError(t, err)
	require.Equal(t, original, kept)
}

func TestCacheLooseObjectReadErrorPreservesTheUnderlyingFileFailure(t *testing.T) {
	var compressed bytes.Buffer
	encoder := zlib.NewWriter(&compressed)
	_, err := encoder.Write([]byte(cacheRecoveryHeaderWithoutNUL))
	require.NoError(t, err)
	require.NoError(t, encoder.Flush())
	_, err = readLooseFile(&failingReader{content: compressed.Bytes()}, transportObjectFormatSHA1, looseFileSizeUnknown)
	var unreadable *looseFileReadError
	require.ErrorAs(t, err, &unreadable)
	cause := errors.Unwrap(unreadable)
	require.Error(t, cause)
	require.Equal(t, cause.Error(), unreadable.Error())
	require.ErrorIs(t, unreadable, cause)
	require.NoError(t, encoder.Close())
}
