// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRetirementLockAtomicallyReturnsAnExactObject(t *testing.T) {
	ctx := t.Context()
	f := newTransportFixture(t)
	runGit(t, f.root, "tag", "-a", "original-lock", "-m", "original lock", f.first)
	runGit(t, f.root, "tag", "-a", "replacement-lock", "-m", "replacement lock", f.second)
	old := strings.TrimSpace(runGit(t, f.root, "rev-parse", "refs/tags/original-lock"))
	foreign := strings.TrimSpace(runGit(t, f.root, "rev-parse", "refs/tags/replacement-lock"))
	ref := "refs/dispat/retirement-locks/run/action/repository"
	assertRefs := func(lock, receipt string) {
		t.Helper()
		actualLock, actualReceipt, err := f.git.RetirementLockRefs(ctx, f.bare, ref)
		require.NoError(t, err)
		require.Equal(t, lock, actualLock)
		require.Equal(t, receipt, actualReceipt)
	}

	// An unexpected absence cannot create the receipt, even if it races
	// between the caller's lock read and the actual server transaction.
	require.Error(t, f.git.ReturnRetirementLock(ctx, f.bare, ref, old))
	assertRefs("", "")
	require.NoError(t, f.git.PushObjectToTag(ctx, f.bare, foreign, LockTagName))
	require.Error(t, f.git.ReturnRetirementLock(ctx, f.bare, ref, old))
	assertRefs(foreign, "")

	require.NoError(t, f.git.DeleteRemoteTagLease(ctx, f.bare, LockTagName, foreign))
	require.NoError(t, f.git.PushObjectToTag(ctx, f.bare, old, LockTagName))
	require.NoError(t, f.git.ReturnRetirementLock(ctx, f.bare, ref, old))
	assertRefs("", old)
	require.NoError(t, f.git.PushObjectToTag(ctx, f.bare, foreign, LockTagName))
	require.Error(t, f.git.ReturnRetirementLock(ctx, f.bare, ref, old))
	assertRefs(foreign, old)
}
