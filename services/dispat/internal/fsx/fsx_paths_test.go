package fsx

import (
	"github.com/stretchr/testify/require"
	"os"
	"path/filepath"
	"testing"
)

func TestCompleteWriteTruncatesAndRefusesMissingParent(t *testing.T) {
	const name = "target"
	const missing = "missing"
	const initial = "long contents"
	const replacement = "short"
	const fileMode = 0o600
	dir := t.TempDir()
	file := filepath.Join(dir, name)
	require.ErrorIs(t, WriteFileComplete(filepath.Join(dir, missing, name), nil, fileMode), os.ErrNotExist)
	for _, value := range []string{initial, replacement} {
		require.NoError(t, WriteFileComplete(file, []byte(value), fileMode))
		data, err := os.ReadFile(file)
		require.NoError(t, err)
		require.Equal(t, value, string(data))
	}
}
func TestAtomicReplacementLeavesOnlyTheOriginalDirectory(t *testing.T) {
	const name = "existing"
	const dirMode = 0o700
	const fileMode = 0o600
	root := t.TempDir()
	dir := filepath.Join(root, name)
	require.NoError(t, os.Mkdir(dir, dirMode))
	err := WriteFileAtomic(dir, nil, fileMode)
	var link *os.LinkError
	require.ErrorAs(t, err, &link)
	require.Equal(t, dir, link.New)
	require.NotErrorIs(t, err, ErrAtomicTempRetained)
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	require.Len(t, entries, 1)
	require.True(t, entries[0].IsDir())
	require.Equal(t, name, entries[0].Name())
}
