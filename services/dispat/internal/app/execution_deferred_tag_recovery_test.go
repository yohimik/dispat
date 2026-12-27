//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/plan"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestDeferredTagPreparationWritesOnlyTheCompleteExactTargetSet(t *testing.T) {
	f := deferredTagsErrorsFixture(t)
	journal, _, _ := runJournalErrorsOpen(t)
	f.app.returnJournal = journal
	require.NoError(t, journal.expectDeferredTag(f.tag))
	before := runJournalErrorsIdentityBytes(t, journal)

	withExport := func(value string) *plan.Release {
		rel := *f.rel
		rel.Outputs = []plan.Output{{Name: plan.PackageCommitExportPrefix + plan.EnvKey(rel.Pkg.Name), Value: value}}
		return &rel
	}
	exact := withExport(f.head)
	for _, test := range []struct {
		name, want string
		rels       []*plan.Release
	}{
		{name: "release has no package", want: deferredTagUnnamedPackageError, rels: []*plan.Release{{}}},
		{name: "exported commit is unavailable", want: "target is unavailable", rels: []*plan.Release{withExport(runJournalErrorsOID("4"))}},
		{name: "existing tag points at another commit", want: "differs from prepared target", rels: []*plan.Release{f.rel}},
		{name: "two entries name the same release tag", want: "names two packages", rels: []*plan.Release{exact, exact}},
	} {
		t.Run(test.name, func(t *testing.T) {
			require.ErrorContains(t, f.app.prepareDeferredTagIntents(t.Context(), test.rels), test.want)
			require.Equal(t, before, runJournalErrorsIdentityBytes(t, journal))
			require.Equal(t, f.object, recordGit(t, f.app.root, "rev-parse", "refs/tags/"+f.tag))
		})
	}

	fixtureGit(t, f.app.root, "symbolic-ref", "HEAD", "refs/heads/unborn")
	require.ErrorContains(t, f.app.prepareDeferredTagIntents(t.Context(), []*plan.Release{exact}), "commit head is unavailable")
	require.Equal(t, before, runJournalErrorsIdentityBytes(t, journal))
	fixtureGit(t, f.app.root, "symbolic-ref", "HEAD", "refs/heads/"+deferredTagsErrorsBranch)

	require.NoError(t, f.app.prepareDeferredTagIntents(t.Context(), []*plan.Release{exact}))
	stored, err := journal.read()
	require.NoError(t, err)
	require.Equal(t, map[string]firstRunDeferredTag{f.tag: {Tag: f.tag, Target: f.head, Object: f.object}}, stored.DeferredTags)
}

func TestDeferredPushedTagRequiresPreparedReceiptAndRemoteConsumption(t *testing.T) {
	f := deferredTagsErrorsFixture(t)
	journal, current, _ := runJournalErrorsOpen(t)
	f.app.returnJournal = journal
	enabled := true
	f.app.cfg.Commit = &config.CommitConfig{Enabled: &enabled, Push: true}
	require.NoError(t, journal.expectDeferredTag(f.tag))
	remote, err := f.app.git.RemoteURL(t.Context(), deferredTagsErrorsRemote)
	require.NoError(t, err)
	require.NoError(t, journal.recordPreparedLock(deferredTagSingleRepositoryKey, release.PreparedLockIdentity{
		Run: current.Run, LocalTag: gitx.LockAttemptTagPrefix + "test", Object: f.object, Remote: remote,
	}))
	before := runJournalErrorsIdentityBytes(t, journal)
	rel := *f.rel
	rel.Outputs = []plan.Output{{Name: plan.PackageCommitExportPrefix + plan.EnvKey(rel.Pkg.Name), Value: f.head}}
	releases := []*plan.Release{&rel}

	fixtureGit(t, f.app.root, "checkout", "--detach", f.localOnly)
	require.EqualError(t, f.app.prepareDeferredTagIntents(t.Context(), releases), deferredTagBranchMissingError)
	fixtureGit(t, f.app.root, "checkout", deferredTagsErrorsBranch)
	require.EqualError(t, f.app.prepareDeferredTagIntents(t.Context(), releases), fmt.Sprintf(deferredTagMissingReceiptLedgerErrorFormat, f.tag))
	f.app.receipts = newReceiptLedger(f.localOnly)
	receipt, err := f.app.git.WriteReceipt(t.Context(), gitx.Receipt{Tag: f.tag, Package: rel.Pkg.Name,
		Version: rel.Next.String(), PlannedHead: f.localOnly, Commit: f.head, ExportedCommit: f.head})
	require.NoError(t, err)
	f.app.receipts.remember(receipt)
	require.EqualError(t, f.app.prepareDeferredTagIntents(t.Context(), releases), fmt.Sprintf(deferredTagPreparedReceiptMismatchErrorFormat, f.tag))
	require.Equal(t, before, runJournalErrorsIdentityBytes(t, journal))

	require.NoError(t, f.app.git.PrepareRelease(t.Context(), receipt, f.localOnly, f.head))
	prepared, found, err := f.app.git.ReadPreparedRelease(t.Context(), f.tag)
	require.NoError(t, err)
	require.True(t, found)
	f.app.receipts.rememberPrepared(f.tag, prepared)
	require.NoError(t, f.app.prepareDeferredTagIntents(t.Context(), releases))
	identity, err := journal.read()
	require.NoError(t, err)
	require.Equal(t, firstRunDeferredTag{Tag: f.tag, Target: f.head, Object: f.object,
		ReceiptCommit: f.head, ReceiptObject: receipt.Object, Branch: deferredTagsErrorsBranch,
		BranchHead: f.localOnly}, identity.DeferredTags[f.tag])

	fixtureGit(t, f.app.root, "push", "-q", deferredTagsErrorsRemote, deferredTagsErrorsBranch)
	_, err = f.app.git.PushReceipt(t.Context(), remote, receipt)
	require.NoError(t, err)
	check := deferredTagInventoryCheck{Identity: identity, Expected: map[string]bool{f.tag: true}, Push: true, RequireSnapshot: true}
	require.EqualError(t, f.app.verifyDeferredTagInventory(t.Context(), check),
		fmt.Sprintf(deferredTagReceiptOutstandingErrorFormat, f.tag, receipt.Object))
	require.NoError(t, f.app.git.DeleteReceipt(t.Context(), remote, receipt))
	require.NoError(t, f.app.verifyDeferredTagInventory(t.Context(), check))
	still, err := journal.read()
	require.NoError(t, err)
	require.Equal(t, identity.DeferredTags, still.DeferredTags)
}

func TestDeferredTagRejectsAnExistingGitObjectThatCannotPeelToACommit(t *testing.T) {
	f := deferredTagsErrorsFixture(t)
	journal, _, _ := runJournalErrorsOpen(t)
	f.app.returnJournal = journal
	file := filepath.Join(t.TempDir(), "blob")
	require.NoError(t, os.WriteFile(file, []byte("not a commit"), 0o600))
	blob := recordGit(t, f.app.root, "hash-object", "-w", file)
	fixtureGit(t, f.app.root, "tag", "-f", "-a", f.tag, "-m", "release "+f.tag, blob)
	require.NoError(t, journal.expectDeferredTag(f.tag))
	before := runJournalErrorsIdentityBytes(t, journal)
	commit := f.localOnly
	require.ErrorContains(t, f.app.prepareDeferredTagIntents(t.Context(), []*plan.Release{f.rel}),
		"reading existing deferred release tag "+f.tag+" target")
	require.Equal(t, before, runJournalErrorsIdentityBytes(t, journal))

	require.NoError(t, journal.prepareDeferredTags(map[string]firstRunDeferredTag{f.tag: {Tag: f.tag, Target: commit}}))
	identity, err := journal.read()
	require.NoError(t, err)
	check := deferredTagInventoryCheck{Identity: identity, Expected: map[string]bool{f.tag: true}}
	require.ErrorContains(t, f.app.verifyDeferredTagInventory(t.Context(), check), "reading deferred release tag "+f.tag+" target")
	require.ErrorContains(t, f.app.recordDeferredTagObject(t.Context(), f.rel), "reading deferred release tag "+f.tag+" target")

	fixtureGit(t, f.app.root, "tag", "-f", "-a", f.tag, "-m", "release "+f.tag, commit)
	require.NoError(t, f.app.recordDeferredTagObject(t.Context(), f.rel))
	identity, err = journal.read()
	require.NoError(t, err)
	check.Identity = identity
	check.RequireSnapshot = true
	require.NoError(t, f.app.verifyDeferredTagInventory(t.Context(), check))
}
