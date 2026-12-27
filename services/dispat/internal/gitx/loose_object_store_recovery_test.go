//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	objectStoreRecoveryMultiline = "object\nstore"
	objectStoreRecoveryPlain     = "object-store"
	objectStoreRecoveryVariable  = "GIT_OBJECT_DIRECTORY"
	objectStoreRecoveryBlob      = "the object Git writes in its configured directory"
	objectStoreRecoveryDamaged   = "the cache object pending repair"
)

func TestLooseObjectStoreLeavesAmbiguousPathsToGitAndDefersCacheRepair(t *testing.T) {
	root := t.TempDir()
	runGit(t, root, "init", "-q")
	objects := filepath.Join(root, objectStoreRecoveryMultiline)
	require.NoError(t, os.Mkdir(objects, 0o700))
	t.Setenv(objectStoreRecoveryVariable, objects)
	git := &LocalGitx{Dir: root}
	git.MarkDispensableCache()
	git.RememberImmutableObjects()
	t.Cleanup(git.CloseObjectReader)
	ctx := t.Context()
	request := oneBlobWrite(objectStoreRecoveryBlob)
	object := request.objects[0]
	path := filepath.Join(objects, object.oid[:2], object.oid[2:])

	err := git.preferredObjectWriter(ctx).writeObjects(ctx, request)
	require.ErrorIs(t, err, errObjectWriteLeftToGit)
	require.ErrorContains(t, err, root)
	require.NoFileExists(t, path)
	require.NoError(t, git.objectWriter(ctx).writeObjects(ctx, request))
	require.FileExists(t, path)
	require.Equal(t, objectStoreRecoveryBlob, runGit(t, root, "cat-file", "blob", object.oid))

	damaged := oneBlobWrite(objectStoreRecoveryDamaged).objects[0]
	writeLooseFile(t, objects, damaged.oid, nil)
	file := filepath.Join(objects, damaged.oid[:2], damaged.oid[2:])
	failure := nameCorruptObjects(damaged.oid)
	require.Empty(t, git.removeCorruptLooseObjects(ctx, failure))
	require.FileExists(t, file)

	stable := filepath.Join(root, objectStoreRecoveryPlain)
	require.NoError(t, os.Rename(objects, stable))
	t.Setenv(objectStoreRecoveryVariable, stable)
	reopened := &LocalGitx{Dir: root}
	reopened.MarkDispensableCache()
	reopened.RememberImmutableObjects()
	t.Cleanup(reopened.CloseObjectReader)
	recoverable := filepath.Join(stable, damaged.oid[:2], damaged.oid[2:])

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	require.Empty(t, reopened.removeCorruptLooseObjects(cancelled, failure))
	require.FileExists(t, recoverable)
	removed := reopened.removeCorruptLooseObjects(ctx, failure)
	require.Len(t, removed, 1)
	require.Equal(t, damaged.oid, removed[0].oid)
	require.Equal(t, recoverable, removed[0].path)
	require.NoFileExists(t, recoverable)
	require.Equal(t, objectStoreRecoveryBlob, runGit(t, root, "cat-file", "blob", object.oid))
}
