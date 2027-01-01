// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2027 yohimik

package groupwork

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func minedDestination(t *testing.T, group *MinedOutputs) string {
	t.Helper()
	root, err := group.Destination()
	require.NoError(t, err)
	contents, err := os.ReadDir(root)
	require.NoError(t, err)
	require.Empty(t, contents)
	return root
}

func minedFile(t *testing.T, root, name, contents string) {
	t.Helper()
	path := filepath.Join(root, name)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0755))
	require.NoError(t, os.WriteFile(path, []byte(contents), 0644))
}

func requireMinedFile(t *testing.T, root, name, expected string) {
	t.Helper()
	got, err := os.ReadFile(filepath.Join(root, name))
	require.NoError(t, err)
	require.Equal(t, expected, string(got))
}

func TestMinedOutputsPublishOnlySelectedFiles(t *testing.T) {
	root := t.TempDir()
	minedFile(t, root, "unrelated", "live")
	minedFile(t, root, "dist/replace", "before")
	minedFile(t, root, "dist/keep", "preserve")
	group, err := NewMinedOutputs(t.Context(), root, []string{"dist", "other"})
	require.NoError(t, err)
	require.NotContains(t, group.files, "unrelated")
	first, second := minedDestination(t, group), minedDestination(t, group)
	require.NotEqual(t, first, second)
	minedFile(t, first, "dist/replace", "paid")
	minedFile(t, first, "dist/sub/new", "new")
	minedFile(t, second, "dist/replace", "late")
	minedFile(t, second, "other", "late")
	minedFile(t, root, "unrelated", "concurrent")
	require.NoError(t, group.Publish(t.Context(), []string{first}))
	requireMinedFile(t, root, "dist/replace", "paid")
	requireMinedFile(t, root, "dist/sub/new", "new")
	requireMinedFile(t, root, "dist/keep", "preserve")
	requireMinedFile(t, root, "unrelated", "concurrent")
	require.NoFileExists(t, filepath.Join(root, "other"))
	require.NoError(t, group.Close())
	require.NoDirExists(t, first)
	require.NoDirExists(t, second)
}

func TestMinedOutputsCheckEverySelectedMemberBeforePublishing(t *testing.T) {
	for _, same := range []bool{false, true} {
		root := t.TempDir()
		group, err := NewMinedOutputs(t.Context(), root, []string{"dist"})
		require.NoError(t, err)
		defer group.Close()
		a, b := minedDestination(t, group), minedDestination(t, group)
		minedFile(t, a, "dist/a", "unique")
		minedFile(t, a, "dist/shared", "agreed")
		value := "disagreed"
		if same {
			value = "agreed"
		}
		minedFile(t, b, "dist/shared", value)
		err = group.Publish(t.Context(), []string{a, b})
		if same {
			require.NoError(t, err)
			requireMinedFile(t, root, "dist/shared", "agreed")
			requireMinedFile(t, root, "dist/a", "unique")
		} else {
			var diagnostic interface {
				DiagnosticCode() string
				DiagnosticCategory() string
			}
			require.ErrorAs(t, err, &diagnostic)
			require.Equal(t, "E227", diagnostic.DiagnosticCode())
			require.Equal(t, "io-integrity", diagnostic.DiagnosticCategory())
			require.ErrorContains(t, err, "conflicting script group changes")
			require.NoDirExists(t, filepath.Join(root, "dist"))
		}
	}
}

func TestMinedOutputsReplaceLiveEditsAndRejectUnsafeParents(t *testing.T) {
	root := t.TempDir()
	minedFile(t, root, "dist/item", "original")
	group, err := NewMinedOutputs(t.Context(), root, []string{"dist/item", "new/item"})
	require.NoError(t, err)
	defer group.Close()
	member := minedDestination(t, group)
	minedFile(t, member, "dist/item", "replacement")
	minedFile(t, member, "new/item", "new")
	minedFile(t, root, "dist/item", "intervening")
	minedFile(t, root, "new", "file blocks the directory")
	require.ErrorContains(t, group.Publish(t.Context(), []string{member}), "invalid mined script group artifact")
	requireMinedFile(t, root, "dist/item", "intervening")
	requireMinedFile(t, root, "new", "file blocks the directory")

	require.NoError(t, os.Remove(filepath.Join(root, "new")))
	require.NoError(t, group.Publish(t.Context(), []string{member}))
	requireMinedFile(t, root, "dist/item", "replacement")
	requireMinedFile(t, root, "new/item", "new")
}

func TestMinedOutputsDoNotFollowLinks(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	minedFile(t, outside, "test", "original")
	group, err := NewMinedOutputs(t.Context(), root, []string{"out"})
	require.NoError(t, err)
	defer group.Close()
	a, b := minedDestination(t, group), minedDestination(t, group)
	minedFile(t, a, "out/test", "miner")
	if err := os.Symlink(outside, filepath.Join(root, "out")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	require.Error(t, group.Publish(t.Context(), []string{a}))
	requireMinedFile(t, outside, "test", "original")
	require.NoError(t, os.Remove(filepath.Join(root, "out")))
	require.NoError(t, os.Symlink(a, filepath.Join(b, "out")))
	require.Error(t, group.Publish(t.Context(), []string{b}))
	require.NoDirExists(t, filepath.Join(root, "out"))
}

func TestMinedOutputsRefuseForeignOrUndeclaredFiles(t *testing.T) {
	root := t.TempDir()
	var diagnostic interface{ DiagnosticCode() string }
	_, err := NewMinedOutputs(t.Context(), filepath.Join(root, "absent"), []string{"dist"})
	require.ErrorIs(t, err, os.ErrNotExist)
	require.False(t, errors.As(err, &diagnostic))
	for _, unsafe := range []string{"", ".", "../other", ".git/config"} {
		_, err := NewMinedOutputs(t.Context(), root, []string{unsafe})
		require.Error(t, err)
	}
	group, err := NewMinedOutputs(t.Context(), root, []string{"dist"})
	require.NoError(t, err)
	defer group.Close()
	alien := t.TempDir()
	minedFile(t, alien, "dist/new", "foreign")
	require.Error(t, group.Publish(t.Context(), []string{alien}))
	member := minedDestination(t, group)
	minedFile(t, member, "dist/new", "paid")
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, group.Publish(cancelled, []string{member}), context.Canceled)
	minedFile(t, member, "outside", "not paid")
	require.Error(t, group.Publish(t.Context(), []string{member}))
	require.NoFileExists(t, filepath.Join(root, "outside"))
	require.NoDirExists(t, filepath.Join(root, "dist"))
}

func TestMinedOutputsInstallUnchangedPaidFiles(t *testing.T) {
	root := t.TempDir()
	minedFile(t, root, "dist/shared", "same")
	minedFile(t, root, "dist/live", "same")
	group, err := NewMinedOutputs(t.Context(), root, []string{"dist"})
	require.NoError(t, err)
	defer group.Close()
	a, b := minedDestination(t, group), minedDestination(t, group)
	minedFile(t, a, "dist/shared", "same")
	minedFile(t, a, "dist/live", "same")
	minedFile(t, root, "dist/live", "fallback")
	minedFile(t, b, "dist/shared", "changed")
	err = group.Publish(t.Context(), []string{a, b})
	var diagnostic interface{ DiagnosticCode() string }
	require.ErrorAs(t, err, &diagnostic)
	require.Equal(t, "E227", diagnostic.DiagnosticCode())
	requireMinedFile(t, root, "dist/live", "fallback")
	requireMinedFile(t, root, "dist/shared", "same")

	require.NoError(t, group.Publish(t.Context(), []string{a}))
	requireMinedFile(t, root, "dist/live", "same")
	requireMinedFile(t, root, "dist/shared", "same")
}
