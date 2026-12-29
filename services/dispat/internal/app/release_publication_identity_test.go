// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestReleaseReceiptNeverReplacesAnEarlierPublicationIdentity(t *testing.T) {
	fixture, app, rel := newDurableRecoveryApp(t, true)
	planned := fixture.git("rev-parse", "HEAD")
	head := fixture.commitEmpty("fix: commit exported by publication")
	recorder := app.newDurableRecorder().(*durableRecorder)
	ctx := t.Context()

	invalid := pinnedRelease(rel, "refs/heads/no-such-export")
	err := recorder.RecordDurably(ctx, invalid)
	require.ErrorIs(t, err, release.ErrRecordNotPushed)
	require.ErrorContains(t, err, "resolving the exported tag target")
	require.Empty(t, fixture.git("for-each-ref", "refs/dispat", "refs/tags"))
	require.Empty(t, recordGit(t, fixture.bare, "for-each-ref", "refs/dispat", "refs/tags"))

	valid := pinnedRelease(rel, "HEAD")
	recorder.remote = filepath.Join(fixture.bare, "unavailable")
	err = recorder.RecordDurably(ctx, valid)
	require.ErrorIs(t, err, release.ErrRecordNotPushed)
	require.ErrorContains(t, err, "pushing the receipt for "+rel.TagName())
	require.Empty(t, recordGit(t, fixture.bare, "for-each-ref", "refs/dispat", "refs/tags"))
	first, isHeld := app.receipts.findHeld(rel.TagName())
	require.True(t, isHeld)
	require.Equal(t, head, first.Commit)
	require.Equal(t, head, first.ExportedCommit)
	require.Equal(t, planned, first.PlannedHead)

	recorder.remote = fixture.store.remote
	require.NoError(t, recorder.RecordDurably(ctx, valid))
	require.Equal(t, first.Object, recordGit(t, fixture.bare, "rev-parse", first.Ref()))
	localBefore, remoteBefore := recoveryRefs(t, fixture.root), recoveryRefs(t, fixture.bare)
	err = recorder.RecordDurably(ctx, pinnedRelease(rel, planned))
	require.ErrorIs(t, err, release.ErrRecordNotPushed)
	require.ErrorContains(t, err, "already records a different publication identity")
	require.Equal(t, localBefore, recoveryRefs(t, fixture.root))
	require.Equal(t, remoteBefore, recoveryRefs(t, fixture.bare))
}

func TestReleaseReceiptConflictOnRemoteKeepsBothPublicationIdentities(t *testing.T) {
	fixture, app, rel := newDurableRecoveryApp(t, true)
	planned := fixture.git("rev-parse", "HEAD")
	remoteReceipt := writeRecoveryReceipt(t, fixture, rel, planned)
	require.NoError(t, fixture.store.git.DeleteReceipt(t.Context(), "", remoteReceipt))
	head := fixture.commitEmpty("fix: independent publication export")
	before := recoveryRefs(t, fixture.bare)

	err := app.newDurableRecorder().RecordDurably(t.Context(), pinnedRelease(rel, "HEAD"))
	require.ErrorIs(t, err, release.ErrTagAtOtherCommit)
	require.ErrorContains(t, err, "a receipt for "+rel.TagName())
	local, isHeld := app.receipts.findHeld(rel.TagName())
	require.True(t, isHeld)
	require.Equal(t, head, local.ExportedCommit)
	require.NotEqual(t, remoteReceipt.Object, local.Object)
	require.Equal(t, local.Object, fixture.git("rev-parse", local.Ref()))
	require.Equal(t, remoteReceipt.Object, recordGit(t, fixture.bare, "rev-parse", remoteReceipt.Ref()))
	require.Equal(t, before, recoveryRefs(t, fixture.bare))
	require.Empty(t, fixture.git("for-each-ref", "refs/tags", recoveryPreparedRefPrefix))
	require.Empty(t, recordGit(t, fixture.bare, "for-each-ref", "refs/tags", recoveryPreparedRefPrefix))
	require.Equal(t, gitx.ReceiptRefPrefix+rel.TagName(), local.Ref())
}
