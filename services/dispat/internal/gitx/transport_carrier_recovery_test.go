// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	carrierRecoveryPackLimit   = 1 << 20
	carrierRecoveryTagInner    = "release"
	carrierRecoveryTagOuter    = "channel"
	carrierRecoveryTruncation  = 2
	carrierRecoveryMissingByte = "f"
)

func TestTransportTagRestoreRequiresThePinnedTagAndCommit(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	inner := writeExactTag(t, f.root, carrierRecoveryTagInner, f.second, "commit")
	outer := writeExactTag(t, f.root, carrierRecoveryTagOuter, inner, "tag")
	destination := &LocalGitx{Dir: f.bare}
	before := runGit(t, f.bare, "for-each-ref")

	blob, size, err := destination.ImportTagAsBlobFrom(ctx, f.root, f.first, carrierRecoveryPackLimit)
	require.ErrorContains(t, err, fmt.Sprintf(pinnedObjectNotTagErrorFormat, f.first))
	require.Empty(t, blob)
	require.Zero(t, size)
	missing := strings.Repeat(carrierRecoveryMissingByte, len(f.first))
	blob, size, err = destination.ImportTagAsBlobFrom(ctx, f.root, missing, carrierRecoveryPackLimit)
	require.ErrorContains(t, err, fmt.Sprintf("pinned tag %s is unavailable", missing))
	require.Empty(t, blob)
	require.Zero(t, size)

	innerBlob, innerSize, err := destination.ImportTagAsBlobFrom(ctx, f.root, inner, carrierRecoveryPackLimit)
	require.NoError(t, err)
	outerBlob, outerSize, err := destination.ImportTagAsBlobFrom(ctx, f.root, outer, carrierRecoveryPackLimit)
	require.NoError(t, err)
	require.NotEqual(t, innerBlob, outerBlob)
	options := TagBlobRestoreOptions{BlobOID: outerBlob, TagOID: inner, PeeledOID: f.second, MaxBytes: outerSize}
	restored, err := destination.RestoreTagFromBlob(ctx, options)
	require.ErrorContains(t, err, restoredTagIdentityMismatchErrorText)
	require.Zero(t, restored)

	options.TagOID = outer
	restored, err = destination.RestoreTagFromBlob(ctx, options)
	require.ErrorContains(t, err, "restored tag target is unavailable")
	require.Zero(t, restored)
	require.Equal(t, inner, mustTagTarget(t, destination, outer))
	target, err := destination.PeelObject(ctx, outer)
	require.Error(t, err)
	require.Empty(t, target)

	require.NoError(t, destination.ImportObjectFrom(ctx, f.root, f.second, carrierRecoveryPackLimit))
	restored, err = destination.RestoreTagFromBlob(ctx, TagBlobRestoreOptions{
		BlobOID: innerBlob, TagOID: inner, PeeledOID: f.second, MaxBytes: innerSize})
	require.NoError(t, err)
	require.Equal(t, innerSize, restored)

	options.PeeledOID = f.first
	restored, err = destination.RestoreTagFromBlob(ctx, options)
	require.ErrorContains(t, err, restoredTagTargetMismatchErrorText)
	require.Zero(t, restored)
	options.PeeledOID = f.second
	restored, err = destination.RestoreTagFromBlob(ctx, options)
	require.NoError(t, err)
	require.Equal(t, outerSize, restored)
	require.Equal(t, f.second, mustPeel(t, destination, outer))
	require.Equal(t, before, runGit(t, f.bare, "for-each-ref"))
}

func TestTransportClosureRejectsTruncationWithoutInstallingObjects(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	destination := &LocalGitx{Dir: f.bare}
	before := runGit(t, f.bare, "for-each-ref")
	options := ObjectClosurePackImportOptions{SourceDir: f.root, MaxBytes: carrierRecoveryPackLimit}
	blob, size, err := destination.ImportObjectClosurePackAsBlob(ctx, options)
	require.ErrorContains(t, err, missingObjectClosureIncludeErrorText)
	require.Empty(t, blob)
	require.Zero(t, size)

	missing := strings.Repeat(carrierRecoveryMissingByte, len(f.first))
	options.IncludeOIDs = []string{f.second, missing}
	blob, size, err = destination.ImportObjectClosurePackAsBlob(ctx, options)
	require.ErrorContains(t, err, "invalid included object")
	require.ErrorContains(t, err, missing)
	require.Empty(t, blob)
	require.Zero(t, size)
	require.ErrorContains(t, destination.ImportObjectFrom(ctx, f.root, missing, carrierRecoveryPackLimit),
		"exact source object")

	options.IncludeOIDs = []string{f.second}
	blob, size, err = destination.ImportObjectClosurePackAsBlob(ctx, options)
	require.NoError(t, err)
	plumbing := NewPlumbing(destination)
	var pack bytes.Buffer
	plumbing.ReadBlob(ctx, blob, &pack, size)
	require.NoError(t, plumbing.Err())
	require.EqualValues(t, size, pack.Len())
	truncated := plumbing.HashObject(ctx, bytes.NewReader(pack.Bytes()[:pack.Len()/carrierRecoveryTruncation]))
	require.NoError(t, plumbing.Err())
	restored, err := destination.RestoreObjectClosurePackFromBlob(ctx, truncated, size)
	require.ErrorContains(t, err, "indexing restored object closure")
	require.Zero(t, restored)
	_, err = destination.ObjectType(ctx, f.first)
	require.Error(t, err)
	_, err = destination.ObjectType(ctx, f.second)
	require.Error(t, err)
	require.Equal(t, before, runGit(t, f.bare, "for-each-ref"))

	restored, err = destination.RestoreObjectClosurePackFromBlob(ctx, blob, size)
	require.NoError(t, err)
	require.Equal(t, size, restored)
	parents, err := destination.CommitParents(ctx, f.second)
	require.NoError(t, err)
	require.Equal(t, []string{f.first}, parents)
	require.Equal(t, before, runGit(t, f.bare, "for-each-ref"))
}
