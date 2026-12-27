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

const (
	stagingRecoveryTag      = "release"
	stagingRecoveryTempVar  = "TMPDIR"
	stagingRecoveryMissing  = "staging-directory-absent"
	stagingRecoverySymbolic = "HEAD"
	stagingRecoveryCommit   = "assignment"
)

func TestTransportCarriersResumeWhenTheirStagingDirectoryReturns(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	staging := t.TempDir()
	store := &LocalGitx{Dir: f.bare}
	tag := writeExactTag(t, f.root, stagingRecoveryTag, f.second, "commit")
	tagBlob, tagSize, err := store.ImportTagAsBlobFrom(ctx, f.root, tag, transportWorktreeObjectLimit)
	require.NoError(t, err)
	packOptions := ObjectClosurePackImportOptions{SourceDir: f.root, IncludeOIDs: []string{f.second},
		MaxBytes: transportWorktreeObjectLimit}
	packBlob, packSize, err := store.ImportObjectClosurePackAsBlob(ctx, packOptions)
	require.NoError(t, err)
	tagOptions := TagBlobRestoreOptions{BlobOID: tagBlob, TagOID: tag, PeeledOID: f.second, MaxBytes: tagSize}

	t.Setenv(stagingRecoveryTempVar, filepath.Join(staging, stagingRecoveryMissing))
	blob, n, err := store.ImportTagAsBlobFrom(ctx, f.root, tag, transportWorktreeObjectLimit)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.ErrorContains(t, err, stagingRecoveryMissing)
	require.Empty(t, blob)
	require.Zero(t, n)
	n, err = store.RestoreTagFromBlob(ctx, tagOptions)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.ErrorContains(t, err, stagingRecoveryMissing)
	require.Zero(t, n)
	blob, n, err = store.ImportObjectClosurePackAsBlob(ctx, packOptions)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.ErrorContains(t, err, stagingRecoveryMissing)
	require.Empty(t, blob)
	require.Zero(t, n)
	n, err = store.RestoreObjectClosurePackFromBlob(ctx, packBlob, packSize)
	require.ErrorIs(t, err, os.ErrNotExist)
	require.ErrorContains(t, err, stagingRecoveryMissing)
	require.Zero(t, n)
	_, err = store.ObjectType(ctx, tag)
	require.Error(t, err, "staging failure did not install the tag")
	_, err = store.ObjectType(ctx, f.second)
	require.Error(t, err, "staging failure did not index the source closure")

	t.Setenv(stagingRecoveryTempVar, staging)
	blob, n, err = store.ImportTagAsBlobFrom(ctx, f.root, tag, transportWorktreeObjectLimit)
	require.NoError(t, err)
	require.Equal(t, tagBlob, blob)
	require.Equal(t, tagSize, n)
	n, err = store.RestoreObjectClosurePackFromBlob(ctx, packBlob, packSize)
	require.NoError(t, err)
	require.Equal(t, packSize, n)
	n, err = store.RestoreTagFromBlob(ctx, tagOptions)
	require.NoError(t, err)
	require.Equal(t, tagSize, n)
	require.Equal(t, f.second, mustPeel(t, store, tag))
	require.Empty(t, runGit(t, f.bare, "for-each-ref"))
	entries, err := os.ReadDir(staging)
	require.NoError(t, err)
	require.Empty(t, entries, "carrier staging files are removed after the exact retry")
}

func TestTransportCarriedCommitRequiresLiteralTreeAndParentIdentities(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	tree := strings.TrimSpace(runGit(t, f.root, "rev-parse", "HEAD^{tree}"))
	refs := runGit(t, f.root, "for-each-ref")
	tests := []struct {
		name, tree, parent, diagnostic string
	}{
		{name: "tree ref expression", tree: "HEAD^{tree}", parent: f.second, diagnostic: "invalid transport tree object id"},
		{name: "symbolic parent", tree: tree, parent: stagingRecoverySymbolic, diagnostic: "invalid transport parent object id"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			p := NewPlumbing(f.git)
			oid := p.CommitTreeCarried(ctx, tc.tree, []string{tc.parent}, stagingRecoveryCommit)
			require.Empty(t, oid)
			require.ErrorContains(t, p.Err(), tc.diagnostic)
			require.Equal(t, refs, runGit(t, f.root, "for-each-ref"))
		})
	}
	p := NewPlumbing(f.git)
	commit := p.CommitTreeCarried(ctx, tree, []string{f.second, f.first}, stagingRecoveryCommit)
	require.NoError(t, p.Err())
	parents, err := f.git.CommitParents(ctx, commit)
	require.NoError(t, err)
	require.Equal(t, []string{f.second, f.first}, parents)
	require.Equal(t, refs, runGit(t, f.root, "for-each-ref"))
}

func TestTransportPackRejectsUnresolvedIdentitiesBeforeStreaming(t *testing.T) {
	f := newTransportFixture(t)
	ctx := t.Context()
	tag := writeExactTag(t, f.root, stagingRecoveryTag, f.second, "commit")
	store := &LocalGitx{Dir: f.bare}
	var delta bytes.Buffer
	require.ErrorContains(t, f.git.ExportCommitPackSince(ctx, CommitPackDeltaOptions{
		CommitOID: stagingRecoverySymbolic, BaseOID: f.first, Writer: &delta}), invalidResultCommitIDErrorText)
	require.Empty(t, delta.Bytes())
	require.ErrorContains(t, f.git.ExportCommitPackSince(ctx, CommitPackDeltaOptions{
		CommitOID: f.second, BaseOID: stagingRecoverySymbolic, Writer: &delta}), resultPackInvalidBaseErrorText)
	require.Empty(t, delta.Bytes())
	require.ErrorContains(t, f.git.ExportCommitPack(ctx, stagingRecoverySymbolic, &delta), invalidResultCommitIDErrorText)
	require.ErrorIs(t, f.git.ExportCommitPack(ctx, tag, &delta), ErrCommitNotOnRef)
	require.Empty(t, delta.Bytes(), "an exact tag is not the requested commit")
	require.NoError(t, f.git.ExportCommitPack(ctx, f.first, &delta))
	data := bytes.NewReader(delta.Bytes())
	require.ErrorContains(t, store.ImportCommitPack(ctx, stagingRecoverySymbolic, data, int64(delta.Len())), invalidPackedResultBoundErrorText)
	require.Equal(t, delta.Len(), data.Len(), "an invalid identity is refused before consuming the pack")
	require.NoError(t, store.ImportCommitPack(ctx, f.first, data, int64(delta.Len())))
	require.Equal(t, "commit", mustObjectType(t, store, f.first))
	require.Empty(t, runGit(t, f.bare, "for-each-ref"))
}
