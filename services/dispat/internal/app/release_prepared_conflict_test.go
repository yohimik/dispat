// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

func TestReleasePreparedRetryAbortsAConflictingMerge(t *testing.T) {
	fixture, app, rel := newDurableRecoveryApp(t, true)
	ctx := t.Context()
	const filename = "release-record.txt"
	const commonContent = "common record\n"
	const preparedContent = "prepared record\n"
	writeRecord := func(root, content string) {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(root, filename), []byte(content), 0o644))
		recordGit(t, root, "add", filename)
		recordGit(t, root, "commit", "-qm", "chore: record release data")
	}
	writeRecord(fixture.root, commonContent)
	planned := fixture.git("rev-parse", "HEAD")
	fixture.git("push", "-q", fixture.store.remote, "HEAD")
	receipt := writeRecoveryReceipt(t, fixture, rel, planned)

	peer := filepath.Join(t.TempDir(), "peer")
	recordGit(t, fixture.root, "clone", "-q", "-b", fixture.git("branch", "--show-current"), fixture.bare, peer)
	recordGit(t, peer, "config", "user.name", "Release test peer")
	recordGit(t, peer, "config", "user.email", "peer@example.test")
	writeRecord(peer, "conflicting remote record\n")
	recordGit(t, peer, "push", "-q", "origin", "HEAD")

	writeRecord(fixture.root, preparedContent)
	preparedHead := fixture.git("rev-parse", "HEAD")
	require.NoError(t, app.git.PrepareRelease(ctx, receipt, preparedHead, preparedHead))
	fixture.git("tag", "-a", "-m", "release", receipt.Tag, preparedHead)
	tagRef := "refs/tags/" + receipt.Tag
	tagObject := fixture.git("rev-parse", tagRef)
	localRefs := recoveryRefs(t, fixture.root)
	remoteRefs := recoveryRefs(t, fixture.bare)

	resume := func() (bool, error) {
		return app.resumePreparedReleases(ctx, fixture.store.remote, preparedHead, []gitx.Receipt{receipt})
	}
	for attempt := 1; attempt <= 2; attempt++ {
		isResumed, err := resume()
		assert.False(t, isResumed)
		var conflict *gitx.MergeConflict
		if assert.ErrorAs(t, err, &conflict, "attempt %d must reach the divergent content", attempt) {
			assert.Equal(t, []string{filename}, conflict.Paths)
		}
		assert.Equal(t, "", fixture.git("status", "--porcelain"), "attempt %d must leave a clean checkout", attempt)
		assert.NoFileExists(t, filepath.Join(fixture.root, ".git", "MERGE_HEAD"))
		raw, readErr := os.ReadFile(filepath.Join(fixture.root, filename))
		require.NoError(t, readErr)
		assert.Equal(t, preparedContent, string(raw))
		assert.Equal(t, localRefs, recoveryRefs(t, fixture.root))
		assert.Equal(t, remoteRefs, recoveryRefs(t, fixture.bare))
	}
	if t.Failed() {
		return
	}

	// Restore just the conflicting remote content. Its new commit still
	// diverges from the prepared head, so recovery has to merge before pushing.
	writeRecord(peer, commonContent)
	recordGit(t, peer, "push", "-q", "origin", "HEAD")
	remoteHead := recordGit(t, peer, "rev-parse", "HEAD")
	isResumed, err := resume()
	require.NoError(t, err)
	require.True(t, isResumed)
	assert.Equal(t, preparedHead+" "+remoteHead, recordGit(t, fixture.bare, "show", "-s", "--format=%P", recoveryBranchRef))
	assert.Equal(t, tagObject, recordGit(t, fixture.bare, "rev-parse", tagRef))
	assert.Equal(t, preparedHead, recordGit(t, fixture.bare, "rev-parse", tagRef+"^{commit}"))
	assert.Empty(t, recordGit(t, fixture.bare, "for-each-ref", gitx.ReceiptRefPrefix))
	assert.Empty(t, fixture.git("for-each-ref", "refs/dispat"))
}
