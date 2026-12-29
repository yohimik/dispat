// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestFinalizedReleaseRefusesDriftBeforeItsAtomicPush(t *testing.T) {
	for _, scenario := range []struct {
		name      string
		wantError string
	}{
		{name: "missing-receipt", wantError: "has no receipt for atomic finalization"},
		{name: "missing-marker", wantError: "has no readable prepared finalization"},
		{name: "rewritten-marker", wantError: "differs from the recorded receipt and target"},
		{name: "unrelated-branch", wantError: "is not on the branch being pushed"},
		{name: "moved-tag", wantError: "differs from its prepared target"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture, app, rel := newDurableRecoveryApp(t, true)
			ctx := t.Context()
			planned := fixture.git("rev-parse", "HEAD")
			receipt := writeRecoveryReceipt(t, fixture, rel, planned)
			app.receipts.remember(receipt)
			head := fixture.commitEmpty("chore: record release")
			releases := []*plan.Release{rel}
			require.NoError(t, app.prepareReleaseTags(ctx, releases))
			tagRef := "refs/tags/" + receipt.Tag
			fixture.git("tag", "-a", "-m", "release", receipt.Tag, head)
			tagObject := fixture.git("rev-parse", tagRef)
			ledger := app.receipts
			switch scenario.name {
			case "missing-receipt":
				app.receipts = newReceiptLedger(planned)
			case "missing-marker":
				require.NoError(t, app.git.DeletePreparedRelease(ctx, receipt.Tag))
			case "rewritten-marker":
				require.NoError(t, app.git.DeletePreparedRelease(ctx, receipt.Tag))
				require.NoError(t, app.git.PrepareRelease(ctx, receipt, head, planned))
			case "unrelated-branch":
				fixture.git("reset", "--hard", planned)
			case "moved-tag":
				fixture.git("update-ref", tagRef, planned, tagObject)
			}

			localBefore, remoteBefore := recoveryRefs(t, fixture.root), recoveryRefs(t, fixture.bare)
			refs := []gitx.ReleaseRef{{Name: receipt.Tag}}
			report, err := app.pushFinalized(ctx, fixture.store.remote, releases, refs)
			require.ErrorContains(t, err, scenario.wantError)
			require.ErrorContains(t, err, receipt.Tag)
			require.Empty(t, report)
			require.Equal(t, localBefore, recoveryRefs(t, fixture.root))
			require.Equal(t, remoteBefore, recoveryRefs(t, fixture.bare))

			app.receipts = ledger
			fixture.git("reset", "--hard", head)
			fixture.git("update-ref", tagRef, tagObject)
			require.NoError(t, app.git.DeletePreparedRelease(ctx, receipt.Tag))
			require.NoError(t, app.git.PrepareRelease(ctx, receipt, head, head))
			report, err = app.pushFinalized(ctx, fixture.store.remote, releases, refs)
			require.NoError(t, err)
			require.Empty(t, report.Conflicts)
			require.Equal(t, tagObject, recordGit(t, fixture.bare, "rev-parse", tagRef))
			require.Equal(t, head, recordGit(t, fixture.bare, "rev-parse", recoveryBranchRef))
			require.Empty(t, recordGit(t, fixture.bare, "for-each-ref", gitx.ReceiptRefPrefix))
		})
	}
}

func TestReleaseMergeRetryOnlyAcceptsAnExistingTagWithItsReceipt(t *testing.T) {
	for _, scenario := range []struct {
		name      string
		isHeld    bool
		local     string
		remote    string
		wantError string
	}{
		{name: "same target with held receipt", isHeld: true, local: "planned", remote: "planned"},
		{name: "same target without held receipt", local: "planned", remote: "planned", wantError: "already carries"},
		{name: "conflicting target with held receipt", isHeld: true, local: "planned", remote: "other", wantError: "already carries"},
		{name: "no local tag to verify", isHeld: true, remote: "planned", wantError: "before finishing its receipt"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture, app, rel := newDurableRecoveryApp(t, true)
			planned := fixture.git("rev-parse", "HEAD")
			receipt := writeRecoveryReceipt(t, fixture, rel, planned)
			if scenario.isHeld {
				app.receipts.remember(receipt)
			}
			other := fixture.commitEmpty("fix: competing release revision")
			fixture.git("push", "-q", fixture.store.remote, "HEAD")
			targets := map[string]string{"planned": planned, "other": other}
			if scenario.local != "" {
				fixture.git("tag", receipt.Tag, targets[scenario.local])
			}
			recordGit(t, fixture.bare, "tag", receipt.Tag, targets[scenario.remote])
			localBefore, remoteBefore := recoveryRefs(t, fixture.root), recoveryRefs(t, fixture.bare)

			err := app.refuseRepublishing(t.Context(), fixture.store.remote, []*plan.Release{rel})
			if scenario.wantError != "" {
				require.ErrorContains(t, err, scenario.wantError)
				require.ErrorContains(t, err, receipt.Tag)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, localBefore, recoveryRefs(t, fixture.root))
			require.Equal(t, remoteBefore, recoveryRefs(t, fixture.bare))
		})
	}
}

func TestFinalizedReleaseSettlesItsReceiptDespiteConflictingOptionalAliases(t *testing.T) {
	const existingAliasTag = "stable"
	const movingAliasTag = "latest"
	const competingAliasTag = "legacy"
	fixture, app, rel := newDurableRecoveryApp(t, true)
	planned := fixture.git("rev-parse", "HEAD")
	receipt := writeRecoveryReceipt(t, fixture, rel, planned)
	app.receipts.remember(receipt)
	head := fixture.commitEmpty("chore: record release")
	releases := []*plan.Release{rel}
	require.NoError(t, app.prepareReleaseTags(t.Context(), releases))
	fixture.git("tag", receipt.Tag, head)
	fixture.git("tag", existingAliasTag, planned)
	fixture.git("tag", movingAliasTag, head)
	fixture.git("tag", competingAliasTag, head)
	for _, alias := range []string{existingAliasTag, movingAliasTag, competingAliasTag} {
		recordGit(t, fixture.bare, "tag", alias, planned)
	}
	var logs bytes.Buffer
	app.log = zerolog.New(&logs)

	report, err := app.pushFinalized(t.Context(), fixture.store.remote, releases, []gitx.ReleaseRef{
		{Name: receipt.Tag}, {Name: existingAliasTag}, {Name: movingAliasTag, IsMoving: true}, {Name: competingAliasTag},
	})
	require.NoError(t, err)
	require.Empty(t, report.Conflicts)
	require.Contains(t, report.Skipped, existingAliasTag)
	require.Contains(t, report.Replaced, movingAliasTag)
	require.Contains(t, logs.String(), "optional alias is held at another commit")
	require.Contains(t, logs.String(), competingAliasTag)
	require.Equal(t, head, recordGit(t, fixture.bare, "rev-parse", "refs/tags/"+receipt.Tag))
	require.Equal(t, planned, recordGit(t, fixture.bare, "rev-parse", "refs/tags/"+competingAliasTag))
	require.Equal(t, planned, recordGit(t, fixture.bare, "rev-parse", "refs/tags/"+existingAliasTag))
	require.Equal(t, head, recordGit(t, fixture.bare, "rev-parse", "refs/tags/"+movingAliasTag))
	require.Empty(t, recordGit(t, fixture.bare, "for-each-ref", gitx.ReceiptRefPrefix))
}
