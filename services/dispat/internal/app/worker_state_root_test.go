// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestWorkerStateRootIsAbsolute: a --state-dir relative to the working
// directory is made absolute once, so the node's cache below it compares
// with the absolute paths git answers; an absolute one is kept as stated.
func TestWorkerStateRootIsAbsolute(t *testing.T) {
	folder := t.TempDir()
	t.Chdir(folder)
	root, err := resolveWorkerStateRoot("state")
	require.NoError(t, err)
	working, err := filepath.Abs(".")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(working, "state"), root)
	assert.True(t, filepath.IsAbs(root))

	stated := filepath.Join(folder, "elsewhere")
	root, err = resolveWorkerStateRoot(stated)
	require.NoError(t, err)
	assert.Equal(t, stated, root)
}

// TestNodeCacheIsMarkedDispensable: the handle a node serves its cache
// through is marked as a node's own cache, so a damaged loose file there is
// repaired rather than left to git.
func TestNodeCacheIsMarkedDispensable(t *testing.T) {
	a := &App{log: zerolog.Nop()}
	folder := t.TempDir()
	git := a.openNodeCache(folder)
	assert.True(t, git.IsDispensableCache())
	assert.Equal(t, folder, git.Dir)
}
