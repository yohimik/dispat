//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	objectSyncRecoveryBlob         = "the object that should survive a retried fsync"
	objectSyncRecoveryFlushError   = "object storage flush was interrupted"
	objectSyncRecoveryPrepared     = "temporary object"
	objectSyncRecoveryFanout       = "fan-out directory"
	objectSyncRecoveryStore        = "object store directory"
	objectSyncRecoveryContender    = "incomplete object from another writer"
	objectSyncRecoveryForeignBytes = "unrelated bytes"
)

func TestSyncedObjectWriteCanRetryEachFailedFlushBoundary(t *testing.T) {
	for _, boundary := range []string{objectSyncRecoveryPrepared, objectSyncRecoveryFanout, objectSyncRecoveryStore} {
		t.Run(boundary, func(t *testing.T) {
			f := newLooseObjectFixture(t, transportObjectFormatSHA1)
			writer := f.writer(t)
			request := oneBlobWrite(objectSyncRecoveryBlob)
			request.isSynced = true
			object := request.objects[0]
			path := writer.formatObjectPath(object.oid)
			syncFailed := errors.New(objectSyncRecoveryFlushError)
			var failedPath string
			writer.flush = func(file *os.File) error {
				name := file.Name()
				if boundary == objectSyncRecoveryPrepared && strings.HasPrefix(filepath.Base(name), looseObjectTemporaryPrefix) ||
					boundary == objectSyncRecoveryFanout && name == filepath.Dir(path) ||
					boundary == objectSyncRecoveryStore && name == writer.store.directory {
					failedPath = name
					return syncFailed
				}
				return file.Sync()
			}
			err := writer.writeObjects(t.Context(), request)
			require.ErrorIs(t, err, syncFailed)
			require.ErrorContains(t, err, writer.store.directory)
			require.NotEmpty(t, failedPath)
			requireNoTemporaryObjects(t, writer.store.directory)

			if boundary == objectSyncRecoveryPrepared {
				require.ErrorContains(t, err, object.oid)
				require.NoFileExists(t, path)
				require.NoFileExists(t, failedPath)
			} else {
				require.ErrorContains(t, err, failedPath)
				requireObjectReadable(t, f.root, object.oid)
			}

			writer.flush = (*os.File).Sync
			require.NoError(t, writer.writeObjects(t.Context(), request))
			blob := runGit(t, f.root, "cat-file", "blob", object.oid)
			require.Equal(t, objectSyncRecoveryBlob, blob)
			requireNoTemporaryObjects(t, writer.store.directory)
		})
	}
}

func TestSyncedObjectPublicationLeavesAnUnexpectedContenderInPlace(t *testing.T) {
	f := newLooseObjectFixture(t, transportObjectFormatSHA1)
	writer := f.writer(t)
	request := oneBlobWrite(objectSyncRecoveryContender)
	request.isSynced = true
	object := request.objects[0]
	path := writer.formatObjectPath(object.oid)
	writer.flush = func(file *os.File) error {
		if strings.HasPrefix(filepath.Base(file.Name()), looseObjectTemporaryPrefix) {
			if err := os.WriteFile(path, []byte(objectSyncRecoveryForeignBytes), 0o600); err != nil {
				return err
			}
		}
		return file.Sync()
	}

	err := writer.writeObjects(t.Context(), request)
	require.ErrorIs(t, err, errObjectWriteLeftToGit)
	require.ErrorContains(t, err, object.oid)
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, objectSyncRecoveryForeignBytes, string(content))
	requireNoTemporaryObjects(t, writer.store.directory)

	require.NoError(t, os.Remove(path))
	writer.flush = (*os.File).Sync
	require.NoError(t, writer.writeObjects(t.Context(), request))
	require.Equal(t, objectSyncRecoveryContender, runGit(t, f.root, "cat-file", "blob", object.oid))
}
