//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestTransportSourceCaptureRequiresFinalTreeWrite(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	index := filepath.Join(t.TempDir(), "capture-index")
	original := strings.TrimSpace(runGit(t, f.root, "write-tree"))
	const source = "transport-source.txt"
	const working = "current source bytes"
	const outputs = "generated"
	require.NoError(t, os.WriteFile(filepath.Join(f.root, source), []byte(working), 0o600))
	installTransportChildGit(t, `
case "$*" in *write-tree)
    if [ "$DISPAT_TRANSPORT_CHILD_FAULT" = tree-write ]; then exit 7; fi ;;
esac`)
	for _, tc := range []struct {
		name    string
		capture func(*Plumbing) string
	}{
		{"capture excluding output paths", func(p *Plumbing) string {
			return p.WriteTreeExceptPaths(ctx, f.root, index, original, []string{outputs})
		}},
		{"capture using kept paths", func(p *Plumbing) string {
			return p.WriteTreeKeepingPaths(ctx, f.root, index, []TreeKeep{{Tree: f.second, Paths: []string{outputs}}})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Run("write fails after staging", func(t *testing.T) {
				t.Setenv(transportChildFault, "tree-write")
				p := NewPlumbing(f.git)
				require.Empty(t, tc.capture(p))
				require.ErrorContains(t, p.Err(), "writing the staged source tree")
			})
			require.Equal(t, original, strings.TrimSpace(runGit(t, f.root, "write-tree")))
			p := NewPlumbing(f.git)
			tree := tc.capture(p)
			require.NoError(t, p.Err())
			require.NotEqual(t, original, tree)
			require.Equal(t, working, runGit(t, f.root, "cat-file", "blob", tree+":"+source))
			require.Equal(t, original, strings.TrimSpace(runGit(t, f.root, "write-tree")))
		})
	}

	t.Run("unreadable excepted folder", func(t *testing.T) {
		const loop = "capture-loop"
		path := filepath.Join(f.root, loop)
		require.NoError(t, os.Symlink(loop, path))
		keep := []TreeKeep{{Tree: f.second, Paths: []string{"."}, Except: []string{loop + "/output"}}}
		p := NewPlumbing(f.git)
		require.Empty(t, p.WriteTreeKeepingPaths(ctx, f.root, index, keep))
		require.ErrorContains(t, p.Err(), "reading the excepted folder")
		require.Equal(t, original, strings.TrimSpace(runGit(t, f.root, "write-tree")))
		require.NoError(t, os.Remove(path))
		const output = "fresh nested output"
		require.NoError(t, os.MkdirAll(filepath.Join(f.root, loop, "output"), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(f.root, loop, "output", "file.txt"), []byte(output), 0o600))
		p = NewPlumbing(f.git)
		tree := p.WriteTreeKeepingPaths(ctx, f.root, index, keep)
		require.NoError(t, p.Err())
		require.Equal(t, output, runGit(t, f.root, "cat-file", "blob", tree+":"+loop+"/output/file.txt"))
		require.Equal(t, original, strings.TrimSpace(runGit(t, f.root, "write-tree")))
	})
}

func TestTransportExactClosureRefusesSuccessfulImportOfDifferentObjects(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	store := &LocalGitx{Dir: f.bare}
	const max = 1 << 20
	var other bytes.Buffer
	require.NoError(t, f.git.ExportCommitPack(ctx, f.first, &other))
	pack := filepath.Join(t.TempDir(), "older-commit.pack")
	require.NoError(t, os.WriteFile(pack, other.Bytes(), 0o600))
	t.Setenv("DISPAT_TRANSPORT_CHILD_PACK", pack)
	installTransportChildGit(t, `
case "$*" in
*'pack-objects --stdout --revs')
    if [ "$DISPAT_TRANSPORT_CHILD_FAULT" = older-pack ]; then
        cat >/dev/null
        cat "$DISPAT_TRANSPORT_CHILD_PACK"
        exit $?
    fi ;;
*'hash-object -w --stdin')
    if [ "$DISPAT_TRANSPORT_CHILD_FAULT" = pack-blob-write ]; then cat >/dev/null; exit 9; fi ;;
esac`)
	t.Run("staging blob write failed", func(t *testing.T) {
		t.Setenv(transportChildFault, "pack-blob-write")
		err := store.ImportObjectFrom(ctx, f.root, f.second, max)
		require.ErrorContains(t, err, "hashing a transport blob")
		_, err = store.ObjectType(ctx, f.second)
		require.Error(t, err)
		require.Empty(t, runGit(t, f.bare, "for-each-ref"))
	})
	t.Run("pack indexes older commit without requested identity", func(t *testing.T) {
		t.Setenv(transportChildFault, "older-pack")
		err := store.ImportObjectFrom(ctx, f.root, f.second, max)
		require.ErrorContains(t, err, f.second)
		require.ErrorContains(t, err, "commit")
		originalKind, err := store.ObjectType(ctx, f.first)
		require.NoError(t, err, "the process did index a valid pack")
		require.Equal(t, "commit", originalKind)
		_, err = store.ObjectType(ctx, f.second)
		require.Error(t, err)
		require.Empty(t, runGit(t, f.bare, "for-each-ref"))
	})
	require.NoError(t, store.ImportObjectFrom(ctx, f.root, f.second, max))
	parents, err := store.CommitParents(ctx, f.second)
	require.NoError(t, err)
	require.Equal(t, []string{f.first}, parents)
	require.Empty(t, runGit(t, f.bare, "for-each-ref"))
}
