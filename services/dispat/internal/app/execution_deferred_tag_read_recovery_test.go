//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestDeferredTagRecoveryRequiresObjectMessageAndReceiptFromTheirExactReads(t *testing.T) {
	f := deferredTagsErrorsFixture(t)
	ctx := t.Context()
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	shimDir := t.TempDir()
	shim := filepath.Join(shimDir, "git")
	const selectedFailure = "DISPAT_TEST_DEFERRED_TAG_READ_FAILURE"
	const realGitPath = "DISPAT_TEST_REAL_GIT"
	script := fmt.Sprintf(`#!/bin/sh
case "$%s|$*" in
 kind\|*\ cat-file\ -t\ *|message\|*\ cat-file\ tag\ *|receipt\|*\ ls-remote\ --\ origin\ %s*)
   echo 'selected release evidence read unavailable' >&2
   exit 1
   ;;
esac
exec "$%s" "$@"
`, selectedFailure, gitx.ReceiptRefPrefix, realGitPath)
	require.NoError(t, os.WriteFile(shim, []byte(script), 0o700))
	t.Setenv(realGitPath, realGit)
	t.Setenv("PATH", shimDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	run := runJournalErrorsRun("a")
	exact := firstRunDeferredTag{Tag: f.tag, Target: f.head}
	prior := firstRunIdentity{Run: run,
		PreparedLocks: map[string]release.PreparedLockIdentity{deferredTagSingleRepositoryKey: {Run: run, Remote: deferredTagsErrorsRemote}}}
	for _, test := range []struct {
		selected, want string
		pushed         bool
	}{
		{selected: "kind", want: "object type"},
		{selected: "message", want: "message"},
		{selected: "receipt", want: "receipt", pushed: true},
	} {
		t.Run(test.selected, func(t *testing.T) {
			intent := exact
			if test.pushed {
				intent.Object = f.object
				intent.ReceiptObject, intent.ReceiptCommit = runJournalErrorsOID("1"), runJournalErrorsOID("2")
				intent.Branch, intent.BranchHead = deferredTagsErrorsBranch, f.head
			}
			identity := prior
			identity.DeferredTags = map[string]firstRunDeferredTag{f.tag: intent}
			check := deferredTagInventoryCheck{Identity: identity, Push: test.pushed}
			t.Setenv(selectedFailure, test.selected)
			err := f.app.verifyDeferredTagInventory(ctx, check)
			require.ErrorContains(t, err, test.want)
			require.ErrorContains(t, err, "selected release evidence read unavailable")
			t.Setenv(selectedFailure, "")
			require.NoError(t, f.app.verifyDeferredTagInventory(ctx, check))
			require.Equal(t, f.object, recordGit(t, f.app.root, "rev-parse", "refs/tags/"+f.tag))
		})
	}
}
