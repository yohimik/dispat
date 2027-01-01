// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package groupwork

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMinedDeliveryInstallsReturnedBytesOverLiveWrites(t *testing.T) {
	root := t.TempDir()
	minedFile(t, root, "out/edited", "original")
	minedFile(t, root, "out/deleted", "original")
	minedFile(t, root, "out/unchanged", "returned")
	group, err := NewMinedOutputs(t.Context(), root, []string{"out"})
	require.NoError(t, err)
	defer group.Close()
	member := minedDestination(t, group)
	names := []string{"out/edited", "out/deleted", "out/unchanged", "out/created"}
	for _, name := range names {
		minedFile(t, member, name, "returned")
	}
	minedFile(t, root, "out/edited", "live")
	minedFile(t, root, "out/created", "live")
	minedFile(t, root, "out/unchanged", "live")
	minedFile(t, root, "out/other", "local only")
	require.NoError(t, os.Remove(filepath.Join(root, "out/deleted")))
	require.NoError(t, group.Publish(t.Context(), []string{member}))
	for _, name := range names {
		requireMinedFile(t, root, name, "returned")
	}
	requireMinedFile(t, root, "out/other", "local only")
}

func TestMinedDeliveryComparesOnlyReturnedBytes(t *testing.T) {
	root := t.TempDir()
	minedFile(t, root, "out/shared", "same")
	group, err := NewMinedOutputs(t.Context(), root, []string{"out"})
	require.NoError(t, err)
	defer group.Close()
	a, b := minedDestination(t, group), minedDestination(t, group)
	minedFile(t, a, "out/shared", "same")
	minedFile(t, a, "out/only", "first")
	minedFile(t, b, "out/shared", "other")
	err = group.Publish(t.Context(), []string{a, b})
	var diagnostic interface{ DiagnosticCode() string }
	require.ErrorAs(t, err, &diagnostic)
	require.Equal(t, "E227", diagnostic.DiagnosticCode())
	require.NoFileExists(t, filepath.Join(root, "out/only"))
	requireMinedFile(t, root, "out/shared", "same")

	minedFile(t, a, "out/shared", "other")
	require.NoError(t, os.Chmod(filepath.Join(b, "out/shared"), 0755))
	for _, selected := range [][]string{{a, b}, {b, a}, {b}} {
		require.NoError(t, group.Publish(t.Context(), selected))
		requireMinedFile(t, root, "out/shared", "other")
		requireMinedFile(t, root, "out/only", "first")
		first, err := os.Stat(filepath.Join(selected[0], "out/shared"))
		require.NoError(t, err)
		got, err := os.Stat(filepath.Join(root, "out/shared"))
		require.NoError(t, err)
		require.Equal(t, first.Mode().Perm(), got.Mode().Perm())
	}
}

func TestMinedDeliveryChecksLiveFileTypeBeforeWriting(t *testing.T) {
	root := t.TempDir()
	group, err := NewMinedOutputs(t.Context(), root, []string{"out"})
	require.NoError(t, err)
	defer group.Close()
	member := minedDestination(t, group)
	minedFile(t, member, "out/a", "first")
	minedFile(t, member, "out/z", "last")
	minedFile(t, root, "out/z/child", "keep")
	err = group.Publish(t.Context(), []string{member})
	require.Error(t, err)
	require.NoFileExists(t, filepath.Join(root, "out/a"))
	requireMinedFile(t, root, "out/z/child", "keep")
}
