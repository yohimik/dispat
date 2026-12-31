// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
)

func TestWorkspaceReceiptStandsUntilTheRecordPushRemovesIt(t *testing.T) {
	w, pl, sourceRemote, _ := interruptedWorkspaceRecordFixture(t)
	rel := pl.Releases["lib"]
	source := w.byName["source"]
	receiptRef := gitx.ReceiptRefPrefix + rel.TagName()

	require.NoError(t, w.RecordDurably(t.Context(), rel))
	planned := recordGit(t, source.repo.Root, "rev-parse", "HEAD")
	assert.Equal(t, planned, recordGit(t, sourceRemote, "rev-parse", receiptRef+"^{commit}"),
		"the receipt names the commit the release was planned on")
	require.NoError(t, w.RecordDurably(t.Context(), rel), "a held receipt is not written twice")

	require.NoError(t, w.Record(t.Context(), rel))
	assert.Empty(t, recordGit(t, sourceRemote, "for-each-ref", gitx.ReceiptRefPrefix), "the record push removed the receipt")
	head := recordGit(t, source.repo.Root, "rev-parse", "HEAD")
	assert.Equal(t, head, recordGit(t, sourceRemote, "rev-parse", "refs/tags/"+rel.TagName()+"^{commit}"))
	assert.Empty(t, recordGit(t, source.repo.Root, "for-each-ref", "refs/dispat"),
		"neither the local receipt nor the prepared record outlives the push")
	_, isHeld := w.heldReceipt(source, rel.TagName())
	assert.False(t, isHeld)
}

func TestWorkspaceRecordDurablyWritesNothingWithoutAPush(t *testing.T) {
	w, rel := recordFixture(t, true, false)
	source := w.byName["source"]
	source.expectedHead = recordGit(t, source.repo.Root, "rev-parse", "HEAD")

	require.NoError(t, w.RecordDurably(t.Context(), rel))
	assert.Empty(t, recordGit(t, source.repo.Root, "for-each-ref", gitx.ReceiptRefPrefix))
	assert.False(t, isFleetRecordPushing(source))
}

func TestWorkspaceRefusesAVersionItsRepositoryAlreadyRecords(t *testing.T) {
	w, rel := recordFixture(t, true, false)
	source := w.byName["source"]
	head := recordGit(t, source.repo.Root, "rev-parse", "HEAD")
	pl := &plan.Plan{Order: []string{rel.Pkg.Name}, Releases: map[string]*plan.Release{rel.Pkg.Name: rel},
		RepositoryHeads: map[string]string{"source": head}}
	require.True(t, rel.IsReleasing())
	const recordedCommit = "1111111111111111111111111111111111111111"

	require.NoError(t, w.refuseRecordedVersions(pl), "a version no record names is released")

	source.snapshot = &repositoryRefGuard{expected: gitx.TagSnapshot{rel.TagName(): {Object: recordedCommit}}}
	err := w.refuseRecordedVersions(pl)
	require.Error(t, err)
	assert.Equal(t, "E335", config.DiagnosticCode(err))
	assert.ErrorContains(t, err, rel.TagName())
	assert.ErrorContains(t, err, recordedCommit)

	source.snapshot = nil
	w.receipts.unsettled = map[repositoryTag]gitx.Receipt{{repository: source.repo.Name, tag: rel.TagName()}: {Tag: rel.TagName(), Commit: recordedCommit}}
	err = w.refuseRecordedVersions(pl)
	require.Error(t, err, "an unsettled receipt is a publication too")
	assert.Equal(t, "E335", config.DiagnosticCode(err))
}

func TestPendingReceiptsOfAreInTagOrder(t *testing.T) {
	ledger := newReceiptLedger("")
	ledger.pending["b"] = gitx.Receipt{Tag: "b@1.0.0"}
	ledger.pending["a"] = gitx.Receipt{Tag: "a@1.0.0"}

	pending := pendingReceiptsOf(ledger)
	require.Len(t, pending, 2)
	assert.Equal(t, []string{"a@1.0.0", "b@1.0.0"}, []string{pending[0].Tag, pending[1].Tag})
	assert.Empty(t, pendingReceiptsOf(newReceiptLedger("")))
}

func TestFleetPushBranchPrefersTheConfiguredBranch(t *testing.T) {
	w, _ := recordFixture(t, true, false)
	source := w.byName["source"]
	source.repo.Commit.Branch = "release"
	branch, err := fleetPushBranch(t.Context(), source)
	require.NoError(t, err)
	assert.Equal(t, "release", branch)

	source.repo.Commit.Branch = ""
	current := recordGit(t, source.repo.Root, "rev-parse", "--abbrev-ref", "HEAD")
	branch, err = fleetPushBranch(t.Context(), source)
	require.NoError(t, err)
	if current == "HEAD" {
		current = ""
	}
	assert.Equal(t, current, branch)
}
