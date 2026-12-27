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

func TestReceiptCreationRefusesInvalidOrUnavailableEvidenceThenRetriesUnderLease(t *testing.T) {
	root, git := initRepo(t)
	ctx := t.Context()
	head, err := git.HeadSHA(ctx)
	require.NoError(t, err)
	exact := Receipt{Tag: "core@1.2.0", Package: "core", Version: "1.2.0", Commit: head}
	for _, test := range []struct {
		name, want string
		change     func(*Receipt)
	}{
		{name: "abbreviated commit", want: "malformed commit identity", change: func(r *Receipt) { r.Commit = head[:12] }},
		{name: "publication identity contains a line break", want: "holds a line break",
			change: func(r *Receipt) { r.Integrity = "one\ntwo" }},
		{name: "full commit is unavailable", want: "writing the receipt for " + exact.Tag,
			change: func(r *Receipt) { r.Commit = strings.Repeat("3", len(head)) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			r := exact
			test.change(&r)
			got, err := git.WriteReceipt(t.Context(), r)
			require.ErrorContains(t, err, test.want)
			require.Zero(t, got)
			require.Empty(t, gitRefs(t, root, exact.Ref()))
		})
	}
	lock := filepath.Join(root, ".git", filepath.FromSlash(exact.Ref()+".lock"))
	require.NoError(t, os.MkdirAll(filepath.Dir(lock), 0o700))
	require.NoError(t, os.WriteFile(lock, nil, 0o600))
	got, err := git.WriteReceipt(ctx, exact)
	require.ErrorContains(t, err, "storing the receipt for "+exact.Tag)
	require.Zero(t, got)
	require.FileExists(t, lock)
	require.Empty(t, gitRefs(t, root, exact.Ref()))

	require.NoError(t, os.Remove(lock))
	got, err = git.WriteReceipt(ctx, exact)
	require.NoError(t, err)
	listed, err := git.Receipts(ctx)
	require.NoError(t, err)
	require.Equal(t, []Receipt{got}, listed)
}

func TestReceiptRemovalLeavesUnrelatedLocalReceiptWhenALeaseFails(t *testing.T) {
	f := newAtomicReleaseReceiptFixture(t)
	ctx := t.Context()
	first, second := f.receipts[0], f.receipts[1]
	local := gitRefs(t, f.root, first.Ref(), second.Ref())
	remote := gitRefs(t, f.bare, first.Ref(), second.Ref())
	missing := filepath.Join(t.TempDir(), "unavailable.git")
	require.ErrorContains(t, f.git.RemoveReceipts(ctx, missing, f.receipts), "reading 2 receipts")
	require.ErrorContains(t, f.git.DeleteReceipt(ctx, missing, first), "deleting "+first.Ref())
	require.Equal(t, local, gitRefs(t, f.root, first.Ref(), second.Ref()))
	require.Equal(t, remote, gitRefs(t, f.bare, first.Ref(), second.Ref()))

	// Model the crash after remote receipt consumption and the local
	// receipt being replaced by another process before cleanup resumes.
	runGit(t, f.bare, "update-ref", "-d", first.Ref(), first.Object)
	runGit(t, f.bare, "update-ref", "-d", second.Ref(), second.Object)
	runGit(t, f.root, "update-ref", "-d", second.Ref(), second.Object)
	foreign := second
	foreign.Object = ""
	foreign.Integrity = "sha512-other"
	foreign, err := f.git.WriteReceipt(ctx, foreign)
	require.NoError(t, err)
	replaced := map[string]string{first.Ref(): first.Object, second.Ref(): foreign.Object}
	require.ErrorContains(t, f.git.RemoveReceipts(ctx, "origin", f.receipts), "removing 2 local receipts")
	require.ErrorContains(t, f.git.DeleteReceipt(ctx, "", second), "removing the local receipt for "+second.Tag)
	require.Equal(t, replaced, gitRefs(t, f.root, first.Ref(), second.Ref()))
	require.Empty(t, gitRefs(t, f.bare, first.Ref(), second.Ref()))

	require.NoError(t, f.git.DeleteReceipt(ctx, "origin", first))
	require.Equal(t, map[string]string{second.Ref(): foreign.Object}, gitRefs(t, f.root, first.Ref(), second.Ref()))
}
