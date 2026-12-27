// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestPreparedReleasePinsReceiptHeadAndTargetAcrossRetries(t *testing.T) {
	f := newAtomicReleaseReceiptFixture(t)
	ctx := t.Context()
	receipt := f.receipts[0]
	ref := preparedRef(receipt.Tag)
	retained := gitRefs(t, f.root, ref, receipt.Ref())
	want := PreparedRelease{ReceiptObject: receipt.Object, BranchHead: f.head, TagTarget: f.head}
	cold := &LocalGitx{Dir: f.root}
	got, found, err := cold.ReadPreparedRelease(ctx, receipt.Tag)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, want, got)
	require.NoError(t, cold.PrepareRelease(ctx, receipt, f.head, f.head))
	require.Equal(t, retained, gitRefs(t, f.root, ref, receipt.Ref()))

	otherReceipt := receipt
	otherReceipt.Object = f.receipts[1].Object
	for _, test := range []struct {
		name         string
		receipt      Receipt
		head, target string
	}{
		{name: "receipt object changed", receipt: otherReceipt, head: f.head, target: f.head},
		{name: "branch head advanced", receipt: receipt, head: f.before, target: f.head},
		{name: "tag target changed", receipt: receipt, head: f.head, target: f.before},
	} {
		t.Run(test.name, func(t *testing.T) {
			require.ErrorContains(t, cold.PrepareRelease(t.Context(), test.receipt, test.head, test.target), "names another receipt or target")
			require.Equal(t, retained, gitRefs(t, f.root, ref, receipt.Ref()))
		})
	}
}

func TestPreparedReleaseRefusesDamagedMarkerAndRecognizesARepairedRef(t *testing.T) {
	f := newAtomicReleaseReceiptFixture(t)
	ctx := t.Context()
	receipt := f.receipts[0]
	ref := preparedRef(receipt.Tag)
	original := gitRefs(t, f.root, ref)[ref]
	pinned := PreparedRelease{ReceiptObject: receipt.Object, BranchHead: f.head, TagTarget: f.head}
	first := "dispat prepared v1\n" + receipt.Object + "\n" + f.head + "\n" + f.head + "\n"
	for _, test := range []struct {
		name, content string
	}{
		{name: "unknown format version", content: strings.Replace(first, "v1", "v2", 1)},
		{name: "truncated target", content: strings.TrimSuffix(first, f.head+"\n")},
		{name: "malformed branch identity", content: fmt.Sprintf("dispat prepared v1\n%s\nmain\n%s\n", receipt.Object, f.head)},
	} {
		t.Run(test.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "marker")
			require.NoError(t, os.WriteFile(file, []byte(test.content), 0o600))
			oid := strings.TrimSpace(runGit(t, f.root, "hash-object", "-w", file))
			runGit(t, f.root, "update-ref", ref, oid, original)
			t.Cleanup(func() { runGit(t, f.root, "update-ref", ref, original, oid) })
			got, found, err := f.git.ReadPreparedRelease(t.Context(), receipt.Tag)
			require.ErrorContains(t, err, "is malformed")
			require.False(t, found)
			require.Zero(t, got)
			require.ErrorContains(t, f.git.PrepareRelease(t.Context(), receipt, f.head, f.head), "is malformed")
			require.Equal(t, map[string]string{ref: oid, receipt.Ref(): receipt.Object},
				gitRefs(t, f.root, ref, receipt.Ref()))
		})
		got, found, err := f.git.ReadPreparedRelease(ctx, receipt.Tag)
		require.NoError(t, err)
		require.True(t, found)
		require.Equal(t, pinned, got)
	}
}

func TestPreparedReleaseCreationRespectsAnotherWritersRefLock(t *testing.T) {
	f := newAtomicReleaseReceiptFixture(t)
	ctx := t.Context()
	receipt := f.receipts[0]
	ref := preparedRef(receipt.Tag)
	require.NoError(t, f.git.DeletePreparedRelease(ctx, receipt.Tag))
	before := gitRefs(t, f.root, receipt.Ref(), "refs/tags/"+receipt.Tag)
	lock := filepath.Join(f.root, ".git", filepath.FromSlash(ref+".lock"))
	require.NoError(t, os.MkdirAll(filepath.Dir(lock), 0o700))
	require.NoError(t, os.WriteFile(lock, []byte("other writer\n"), 0o600))
	require.ErrorContains(t, f.git.PrepareRelease(ctx, receipt, f.head, f.head), "storing prepared release "+receipt.Tag)
	require.Equal(t, before, gitRefs(t, f.root, ref, receipt.Ref(), "refs/tags/"+receipt.Tag))
	contents, err := os.ReadFile(lock)
	require.NoError(t, err)
	require.Equal(t, "other writer\n", string(contents))

	require.NoError(t, os.Remove(lock))
	require.NoError(t, f.git.PrepareRelease(ctx, receipt, f.head, f.head))
	got, found, err := f.git.ReadPreparedRelease(ctx, receipt.Tag)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, PreparedRelease{ReceiptObject: receipt.Object, BranchHead: f.head, TagTarget: f.head}, got)
}
