// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const closureRefusalBudget = 1 << 20

func TestObjectClosureRequestsRefuseUnavailableObjectsWithoutRefs(t *testing.T) {
	fixture := newTransportFixture(t)
	ctx := t.Context()
	destination := &LocalGitx{Dir: fixture.bare}
	const invalidID = "release"
	missing := strings.Repeat("0", len(fixture.second))

	for _, tc := range []struct {
		name    string
		options ObjectClosurePackImportOptions
		message string
	}{
		{name: "missing source", options: ObjectClosurePackImportOptions{IncludeOIDs: []string{fixture.second}, MaxBytes: closureRefusalBudget}, message: "invalid object closure request"},
		{name: "unknown included commit", options: ObjectClosurePackImportOptions{SourceDir: fixture.root, IncludeOIDs: []string{missing}, MaxBytes: closureRefusalBudget}, message: "invalid included object closure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oid, size, err := destination.ImportObjectClosurePackAsBlob(t.Context(), tc.options)
			require.ErrorContains(t, err, tc.message)
			require.Empty(t, oid)
			require.Zero(t, size)
		})
	}
	require.ErrorContains(t, destination.ImportObjectFrom(ctx, fixture.root, invalidID, closureRefusalBudget), "invalid exact object import")
	require.ErrorContains(t, destination.ImportObjectFrom(ctx, fixture.root, missing, closureRefusalBudget), "exact source object unavailable")
	require.ErrorContains(t, destination.ImportCommitFrom(ctx, ".", fixture.second), "source repository path must be absolute")
	require.Empty(t, runGit(t, fixture.bare, "for-each-ref"))

	require.NoError(t, destination.ImportObjectFrom(ctx, fixture.root, fixture.second, closureRefusalBudget))
	require.Equal(t, "commit", mustObjectType(t, destination, fixture.second))
	require.Empty(t, runGit(t, fixture.bare, "for-each-ref"))
}

func TestObjectClosureRestoreRefusesMissingAndDamagedPackBlobs(t *testing.T) {
	fixture := newTransportFixture(t)
	ctx := t.Context()
	destination := &LocalGitx{Dir: fixture.bare}
	plumbing := NewPlumbing(destination)
	damaged := plumbing.HashObject(ctx, strings.NewReader("truncated pack contents"))
	require.NoError(t, plumbing.Err())
	missing := strings.Repeat("0", len(fixture.second))

	for _, tc := range []struct {
		name    string
		blob    string
		message string
	}{
		{name: "ref instead of exact object", blob: "refs/tags/release", message: "invalid object closure restoration"},
		{name: "unavailable blob", blob: missing, message: "reading object closure blob"},
		{name: "damaged pack", blob: damaged, message: "indexing restored object closure"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			size, err := destination.RestoreObjectClosurePackFromBlob(t.Context(), tc.blob, closureRefusalBudget)
			require.ErrorContains(t, err, tc.message)
			require.Zero(t, size)
			require.Empty(t, runGit(t, fixture.bare, "for-each-ref"))
		})
	}
	pack, produced, err := destination.ImportObjectClosurePackAsBlob(ctx, ObjectClosurePackImportOptions{
		SourceDir: fixture.root, IncludeOIDs: []string{fixture.second}, MaxBytes: closureRefusalBudget,
	})
	require.NoError(t, err)
	restored, err := destination.RestoreObjectClosurePackFromBlob(ctx, pack, closureRefusalBudget)
	require.NoError(t, err)
	require.Equal(t, produced, restored)
	require.Equal(t, "commit", mustObjectType(t, destination, fixture.second))
	require.Empty(t, runGit(t, fixture.bare, "for-each-ref"))
}

func TestTagClosureReadsOnlyTheEncodedImmediateTarget(t *testing.T) {
	fixture := newTransportFixture(t)
	ctx := t.Context()
	const name = "unavailable-target"
	target := strings.Repeat("8", len(fixture.second))
	path := filepath.Join(t.TempDir(), "tag-object")
	content := "object " + target + "\ntype commit\ntag " + name + "\n\ncarried before its target\n"
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	tag := strings.TrimSpace(runGit(t, fixture.root, "hash-object", "--literally", "-t", "tag", "-w", path))

	immediate, err := fixture.git.TagTarget(ctx, tag)
	require.NoError(t, err)
	require.Equal(t, target, immediate)
	peeled, err := fixture.git.PeelObject(ctx, tag)
	require.ErrorContains(t, err, "reading type of "+target)
	require.Empty(t, peeled)

	badContent := "object " + target[:12] + "\ntype commit\ntag " + name + "\n\ninvalid abbreviated target\n"
	require.NoError(t, os.WriteFile(path, []byte(badContent), 0o600))
	badTag := strings.TrimSpace(runGit(t, fixture.root, "hash-object", "--literally", "-t", "tag", "-w", path))
	immediate, err = fixture.git.TagTarget(ctx, badTag)
	require.ErrorContains(t, err, "invalid immediate target")
	require.Empty(t, immediate)
	peeled, err = fixture.git.PeelObject(ctx, badTag)
	require.ErrorContains(t, err, "invalid immediate target")
	require.Empty(t, peeled)
}

func TestPinnedTagRestorationRejectsMissingCarrierWithoutMovingTags(t *testing.T) {
	fixture := newTransportFixture(t)
	ctx := t.Context()
	destination := &LocalGitx{Dir: fixture.bare}
	const tagName = "pinned-release"
	tag := writeExactTag(t, fixture.root, tagName, fixture.second, "commit")
	missing := strings.Repeat("0", len(tag))

	blob, size, err := destination.ImportTagAsBlobFrom(ctx, "", tag, closureRefusalBudget)
	require.ErrorContains(t, err, "invalid annotated tag import")
	require.Empty(t, blob)
	require.Zero(t, size)
	size, err = destination.RestoreTagFromBlob(ctx, TagBlobRestoreOptions{
		BlobOID: "refs/tags/" + tagName, TagOID: tag, PeeledOID: fixture.second, MaxBytes: closureRefusalBudget,
	})
	require.ErrorContains(t, err, "invalid pinned tag restoration")
	require.Zero(t, size)
	size, err = destination.RestoreTagFromBlob(ctx, TagBlobRestoreOptions{
		BlobOID: missing, TagOID: tag, PeeledOID: fixture.second, MaxBytes: closureRefusalBudget,
	})
	require.ErrorContains(t, err, "reading restored tag blob")
	require.Zero(t, size)
	require.Empty(t, runGit(t, fixture.bare, "for-each-ref"))

	require.NoError(t, destination.ImportCommitFrom(ctx, fixture.root, fixture.second))
	blob, produced, err := destination.ImportTagAsBlobFrom(ctx, fixture.root, tag, closureRefusalBudget)
	require.NoError(t, err)
	restored, err := destination.RestoreTagFromBlob(ctx, TagBlobRestoreOptions{
		BlobOID: blob, TagOID: tag, PeeledOID: fixture.second, MaxBytes: closureRefusalBudget,
	})
	require.NoError(t, err)
	require.Equal(t, produced, restored)
	require.Equal(t, fixture.second, mustPeel(t, destination, tag))
	require.Empty(t, runGit(t, fixture.bare, "for-each-ref"))
}
