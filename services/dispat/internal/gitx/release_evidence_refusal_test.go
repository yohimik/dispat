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

func TestPreparedReleaseRefusesMissingIdentities(t *testing.T) {
	fixture := newAtomicReleaseReceiptFixture(t)
	receipt := fixture.receipts[0]
	before := gitRefs(t, fixture.root, preparedRef(receipt.Tag), receipt.Ref(), "refs/tags/"+receipt.Tag)
	withoutObject := receipt
	withoutObject.Object = ""
	for _, tc := range []struct {
		name    string
		receipt Receipt
		head    string
		target  string
	}{
		{name: "receipt", receipt: withoutObject, head: fixture.head, target: fixture.head},
		{name: "branch head", receipt: receipt, head: "HEAD", target: fixture.head},
		{name: "tag target", receipt: receipt, head: fixture.head, target: "HEAD"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := fixture.git.PrepareRelease(t.Context(), tc.receipt, tc.head, tc.target)
			require.ErrorContains(t, err, "preparing "+receipt.Tag+": missing receipt or commit identity")
			require.Equal(t, before, gitRefs(t, fixture.root, preparedRef(receipt.Tag), receipt.Ref(), "refs/tags/"+receipt.Tag))
		})
	}
}

func TestPreparedReleaseKeepsMarkerWhenItsBlobIsUnavailable(t *testing.T) {
	fixture := newAtomicReleaseReceiptFixture(t)
	ctx := t.Context()
	receipt := fixture.receipts[0]
	ref := preparedRef(receipt.Tag)
	before := gitRefs(t, fixture.root, ref, receipt.Ref(), "refs/tags/"+receipt.Tag)
	oid := before[ref]
	require.Len(t, oid, len(fixture.head))
	blob := filepath.Join(fixture.root, ".git", "objects", oid[:2], oid[2:])
	backup := filepath.Join(t.TempDir(), "prepared-marker-object")
	require.NoError(t, os.Rename(blob, backup))

	marker, held, err := fixture.git.ReadPreparedRelease(ctx, receipt.Tag)
	require.ErrorContains(t, err, ref)
	require.False(t, held)
	require.Zero(t, marker)
	require.ErrorContains(t, fixture.git.PrepareRelease(ctx, receipt, fixture.head, fixture.head), ref)
	require.Equal(t, before, gitRefs(t, fixture.root, ref, receipt.Ref(), "refs/tags/"+receipt.Tag))

	require.NoError(t, os.Rename(backup, blob))
	require.NoError(t, fixture.git.PrepareRelease(ctx, receipt, fixture.head, fixture.head))
	marker, held, err = fixture.git.ReadPreparedRelease(ctx, receipt.Tag)
	require.NoError(t, err)
	require.True(t, held)
	require.Equal(t, PreparedRelease{ReceiptObject: receipt.Object, BranchHead: fixture.head, TagTarget: fixture.head}, marker)
}

func TestReleaseRecordPushCannotClaimAnUnreportedOrUnverifiableRef(t *testing.T) {
	fixture := newTransportFixture(t)
	ctx := t.Context()
	const tag = "core-v1.2.3"
	const ref = "refs/tags/" + tag
	require.Empty(t, runGit(t, fixture.bare, "for-each-ref"))
	outcomes, err := fixture.git.PushReleaseRefs(ctx, fixture.bare, []ReleaseRef{{Name: tag}})
	require.ErrorContains(t, err, "pushing "+ref)
	require.Empty(t, outcomes)
	require.Empty(t, runGit(t, fixture.bare, "for-each-ref"))

	runGit(t, fixture.root, "push", "-q", fixture.bare, fixture.first+":"+ref)
	before := runGit(t, fixture.bare, "for-each-ref")
	outcomes, err = fixture.git.PushReleaseRefs(ctx, fixture.bare, []ReleaseRef{{Name: tag, Object: fixture.second}})
	require.ErrorContains(t, err, "reading the commit of the local tag "+tag)
	require.Empty(t, outcomes)
	require.Equal(t, before, runGit(t, fixture.bare, "for-each-ref"))
	require.Equal(t, fixture.first, fixture.remoteOID(t, ref))
}

func TestAtomicReleaseRejectsUnreadableHeadAndInvalidTag(t *testing.T) {
	fixture := newAtomicReleaseReceiptFixture(t)
	before := gitRefs(t, fixture.bare, fixture.publicationRefs()...)
	headObject := filepath.Join(fixture.root, ".git", "objects", fixture.head[:2], fixture.head[2:])
	parked := filepath.Join(t.TempDir(), "head-object")
	require.NoError(t, os.Rename(headObject, parked))
	branch, err := fixture.git.CurrentBranch(t.Context())
	require.NoError(t, err)
	require.Equal(t, fixture.branch, branch)
	_, headErr := fixture.git.HeadSHA(t.Context())
	require.ErrorContains(t, headErr, "HEAD^{commit}")
	report, err := fixture.git.PushWithReceipts(t.Context(), fixture.bare, fixture.tags, fixture.receipts)
	require.ErrorContains(t, err, "HEAD^{commit}")
	require.Zero(t, report)
	require.Equal(t, before, gitRefs(t, fixture.bare, fixture.publicationRefs()...))
	require.NoError(t, os.Rename(parked, headObject))

	tags := append([]ReleaseRef(nil), fixture.tags...)
	receipts := append([]Receipt(nil), fixture.receipts...)
	const invalid = "core..v1.2.3"
	tags[0].Name = invalid
	receipts[0].Tag = invalid
	report, err = fixture.git.PushWithReceipts(t.Context(), fixture.bare, tags, receipts)
	require.ErrorContains(t, err, "a ref name may not contain")
	require.ErrorContains(t, err, "'..'")
	require.Zero(t, report)
	require.Equal(t, before, gitRefs(t, fixture.bare, fixture.publicationRefs()...))
}

func TestReceiptWriteNeedsTheConfiguredCommitterIdentity(t *testing.T) {
	fixture := newAtomicReleaseReceiptFixture(t)
	ctx := t.Context()
	receipt := fixture.receipts[0]
	require.NoError(t, fixture.git.DeleteReceipt(ctx, "", receipt))
	receipt.Object = ""
	before := runGit(t, fixture.root, "for-each-ref", ReceiptRefPrefix)
	t.Run("empty committer name", func(t *testing.T) {
		t.Setenv("GIT_COMMITTER_NAME", "")
		result, err := fixture.git.WriteReceipt(t.Context(), receipt)
		require.ErrorContains(t, err, "reading the identity a receipt is written under")
		require.Zero(t, result)
		require.Equal(t, before, runGit(t, fixture.root, "for-each-ref", ReceiptRefPrefix))
	})
	result, err := fixture.git.WriteReceipt(ctx, receipt)
	require.NoError(t, err)
	require.Equal(t, receipt.Commit, result.Commit)
	require.Equal(t, result.Object, strings.TrimSpace(runGit(t, fixture.root, "rev-parse", receipt.Ref())))
}
