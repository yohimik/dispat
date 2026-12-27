//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	objectPublicationCleanBlob   = "prepared sibling"
	objectPublicationBlockedBlob = "interrupted sibling"
	objectPublicationFlushError  = "the object file did not flush"
	objectPublicationLateGarbage = "incomplete loose object"
	objectPublicationPathIssue   = "changed fanout path"
)

type objectPublicationLookup func(context.Context, []string) ([]string, error)

func (lookup objectPublicationLookup) readObjectTypes(ctx context.Context, oids []string) ([]string, error) {
	return lookup(ctx, oids)
}

func TestSyncedObjectBatchDiscardsPreparedSiblingsWhenOneFails(t *testing.T) {
	f := newLooseObjectFixture(t, transportObjectFormatSHA1)
	writer := f.writer(t)
	request := oneBlobWrite(objectPublicationCleanBlob)
	request.objects = append(request.objects, oneBlobWrite(objectPublicationBlockedBlob).objects[0])
	request.isSynced = true
	clean, blocked := request.objects[0], request.objects[1]
	cleanPath, blockedPath := writer.formatObjectPath(clean.oid), writer.formatObjectPath(blocked.oid)
	require.NotEqual(t, filepath.Dir(cleanPath), filepath.Dir(blockedPath))
	fault := errors.New(objectPublicationFlushError)
	writer.flush = func(file *os.File) error {
		if filepath.Dir(file.Name()) == filepath.Dir(blockedPath) {
			return fault
		}
		return file.Sync()
	}

	err := writer.writeObjects(t.Context(), request)
	require.ErrorIs(t, err, fault)
	require.ErrorContains(t, err, blocked.oid)
	require.NoFileExists(t, blockedPath)
	require.NoFileExists(t, cleanPath, "a sibling flushed successfully is still unpublished")
	requireNoTemporaryObjects(t, writer.store.directory)

	writer.flush = (*os.File).Sync
	require.NoError(t, writer.writeObjects(t.Context(), request))
	requireObjectReadable(t, f.root, clean.oid)
	requireObjectReadable(t, f.root, blocked.oid)
}

func TestSyncedObjectBatchNeverPublishesAfterItsLookupContextEnds(t *testing.T) {
	f := newLooseObjectFixture(t, transportObjectFormatSHA1)
	writer := f.writer(t)
	request := oneBlobWrite(objectPublicationCleanBlob)
	request.objects = append(request.objects, oneBlobWrite(objectPublicationBlockedBlob).objects[0])
	request.isSynced = true
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	originalLookup := writer.objects
	lookups := 0
	writer.objects = objectPublicationLookup(func(_ context.Context, oids []string) ([]string, error) {
		lookups++
		require.ElementsMatch(t, []string{request.objects[0].oid, request.objects[1].oid}, oids)
		cancel()
		return make([]string, len(oids)), nil
	})
	previous := f.objects(t)
	require.ErrorIs(t, writer.writeObjects(ctx, request), context.Canceled)
	require.Equal(t, 1, lookups)
	require.Equal(t, previous, f.objects(t))
	requireNoTemporaryObjects(t, writer.store.directory)

	writer.objects = originalLookup
	require.NoError(t, writer.writeObjects(t.Context(), request))
	requireObjectReadable(t, f.root, request.objects[0].oid)
	requireObjectReadable(t, f.root, request.objects[1].oid)
}

func TestLooseObjectLookupDoesNotMisclassifyDamagedFilesArrivingDuringTheCheck(t *testing.T) {
	for _, fault := range []string{objectPublicationLateGarbage, objectPublicationPathIssue} {
		t.Run(fault, func(t *testing.T) {
			f := newLooseObjectFixture(t, transportObjectFormatSHA1)
			writer := f.writer(t)
			request := oneBlobWrite(objectPublicationCleanBlob)
			oid := request.objects[0].oid
			path := writer.formatObjectPath(oid)
			fanout := filepath.Dir(path)
			originalLookup := writer.objects
			writer.objects = objectPublicationLookup(func(_ context.Context, oids []string) ([]string, error) {
				require.Equal(t, []string{oid}, oids)
				if fault == objectPublicationPathIssue {
					require.NoError(t, os.WriteFile(fanout, []byte(fault), 0o600))
				} else {
					writeLooseFile(t, writer.store.directory, oid, []byte(fault))
				}
				return []string{transportBlobKind}, nil
			})
			err := writer.writeObjects(t.Context(), request)
			require.ErrorIs(t, err, errObjectWriteLeftToGit)
			target := path
			if fault == objectPublicationPathIssue {
				require.ErrorIs(t, err, syscall.ENOTDIR)
				target = fanout
			}
			current, err := os.ReadFile(target)
			require.NoError(t, err)
			require.Equal(t, fault, string(current))
			requireNoTemporaryObjects(t, writer.store.directory)
			require.NoError(t, os.Remove(target))
			writer.objects = originalLookup
			require.NoError(t, writer.writeObjects(t.Context(), request))
			requireObjectReadable(t, f.root, oid)
		})
	}
}

func TestCacheRetainsTheOriginalWhenLooseObjectRepairCannotFlush(t *testing.T) {
	f := newLooseObjectFixture(t, transportObjectFormatSHA1)
	writer := f.writer(t)
	var logs bytes.Buffer
	writer.log = zerolog.New(&logs)
	writer.isDispensable = true
	request := oneBlobWrite(objectPublicationCleanBlob)
	request.objects = append(request.objects, oneBlobWrite(objectPublicationBlockedBlob).objects[0])
	request.isSynced = true
	first, second := request.objects[0].oid, request.objects[1].oid
	writeLooseFile(t, writer.store.directory, first, nil)
	require.NoError(t, os.MkdirAll(writer.formatObjectPath(second), 0o700))
	fault := errors.New(objectPublicationFlushError)
	writer.flush = func(*os.File) error { return fault }

	require.ErrorIs(t, writer.writeObjects(t.Context(), request), errObjectWriteLeftToGit)
	require.Contains(t, logs.String(), looseObjectUnheldFailedText)
	require.Contains(t, logs.String(), fault.Error())
	preserved, err := os.ReadFile(writer.formatObjectPath(first))
	require.NoError(t, err)
	require.Empty(t, preserved, "an unflushed replacement cannot replace the original")
	require.DirExists(t, writer.formatObjectPath(second))
	requireNoTemporaryObjects(t, writer.store.directory)

	require.NoError(t, os.Remove(writer.formatObjectPath(second)))
	writer.flush = (*os.File).Sync
	require.NoError(t, writer.writeObjects(t.Context(), request))
	requireObjectReadable(t, f.root, first)
	requireObjectReadable(t, f.root, second)
}

func TestLooseObjectBatchRejectsAnOwnedObjectOfTheWrongReferenceKind(t *testing.T) {
	f := newLooseObjectFixture(t, transportObjectFormatSHA1)
	writer := f.writer(t)
	request := oneBlobWrite(objectPublicationCleanBlob)
	oid := request.objects[0].oid
	previous := f.objects(t)
	request.trees = []string{oid}
	err := writer.writeObjects(t.Context(), request)
	require.ErrorIs(t, err, errObjectWriteLeftToGit)
	require.ErrorContains(t, err, oid)
	require.Equal(t, previous, f.objects(t))

	request.trees = []string{f.folder}
	request.parents = []string{oid}
	err = writer.writeObjects(t.Context(), request)
	require.ErrorIs(t, err, errObjectWriteLeftToGit)
	require.ErrorContains(t, err, oid)
	require.Equal(t, previous, f.objects(t))

	request.parents = []string{f.first}
	require.NoError(t, writer.writeObjects(t.Context(), request))
	requireObjectReadable(t, f.root, oid)
}
