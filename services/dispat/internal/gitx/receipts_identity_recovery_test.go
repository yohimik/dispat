// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestReceiptIdentityRefusesCorruptRetainedEvidenceAndReadsTheRepairedRef(t *testing.T) {
	root, git := initRepo(t)
	ctx := t.Context()
	planned, err := git.HeadSHA(ctx)
	require.NoError(t, err)
	runGit(t, root, "commit", "-q", "--allow-empty", "-m", "export release target")
	exported, err := git.HeadSHA(ctx)
	require.NoError(t, err)
	valid := Receipt{Tag: "core@1.2.0", Package: "core", Version: "1.2.0",
		Commit: exported, PlannedHead: planned, ExportedCommit: exported, Integrity: "sha512-test"}
	retained, err := git.WriteReceipt(ctx, valid)
	require.NoError(t, err)
	for _, test := range []struct {
		name, want string
		change     func(*Receipt)
	}{
		{name: "abbreviated planned commit",
			change: func(r *Receipt) { r.PlannedHead = r.PlannedHead[:12] },
			want:   "has a malformed commit identity"},
		{name: "tag target conflicts with declared export",
			change: func(r *Receipt) { r.ExportedCommit = planned },
			want:   "has a tag target inconsistent with its planned head or export"},
		{name: "export evidence was removed from a different target",
			change: func(r *Receipt) { r.ExportedCommit = "" },
			want:   "has a tag target inconsistent with its planned head or export"},
	} {
		t.Run(test.name, func(t *testing.T) {
			corrupt := valid
			test.change(&corrupt)
			message, err := formatReceiptMessage(corrupt)
			require.NoError(t, err)
			require.NoError(t, git.CreateTagForce(t.Context(), "forged-receipt", message, corrupt.Commit))
			oid, err := git.TagObject(t.Context(), "forged-receipt")
			require.NoError(t, err)
			runGit(t, root, "update-ref", valid.Ref(), oid, retained.Object)
			t.Cleanup(func() { runGit(t, root, "update-ref", valid.Ref(), retained.Object, oid) })

			listed, err := git.Receipts(t.Context())
			require.ErrorContains(t, err, test.want)
			require.Nil(t, listed)
			written, err := git.WriteReceipt(t.Context(), valid)
			require.ErrorContains(t, err, test.want)
			require.Zero(t, written)
			require.Equal(t, map[string]string{valid.Ref(): oid}, gitRefs(t, root, valid.Ref()))
		})
		listed, err := git.Receipts(ctx)
		require.NoError(t, err)
		require.Equal(t, []Receipt{retained}, listed)
	}
}

func TestWriteReceiptCannotPersistAnInconsistentExport(t *testing.T) {
	root, git := initRepo(t)
	ctx := t.Context()
	planned, err := git.HeadSHA(ctx)
	require.NoError(t, err)
	runGit(t, root, "commit", "-q", "--allow-empty", "-m", "export release target")
	exported, err := git.HeadSHA(ctx)
	require.NoError(t, err)
	receipt := Receipt{Tag: "core@1.2.0", Package: "core", Version: "1.2.0",
		Commit: planned, PlannedHead: planned, ExportedCommit: exported}
	got, err := git.WriteReceipt(ctx, receipt)
	require.ErrorContains(t, err, "has a tag target inconsistent with its planned head or export")
	require.Zero(t, got)
	require.Empty(t, gitRefs(t, root, receipt.Ref()))

	receipt.Commit = exported
	got, err = git.WriteReceipt(ctx, receipt)
	require.NoError(t, err)
	require.NotEmpty(t, got.Object)
	require.Equal(t, map[string]string{receipt.Ref(): got.Object}, gitRefs(t, root, receipt.Ref()))
}
