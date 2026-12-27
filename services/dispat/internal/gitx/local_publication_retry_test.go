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

func TestAtomicPublicationRetainsReceiptsWhenItsLocalInputsCannotBeRead(t *testing.T) {
	f := newAtomicReleaseReceiptFixture(t)
	ctx := t.Context()
	refs := f.publicationRefs()
	remoteBefore := gitRefs(t, f.bare, refs...)
	localBefore := gitRefs(t, f.root, refs...)

	report, err := f.git.PushWithReceipts(ctx, f.bare, f.tags, nil)
	require.ErrorContains(t, err, "release has no publication receipts")
	require.Zero(t, report)

	require.NoError(t, f.git.CheckoutDetached(ctx, f.head))
	report, err = f.git.PushWithReceipts(ctx, f.bare, f.tags, f.receipts)
	require.ErrorContains(t, err, "needs a checked-out branch")
	require.Zero(t, report)
	runGit(t, f.root, "checkout", "-q", f.branch)

	runGit(t, f.root, "update-ref", "-d", refs[2], f.tagObjects[1])
	report, err = f.git.PushWithReceipts(ctx, f.bare, f.tags, f.receipts)
	require.Error(t, err)
	require.ErrorContains(t, err, f.tags[1].Name)
	require.Zero(t, report)
	require.Equal(t, remoteBefore, gitRefs(t, f.bare, refs...))
	runGit(t, f.root, "update-ref", refs[2], f.tagObjects[1])

	offline := f.bare + ".offline"
	require.NoError(t, os.Rename(f.bare, offline))
	t.Cleanup(func() {
		if _, err := os.Stat(offline); err == nil {
			require.NoError(t, os.Rename(offline, f.bare))
		}
	})
	report, err = f.git.PushWithReceipts(ctx, f.bare, f.tags, f.receipts)
	require.ErrorContains(t, err, "before atomic push")
	require.Zero(t, report)
	require.Equal(t, localBefore, gitRefs(t, f.root, refs...))
	require.Equal(t, remoteBefore, gitRefs(t, offline, refs...))
	require.NoError(t, os.Rename(offline, f.bare))

	report, err = f.git.PushWithReceipts(ctx, f.bare, f.tags, f.receipts)
	require.NoError(t, err)
	require.Zero(t, report)
	require.Equal(t, map[string]string{refs[0]: f.head, refs[1]: f.tagObjects[0], refs[2]: f.tagObjects[1]},
		gitRefs(t, f.bare, refs...))
}

func TestReceiptCreationDistinguishesARefFromItsNestedNeighbor(t *testing.T) {
	root, git := initRepo(t)
	ctx := t.Context()
	head := revParseHead(t, root)
	exact := Receipt{Tag: "core@1.2.0", Package: "core", Version: "1.2.0", Commit: head}
	nested := exact
	nested.Tag += "/later-import"
	nested.Version = "1.3.0"
	retained, err := git.WriteReceipt(ctx, nested)
	require.NoError(t, err)
	lookup, found, err := git.findReceipt(ctx, exact.Ref())
	require.NoError(t, err)
	require.False(t, found)
	require.Zero(t, lookup)

	got, err := git.WriteReceipt(ctx, exact)
	require.ErrorContains(t, err, "storing the receipt for "+exact.Tag)
	require.Zero(t, got)
	require.Equal(t, map[string]string{nested.Ref(): retained.Object}, gitRefs(t, root, exact.Ref(), nested.Ref()))

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	listed, err := git.Receipts(cancelled)
	require.ErrorContains(t, err, "listing receipts")
	require.ErrorContains(t, err, context.Canceled.Error())
	require.Empty(t, listed)
	got, err = git.WriteReceipt(cancelled, exact)
	require.ErrorContains(t, err, "listing receipts")
	require.Zero(t, got)
	require.NoError(t, git.DeleteReceipt(ctx, "", retained))
	got, err = git.WriteReceipt(ctx, exact)
	require.NoError(t, err)
	require.Equal(t, exact.Tag, got.Tag)
	listed, err = git.Receipts(ctx)
	require.NoError(t, err)
	require.Equal(t, []Receipt{got}, listed)
}

func TestReceiptPushCanRetryAfterTheLocalBareRemoteReturns(t *testing.T) {
	root, git := initRepo(t)
	bare := addBareRemote(t, root)
	ctx := t.Context()
	receipt, err := git.WriteReceipt(ctx, Receipt{Tag: "core@2.0.0", Package: "core",
		Version: "2.0.0", Commit: revParseHead(t, root)})
	require.NoError(t, err)
	missing := filepath.Join(t.TempDir(), "not-cloned.git")
	result, err := git.PushReceipt(ctx, missing, receipt)
	require.ErrorContains(t, err, receipt.Ref())
	require.Zero(t, result)
	require.Equal(t, map[string]string{receipt.Ref(): receipt.Object}, gitRefs(t, root, receipt.Ref()))
	require.Empty(t, gitRefs(t, bare, receipt.Ref()))

	result, err = git.PushReceipt(ctx, bare, receipt)
	require.NoError(t, err)
	require.Equal(t, RefCreated, result.Result)
	require.Equal(t, receipt.Object, gitRefs(t, bare, receipt.Ref())[receipt.Ref()])
	require.NoError(t, git.DeleteReceipt(ctx, bare, receipt))
	require.Empty(t, gitRefs(t, bare, receipt.Ref()))
	require.Empty(t, gitRefs(t, root, receipt.Ref()))
}

func TestPreparedReleaseAndTagReadsRecoverAfterInterruptedLocalLookup(t *testing.T) {
	f := newAtomicReleaseReceiptFixture(t)
	ctx := t.Context()
	tag, receipt := f.tags[0].Name, f.receipts[0]
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	err := f.git.PrepareRelease(cancelled, receipt, f.head, f.head)
	require.ErrorContains(t, err, context.Canceled.Error())
	marker, found, err := f.git.ReadPreparedRelease(cancelled, tag)
	require.ErrorContains(t, err, context.Canceled.Error())
	require.False(t, found)
	require.Zero(t, marker)

	empty, err := f.git.TagMessage(cancelled, tag)
	require.ErrorContains(t, err, "reading local tag")
	require.Empty(t, empty)
	require.Error(t, f.git.PrepareRelease(ctx, Receipt{Tag: "bad..version", Object: receipt.Object}, f.head, f.head))
	marker, found, err = f.git.ReadPreparedRelease(ctx, "bad..version")
	require.Error(t, err)
	require.False(t, found)
	require.Zero(t, marker)
	empty, err = f.git.TagMessage(ctx, "bad..version")
	require.ErrorContains(t, err, "invalid local tag name")
	require.Empty(t, empty)

	require.NoError(t, f.git.PrepareRelease(ctx, receipt, f.head, f.head))
	marker, found, err = f.git.ReadPreparedRelease(ctx, tag)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, PreparedRelease{ReceiptObject: receipt.Object, BranchHead: f.head, TagTarget: f.head}, marker)
	message, err := f.git.TagMessage(ctx, tag)
	require.NoError(t, err)
	require.Contains(t, message, "release "+tag)
}
