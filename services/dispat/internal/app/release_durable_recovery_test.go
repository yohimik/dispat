// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/ccme"
	"github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

const (
	recoveryRemoteName        = "origin"
	recoveryPreparedRefPrefix = "refs/dispat/prepared/"
	recoveryBranchRef         = "refs/heads/main"
	recoveryPeerPackage       = "peer"
)

func newDurableRecoveryApp(t *testing.T, isCommitEnabled bool) (*recordsFixture, *App, *plan.Release) {
	t.Helper()
	fixture := newRecordsFixture(t, recordsPackages())
	cfg := &config.File{Commit: &config.CommitConfig{Enabled: models.Bool(isCommitEnabled), Push: true, Remote: recoveryRemoteName}}
	app := newTestApp(fixture.root, cfg, zerolog.Nop())
	app.receipts = newReceiptLedger(fixture.git("rev-parse", "HEAD"))
	pkg := fixture.store.packages[0]
	rel := &plan.Release{Pkg: pkg, Bump: ccme.BumpMinor, NewWork: true, Next: ccme.Version{Major: 1}}
	return fixture, app, rel
}

func writeRecoveryReceipt(t *testing.T, fixture *recordsFixture, rel *plan.Release, head string) gitx.Receipt {
	t.Helper()
	git := fixture.store.git
	receipt, err := git.WriteReceipt(t.Context(), gitx.Receipt{
		Tag: rel.TagName(), Package: rel.Pkg.Name, Version: rel.Next.String(), Commit: head, PlannedHead: head,
	})
	require.NoError(t, err)
	_, err = git.PushReceipt(t.Context(), fixture.store.remote, receipt)
	require.NoError(t, err)
	return receipt
}

func recoveryRefs(t *testing.T, root string) string {
	t.Helper()
	return recordGit(t, root, "for-each-ref", "--format=%(refname) %(objectname)", "refs/dispat", "refs/tags", "refs/heads")
}

func TestReleasePreparedGroupWaitsForConsistentMarkers(t *testing.T) {
	for _, scenario := range []struct {
		name      string
		marker    string
		isTagged  bool
		wantError string
	}{
		{name: "missing marker with no tag falls back", marker: "partial"},
		{name: "missing marker with a tag keeps evidence", marker: "partial", isTagged: true,
			wantError: "prepared release group has a tag before all markers were written"},
		{name: "marker points at another commit", marker: "target",
			wantError: "has a different tag target"},
		{name: "marker binds a different receipt", marker: "receipt",
			wantError: "does not match its receipt or current branch"},
		{name: "marker cannot be decoded", marker: "malformed",
			wantError: "is malformed"},
		{name: "local tag moves off a prepared target", marker: "complete", isTagged: true,
			wantError: "differs from prepared target"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture, app, rel := newDurableRecoveryApp(t, true)
			git := fixture.store.git
			planned := fixture.git("rev-parse", "HEAD")
			receipt := writeRecoveryReceipt(t, fixture, rel, planned)
			pkg := *rel.Pkg
			pkg.Name = recoveryPeerPackage
			peer := *rel
			peer.Pkg = &pkg
			peerReceipt := writeRecoveryReceipt(t, fixture, &peer, planned)
			head := fixture.commitEmpty("chore: record release")
			markerReceipt, target := receipt, head
			switch scenario.marker {
			case "target":
				target = planned
			case "receipt":
				markerReceipt.Object = peerReceipt.Object
			}
			require.NoError(t, git.PrepareRelease(t.Context(), markerReceipt, head, target))
			if scenario.marker == "malformed" {
				fixture.git("update-ref", recoveryPreparedRefPrefix+receipt.Tag, planned)
			}
			if scenario.marker == "complete" {
				require.NoError(t, git.PrepareRelease(t.Context(), peerReceipt, head, head))
			}
			if scenario.isTagged {
				fixture.git("tag", receipt.Tag, planned)
			}
			localBefore, remoteBefore := recoveryRefs(t, fixture.root), recoveryRefs(t, fixture.bare)
			isResumed, err := app.resumePreparedReleases(t.Context(), fixture.store.remote, head, []gitx.Receipt{receipt, peerReceipt})
			require.False(t, isResumed)
			if scenario.wantError != "" {
				require.ErrorContains(t, err, scenario.wantError)
				require.Equal(t, localBefore, recoveryRefs(t, fixture.root))
			} else {
				require.NoError(t, err)
				require.Empty(t, fixture.git("for-each-ref", recoveryPreparedRefPrefix, "refs/tags"))
				require.Equal(t, receipt.Object, fixture.git("rev-parse", receipt.Ref()))
				require.Equal(t, peerReceipt.Object, fixture.git("rev-parse", peerReceipt.Ref()))
			}
			require.Equal(t, remoteBefore, recoveryRefs(t, fixture.bare))
		})
	}
}

func TestReleasePreparedPushRefusalKeepsTheExactRetry(t *testing.T) {
	fixture, app, rel := newDurableRecoveryApp(t, true)
	planned := fixture.git("rev-parse", "HEAD")
	receipt := writeRecoveryReceipt(t, fixture, rel, planned)
	head := fixture.commitEmpty("chore: record release")
	require.NoError(t, fixture.store.git.PrepareRelease(t.Context(), receipt, head, head))
	fixture.git("tag", "-a", "-m", "release", receipt.Tag, head)
	tagObject := fixture.git("rev-parse", "refs/tags/"+receipt.Tag)

	recordGit(t, fixture.bare, "config", "receive.advertiseAtomic", "false")
	remoteBefore := recoveryRefs(t, fixture.bare)
	localBefore := recoveryRefs(t, fixture.root)
	isResumed, err := app.resumePreparedReleases(t.Context(), fixture.store.remote, head, []gitx.Receipt{receipt})
	require.ErrorContains(t, err, "retrying prepared release atomically")
	require.False(t, isResumed)
	require.Equal(t, localBefore, recoveryRefs(t, fixture.root))
	require.Equal(t, remoteBefore, recoveryRefs(t, fixture.bare))

	recordGit(t, fixture.bare, "config", "receive.advertiseAtomic", "true")
	isResumed, err = app.resumePreparedReleases(t.Context(), fixture.store.remote, head, []gitx.Receipt{receipt})
	require.NoError(t, err)
	require.True(t, isResumed)
	require.Equal(t, tagObject, recordGit(t, fixture.bare, "rev-parse", "refs/tags/"+receipt.Tag))
	require.Equal(t, head, recordGit(t, fixture.bare, "rev-parse", recoveryBranchRef))
	require.Empty(t, fixture.git("for-each-ref", "refs/dispat"))
	require.Empty(t, recordGit(t, fixture.bare, "for-each-ref", gitx.ReceiptRefPrefix))
}

func TestReleaseReceiptCannotAuthorizeAnUnknownOrDifferentTag(t *testing.T) {
	for _, scenario := range []struct {
		name            string
		local           string
		remote          string
		isCommitEnabled bool
		wantError       string
	}{
		{name: "unknown local target", isCommitEnabled: true, wantError: "the local tag for receipt"},
		{name: "commit mode does not invent absent remote record", local: "planned", isCommitEnabled: true,
			wantError: "the remote has no such tag"},
		{name: "commit mode refuses a different local target", local: "other", isCommitEnabled: true,
			wantError: "no prepared finalization binds it"},
		{name: "commit mode refuses a different remote target", local: "planned", remote: "other", isCommitEnabled: true,
			wantError: "not its publication receipt's commit"},
		{name: "tag mode refuses a different local target", local: "other", wantError: "not its publication receipt's commit"},
		{name: "tag mode refuses a different remote target", local: "planned", remote: "other",
			wantError: "not its publication receipt's commit"},
		{name: "tag mode restores original record", local: "planned"},
		{name: "commit mode settles a proved record", local: "planned", remote: "planned", isCommitEnabled: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			fixture, app, rel := newDurableRecoveryApp(t, scenario.isCommitEnabled)
			planned := fixture.git("rev-parse", "HEAD")
			receipt := writeRecoveryReceipt(t, fixture, rel, planned)
			other := fixture.commitEmpty("fix: unrelated branch tip")
			fixture.git("push", "-q", fixture.store.remote, "HEAD")
			targets := map[string]string{"planned": planned, "other": other}
			if scenario.local != "" {
				fixture.git("tag", receipt.Tag, targets[scenario.local])
			}
			if scenario.remote != "" {
				recordGit(t, fixture.bare, "tag", receipt.Tag, targets[scenario.remote])
			}
			localBefore, remoteBefore := recoveryRefs(t, fixture.root), recoveryRefs(t, fixture.bare)
			var logs bytes.Buffer
			err := app.settleTaggedReceipt(t.Context(), fixture.store.remote, receipt, zerolog.New(&logs))
			if scenario.wantError != "" {
				require.ErrorContains(t, err, scenario.wantError)
				require.ErrorContains(t, err, receipt.Tag)
				require.Equal(t, localBefore, recoveryRefs(t, fixture.root))
				require.Equal(t, remoteBefore, recoveryRefs(t, fixture.bare))
				return
			}
			require.NoError(t, err)
			require.Equal(t, planned, recordGit(t, fixture.bare, "rev-parse", "refs/tags/"+receipt.Tag+"^{commit}"))
			require.Empty(t, recordGit(t, fixture.bare, "for-each-ref", gitx.ReceiptRefPrefix))
			if scenario.isCommitEnabled {
				require.Contains(t, logs.String(), receiptTagRecordedLogText)
			}
		})
	}
}

func TestReleaseTagOnlyPushPreservesCompetingRecordAndReceipt(t *testing.T) {
	fixture, app, rel := newDurableRecoveryApp(t, false)
	planned := fixture.git("rev-parse", "HEAD")
	recorder := app.newDurableRecorder().(*durableRecorder)
	require.ErrorIs(t, recorder.pushTag(t.Context(), rel), release.ErrRecordNotPushed)
	require.NoError(t, recorder.pushReceipt(t.Context(), rel))
	require.ErrorIs(t, recorder.pushTag(t.Context(), rel), release.ErrTagAtOtherCommit)
	receipt, isHeld := app.receipts.findHeld(rel.TagName())
	require.True(t, isHeld)

	other := fixture.commitEmpty("fix: unrelated published revision")
	fixture.git("push", "-q", fixture.store.remote, "HEAD")
	fixture.git("tag", rel.TagName(), planned)
	recordGit(t, fixture.bare, "tag", rel.TagName(), other)
	remoteBefore := recoveryRefs(t, fixture.bare)
	require.ErrorIs(t, recorder.pushTag(t.Context(), rel), release.ErrTagAtOtherCommit)
	require.Equal(t, remoteBefore, recoveryRefs(t, fixture.bare))
	require.Equal(t, planned, fixture.git("rev-parse", "refs/tags/"+receipt.Tag+"^{commit}"))
	held, isHeld := app.receipts.findHeld(rel.TagName())
	require.True(t, isHeld)
	require.Equal(t, receipt, held)

	recordGit(t, fixture.bare, "tag", "-d", rel.TagName())
	recorder.remote = filepath.Join(fixture.bare, "unavailable")
	require.ErrorIs(t, recorder.pushTag(t.Context(), rel), release.ErrRecordNotPushed)
	require.Equal(t, receipt.Object, recordGit(t, fixture.bare, "rev-parse", receipt.Ref()))

	recorder.remote = fixture.store.remote
	require.NoError(t, recorder.pushTag(t.Context(), rel))
	require.Equal(t, planned, recordGit(t, fixture.bare, "rev-parse", "refs/tags/"+receipt.Tag+"^{commit}"))
	require.Empty(t, recordGit(t, fixture.bare, "for-each-ref", gitx.ReceiptRefPrefix))
	_, isHeld = app.receipts.findHeld(rel.TagName())
	require.False(t, isHeld)
}
