// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

type atomicReleaseReceiptFixture struct {
	git                              *LocalGitx
	root, bare, branch, before, head string
	receipts                         []Receipt
	tags                             []ReleaseRef
	tagObjects                       []string
}

func newAtomicReleaseReceiptFixture(t *testing.T) atomicReleaseReceiptFixture {
	t.Helper()
	root, git := initRepo(t)
	bare := addBareRemote(t, root)
	ctx := t.Context()
	branch, err := git.CurrentBranch(ctx)
	require.NoError(t, err)
	before, err := git.HeadSHA(ctx)
	require.NoError(t, err)
	runGit(t, root, "push", "-q", "origin", branch)
	runGit(t, root, "commit", "-q", "--allow-empty", "-m", "prepare release")
	head, err := git.HeadSHA(ctx)
	require.NoError(t, err)

	f := atomicReleaseReceiptFixture{git: git, root: root, bare: bare, branch: branch, before: before, head: head}
	for _, pkg := range []string{"core", "cli"} {
		tag := pkg + "@1.0.0"
		receipt, err := git.WriteReceipt(ctx, Receipt{Tag: tag, Package: pkg,
			Version: "1.0.0", Commit: head, Integrity: "sha512-" + pkg})
		require.NoError(t, err)
		pushed, err := git.PushReceipt(ctx, "origin", receipt)
		require.NoError(t, err)
		require.Equal(t, RefCreated, pushed.Result)
		require.NoError(t, git.PrepareRelease(ctx, receipt, head, head))
		require.NoError(t, git.CreateTag(ctx, tag, "release "+tag, head))
		object, err := git.TagObject(ctx, tag)
		require.NoError(t, err)
		f.receipts = append(f.receipts, receipt)
		f.tags = append(f.tags, ReleaseRef{Name: tag})
		f.tagObjects = append(f.tagObjects, object)
	}
	return f
}

func (f atomicReleaseReceiptFixture) publicationRefs() []string {
	return []string{"refs/heads/" + f.branch,
		"refs/tags/" + f.tags[0].Name, "refs/tags/" + f.tags[1].Name,
		f.receipts[0].Ref(), f.receipts[1].Ref()}
}

func TestAtomicReleaseReceiptsRequireTheExactPreparedImmutableTags(t *testing.T) {
	f := newAtomicReleaseReceiptFixture(t)
	tag := f.tags[0].Name
	tagRef := "refs/tags/" + tag
	before := gitRefs(t, f.bare, f.publicationRefs()...)
	ctx := t.Context()
	tests := []struct {
		name, want string
		change     func(*testing.T, []ReleaseRef, []Receipt) ([]ReleaseRef, []Receipt)
	}{
		{name: "one receipt missing", want: "one receipt per release tag",
			change: func(_ *testing.T, tags []ReleaseRef, receipts []Receipt) ([]ReleaseRef, []Receipt) {
				return tags, receipts[:1]
			}},
		{name: "duplicate release tag", want: "repeats tag",
			change: func(_ *testing.T, tags []ReleaseRef, receipts []Receipt) ([]ReleaseRef, []Receipt) {
				tags[0] = tags[1]
				return tags, receipts
			}},
		{name: "receipt belongs to an unpublished tag", want: "without its tag",
			change: func(_ *testing.T, tags []ReleaseRef, receipts []Receipt) ([]ReleaseRef, []Receipt) {
				receipts[0].Tag = "other@2.0.0"
				return tags, receipts
			}},
		{name: "moving tag", want: "has no immutable receipt",
			change: func(_ *testing.T, tags []ReleaseRef, receipts []Receipt) ([]ReleaseRef, []Receipt) {
				tags[0].IsMoving = true
				return tags, receipts
			}},
		{name: "missing marker", want: "has no matching prepared target",
			change: func(t *testing.T, tags []ReleaseRef, receipts []Receipt) ([]ReleaseRef, []Receipt) {
				require.NoError(t, f.git.DeletePreparedRelease(t.Context(), tag))
				t.Cleanup(func() {
					require.NoError(t, f.git.PrepareRelease(ctx, f.receipts[0], f.head, f.head))
				})
				return tags, receipts
			}},
		{name: "receipt object differs from the marker", want: "has no matching prepared target",
			change: func(_ *testing.T, tags []ReleaseRef, receipts []Receipt) ([]ReleaseRef, []Receipt) {
				receipts[0].Object = receipts[1].Object
				return tags, receipts
			}},
		{name: "local tag was moved after preparation", want: "differs from its prepared target",
			change: func(t *testing.T, tags []ReleaseRef, receipts []Receipt) ([]ReleaseRef, []Receipt) {
				runGit(t, f.root, "update-ref", tagRef, f.before)
				t.Cleanup(func() { runGit(t, f.root, "update-ref", tagRef, f.tagObjects[0]) })
				return tags, receipts
			}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			tags, receipts := test.change(t, append([]ReleaseRef(nil), f.tags...), append([]Receipt(nil), f.receipts...))
			report, err := f.git.PushWithReceipts(t.Context(), "origin", tags, receipts)
			require.ErrorContains(t, err, test.want)
			require.Zero(t, report)
			require.Equal(t, before, gitRefs(t, f.bare, f.publicationRefs()...))
		})
	}
}

func TestAtomicReleaseReceiptsKeepEveryRefOnRefusalAndPublishOnRetry(t *testing.T) {
	f := newAtomicReleaseReceiptFixture(t)
	refs := f.publicationRefs()
	// A tag named by another release is a precise conflict even when every
	// receipt and the other requested tag are still eligible.
	runGit(t, f.bare, "update-ref", refs[1], f.before)
	conflicted := gitRefs(t, f.bare, refs...)
	report, err := f.git.PushWithReceipts(t.Context(), "origin", f.tags, f.receipts)
	require.ErrorContains(t, err, "already names another commit")
	require.Equal(t, []RefOutcome{{Name: f.tags[0].Name, Result: RefAtOtherCommit, Commit: f.before}}, report.Conflicts)
	require.Equal(t, conflicted, gitRefs(t, f.bare, refs...))

	// A pre-existing tag at the prepared commit is already eligible, even
	// when its ref carries a different tag object than ours.
	runGit(t, f.bare, "update-ref", refs[1], f.head, f.before)
	held := gitRefs(t, f.bare, refs...)
	hook := filepath.Join(f.bare, "hooks", "pre-receive")
	require.NoError(t, os.WriteFile(hook, []byte("#!/bin/sh\necho 'release update refused' >&2\nexit 1\n"), 0o700))
	report, err = f.git.PushWithReceipts(t.Context(), "origin", f.tags, f.receipts)
	require.ErrorContains(t, err, "release update refused")
	require.NotErrorIs(t, err, ErrRejected)
	require.Zero(t, report)
	require.Equal(t, held, gitRefs(t, f.bare, refs...))
	require.NoError(t, os.Remove(hook))

	// A receipt replaced at the same commit still invalidates its lease.
	// The receipt's old object remains in this checkout as retry evidence.
	ours := f.receipts[0]
	runGit(t, f.root, "update-ref", "-d", ours.Ref(), ours.Object)
	foreign := ours
	foreign.Object = ""
	foreign.Integrity = "sha512-other-publication"
	foreign, err = f.git.WriteReceipt(t.Context(), foreign)
	require.NoError(t, err)
	require.NotEqual(t, ours.Object, foreign.Object)
	runGit(t, f.root, "update-ref", ours.Ref(), ours.Object, foreign.Object)
	runGit(t, f.root, "push", "-q", "--force", "origin", foreign.Object+":"+ours.Ref())
	stale := gitRefs(t, f.bare, refs...)
	report, err = f.git.PushWithReceipts(t.Context(), "origin", f.tags, f.receipts)
	require.Error(t, err)
	require.Zero(t, report)
	require.Equal(t, stale, gitRefs(t, f.bare, refs...))
	runGit(t, f.bare, "update-ref", ours.Ref(), ours.Object, foreign.Object)

	report, err = f.git.PushWithReceipts(t.Context(), "origin", f.tags, f.receipts)
	require.NoError(t, err)
	require.Zero(t, report)
	require.Equal(t, map[string]string{refs[0]: f.head, refs[1]: f.head, refs[2]: f.tagObjects[1]}, gitRefs(t, f.bare, refs...))
}

func TestAtomicReleaseReceiptsPreserveReceiptsWhenRemoteBranchDiverges(t *testing.T) {
	f := newAtomicReleaseReceiptFixture(t)
	refs := f.publicationRefs()
	// Create a sibling commit without changing the branch this checkout will push.
	runGit(t, f.root, "checkout", "-q", "-b", "other-release", f.before)
	runGit(t, f.root, "commit", "-q", "--allow-empty", "-m", "another release")
	runGit(t, f.root, "push", "-q", "origin", "HEAD:"+refs[0])
	runGit(t, f.root, "checkout", "-q", f.branch)
	before := gitRefs(t, f.bare, refs...)

	report, err := f.git.PushWithReceipts(t.Context(), "origin", f.tags, f.receipts)
	require.ErrorIs(t, err, ErrRejected)
	require.Zero(t, report)
	require.Equal(t, before, gitRefs(t, f.bare, refs...))
	require.Equal(t, map[string]string{f.receipts[0].Ref(): f.receipts[0].Object, f.receipts[1].Ref(): f.receipts[1].Object},
		gitRefs(t, f.root, f.receipts[0].Ref(), f.receipts[1].Ref()))
}
