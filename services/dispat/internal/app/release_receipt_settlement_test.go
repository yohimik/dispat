// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestReleaseReceiptCleanupFallsBackWithoutConsumingConflictingRecord(t *testing.T) {
	const competingPackage = "competing"
	fixture, app, original := newDurableRecoveryApp(t, true)
	planned := fixture.git("rev-parse", "HEAD")
	other := fixture.commitEmpty("fix: associated with a competing version")
	fixture.git("push", "-q", fixture.store.remote, "HEAD")
	var releases []*plan.Release
	current := make(map[string]gitx.Receipt)
	for _, packageName := range []string{original.Pkg.Name, recoveryPeerPackage, competingPackage} {
		pkg := *original.Pkg
		pkg.Name = packageName
		rel := *original
		rel.Pkg = &pkg
		receipt := writeRecoveryReceipt(t, fixture, &rel, planned)
		require.NoError(t, app.git.PrepareRelease(t.Context(), receipt, planned, planned))
		app.receipts.remember(receipt)
		target := planned
		if packageName == competingPackage {
			target = other
		}
		recordGit(t, fixture.bare, "tag", receipt.Tag, target)
		current[packageName] = receipt
		releases = append(releases, &rel)
	}
	recordGit(t, fixture.bare, "config", "receive.advertiseAtomic", "false")
	var logs bytes.Buffer
	app.log = zerolog.New(&logs)
	conflict := current[competingPackage]

	app.consumeReceipts(t.Context(), fixture.store.remote, releases, gitx.PushReport{Conflicts: []gitx.RefOutcome{
		{Name: conflict.Tag, Commit: other, Result: gitx.RefAtOtherCommit},
	}})

	require.Contains(t, logs.String(), "the receipts were not removed together; removing them one at a time")
	require.Equal(t, conflict.Ref(), fixture.git("for-each-ref", "--format=%(refname)", gitx.ReceiptRefPrefix))
	require.Equal(t, conflict.Ref(), recordGit(t, fixture.bare, "for-each-ref", "--format=%(refname)", gitx.ReceiptRefPrefix))
	require.Equal(t, recoveryPreparedRefPrefix+conflict.Tag, fixture.git("for-each-ref", "--format=%(refname)", recoveryPreparedRefPrefix))
	require.Equal(t, other, recordGit(t, fixture.bare, "rev-parse", "refs/tags/"+conflict.Tag))
	for _, rel := range releases {
		receipt, isHeld := app.receipts.findHeld(rel.TagName())
		if rel.Pkg.Name == competingPackage {
			require.True(t, isHeld)
			require.Equal(t, conflict, receipt)
			continue
		}
		require.False(t, isHeld)
		require.Equal(t, planned, recordGit(t, fixture.bare, "rev-parse", "refs/tags/"+rel.TagName()))
	}
}

func TestReleaseRecoversOnlyFromMatchingRemoteReceiptEvidence(t *testing.T) {
	fixture, app, rel := newDurableRecoveryApp(t, true)
	planned := fixture.git("rev-parse", "HEAD")
	head := fixture.commitEmpty("chore: record release")
	remote := fixture.store.remote

	isPrepared, err := app.hasPreparedRemoteReceipt(t.Context(), remote)
	require.NoError(t, err)
	require.False(t, isPrepared)
	receipt := writeRecoveryReceipt(t, fixture, rel, planned)
	isPrepared, err = app.hasPreparedRemoteReceipt(t.Context(), remote)
	require.NoError(t, err)
	require.False(t, isPrepared, "remote receipt alone cannot attest local preparation")

	otherReceipt := receipt
	otherReceipt.Object = planned
	require.NoError(t, app.git.PrepareRelease(t.Context(), otherReceipt, head, head))
	isPrepared, err = app.hasPreparedRemoteReceipt(t.Context(), remote)
	require.NoError(t, err)
	require.False(t, isPrepared)
	require.Equal(t, receipt.Object, recordGit(t, fixture.bare, "rev-parse", receipt.Ref()))

	require.NoError(t, app.git.DeletePreparedRelease(t.Context(), receipt.Tag))
	require.NoError(t, app.git.PrepareRelease(t.Context(), receipt, head, head))
	isPrepared, err = app.hasPreparedRemoteReceipt(t.Context(), remote)
	require.NoError(t, err)
	require.True(t, isPrepared)

	localBefore, remoteBefore := recoveryRefs(t, fixture.root), recoveryRefs(t, fixture.bare)
	isPrepared, err = app.hasPreparedRemoteReceipt(t.Context(), filepath.Join(fixture.bare, "unavailable"))
	require.ErrorContains(t, err, "fetching the receipts")
	require.False(t, isPrepared)
	require.Equal(t, localBefore, recoveryRefs(t, fixture.root))
	require.Equal(t, remoteBefore, recoveryRefs(t, fixture.bare))
}

func TestReleaseFallbackRecordStopsOnCompetingRemoteTag(t *testing.T) {
	for _, isConflicting := range []bool{true, false} {
		name := "original target accepted"
		if isConflicting {
			name = "competing remote tag keeps receipt"
		}
		t.Run(name, func(t *testing.T) {
			fixture, app, rel := newDurableRecoveryApp(t, true)
			planned := fixture.git("rev-parse", "HEAD")
			receipt := writeRecoveryReceipt(t, fixture, rel, planned)
			later := fixture.commitEmpty("fix: unrelated later commit")
			fixture.git("push", "-q", fixture.store.remote, "HEAD")
			if isConflicting {
				recordGit(t, fixture.bare, "tag", receipt.Tag, later)
			}
			remoteBefore := recoveryRefs(t, fixture.bare)
			replanErr := errors.New("replan refused after recovered publication")
			replanned := false
			replan := func(context.Context, ReleaseOptions) (*plan.Plan, error) {
				replanned = true
				require.Equal(t, planned, recordGit(t, fixture.bare, "rev-parse", "refs/tags/"+receipt.Tag+"^{commit}"))
				require.Empty(t, recordGit(t, fixture.bare, "for-each-ref", gitx.ReceiptRefPrefix))
				return nil, replanErr
			}
			computed, err := app.settleReceipts(t.Context(), ReleaseOptions{}, &plan.Plan{}, replan)
			require.Nil(t, computed)
			require.Equal(t, planned, fixture.git("rev-parse", "refs/tags/"+receipt.Tag+"^{commit}"))
			if isConflicting {
				require.ErrorContains(t, err, "recording "+receipt.Tag+" from its receipt")
				require.False(t, replanned)
				require.Equal(t, remoteBefore, recoveryRefs(t, fixture.bare))
				require.Equal(t, receipt.Object, fixture.git("rev-parse", receipt.Ref()))
				return
			}
			require.ErrorIs(t, err, replanErr)
			require.True(t, replanned)
		})
	}
}
