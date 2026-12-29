// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

func TestReleasePreparedRetryKeepsItsTagTargetAcrossRemoteBranchAdvance(t *testing.T) {
	fixture, app, rel := newDurableRecoveryApp(t, true)
	planned := fixture.git("rev-parse", "HEAD")
	receipt := writeRecoveryReceipt(t, fixture, rel, planned)
	remoteHead := fixture.commitEmpty("fix: another release's independent branch update")
	fixture.git("push", "-q", fixture.store.remote, "HEAD")
	fixture.git("reset", "--hard", planned)
	preparedHead := fixture.commitEmpty("chore: prepare exported publication")
	require.NoError(t, app.git.PrepareRelease(t.Context(), receipt, preparedHead, preparedHead))
	fixture.git("tag", "-a", "-m", "release", receipt.Tag, preparedHead)
	tagRef := "refs/tags/" + receipt.Tag
	tagObject := fixture.git("rev-parse", tagRef)

	isResumed, err := app.resumePreparedReleases(t.Context(), fixture.store.remote, preparedHead, []gitx.Receipt{receipt})
	require.NoError(t, err)
	require.True(t, isResumed)
	require.Equal(t, preparedHead+" "+remoteHead, recordGit(t, fixture.bare, "show", "-s", "--format=%P", recoveryBranchRef))
	require.Equal(t, preparedHead, recordGit(t, fixture.bare, "rev-parse", tagRef+"^{commit}"))
	require.Equal(t, tagObject, recordGit(t, fixture.bare, "rev-parse", tagRef))
	require.Empty(t, recordGit(t, fixture.bare, "for-each-ref", gitx.ReceiptRefPrefix))
	require.Empty(t, fixture.git("for-each-ref", "refs/dispat"))
}
