//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestAtomicReleaseReadbackReportsAForeignTagThatAppearsDuringPush(t *testing.T) {
	f := newAtomicReleaseReceiptFixture(t)
	ctx := t.Context()
	refs := f.publicationRefs()
	before := gitRefs(t, f.bare, refs...)
	hook := filepath.Join(f.bare, "hooks", "update")
	script := fmt.Sprintf("#!/bin/sh\nif [ \"$1\" = '%s' ]; then\n  git update-ref '%s' '%s' '' || exit 2\n  exit 1\nfi\n",
		refs[0], refs[1], f.before)
	require.NoError(t, os.WriteFile(hook, []byte(script), 0o700))

	report, err := f.git.PushWithReceipts(ctx, "origin", f.tags, f.receipts)
	require.ErrorContains(t, err, "atomic release push refused a foreign tag")
	require.Equal(t, []RefOutcome{{Name: f.tags[0].Name, Commit: f.before, Result: RefAtOtherCommit}}, report.Conflicts)
	before[refs[1]] = f.before
	require.Equal(t, before, gitRefs(t, f.bare, refs...))

	require.NoError(t, os.Remove(hook))
	runGit(t, f.bare, "update-ref", "-d", refs[1], f.before)
	report, err = f.git.PushWithReceipts(ctx, "origin", f.tags, f.receipts)
	require.NoError(t, err)
	require.Zero(t, report)
	require.Equal(t, map[string]string{refs[0]: f.head, refs[1]: f.tagObjects[0], refs[2]: f.tagObjects[1]},
		gitRefs(t, f.bare, refs...))
}

func TestAtomicReleaseReadbackRequiresReceiptDeletionAfterTagsAreAlreadyPresent(t *testing.T) {
	f := newAtomicReleaseReceiptFixture(t)
	ctx := t.Context()
	refs := f.publicationRefs()
	runGit(t, f.root, "push", "-q", "origin", f.branch, f.tags[0].Name, f.tags[1].Name)
	before := gitRefs(t, f.bare, refs...)
	hook := filepath.Join(f.bare, "hooks", "pre-receive")
	require.NoError(t, os.WriteFile(hook, []byte("#!/bin/sh\necho 'receipt deletion refused' >&2\nexit 1\n"), 0o700))
	report, err := f.git.PushWithReceipts(ctx, "origin", f.tags, f.receipts)
	require.ErrorContains(t, err, "receipt deletion refused")
	require.Zero(t, report)
	require.Equal(t, before, gitRefs(t, f.bare, refs...))

	require.NoError(t, os.Remove(hook))
	report, err = f.git.PushWithReceipts(ctx, "origin", f.tags, f.receipts)
	require.NoError(t, err)
	require.Zero(t, report)
	require.Equal(t, map[string]string{refs[0]: f.head, refs[1]: f.tagObjects[0], refs[2]: f.tagObjects[1]},
		gitRefs(t, f.bare, refs...))
}

func TestReleaseRecordReadbackKeepsAmbiguousOutcomeWhenRemoteDisappears(t *testing.T) {
	for _, operation := range []string{"atomic", "tag", "receipt"} {
		t.Run(operation, func(t *testing.T) {
			f := newAtomicReleaseReceiptFixture(t)
			ctx := t.Context()
			remote := filepath.Join(t.TempDir(), "accessible.git")
			require.NoError(t, os.Symlink(f.bare, remote))
			if operation == "receipt" {
				runGit(t, f.bare, "update-ref", "-d", f.receipts[0].Ref(), f.receipts[0].Object)
			}
			refs := f.publicationRefs()
			canonical := gitRefs(t, f.bare, refs...)
			local := gitRefs(t, f.root, refs...)
			hook := filepath.Join(f.bare, "hooks", "pre-receive")
			// Remove only the transport path during the refusal. The receiver
			// is already in the bare repository and its refs can be checked.
			script := "#!/bin/sh\nrm -- \"$DISPAT_TEST_REMOTE_REF\" || exit 2\necho 'publication reply refused' >&2\nexit 1\n"
			t.Setenv("DISPAT_TEST_REMOTE_REF", remote)
			require.NoError(t, os.WriteFile(hook, []byte(script), 0o700))
			switch operation {
			case "atomic":
				report, err := f.git.PushWithReceipts(ctx, remote, f.tags, f.receipts)
				require.ErrorContains(t, err, "could not be checked")
				require.Zero(t, report)
			case "tag":
				outcomes, err := f.git.PushReleaseRefs(ctx, remote, f.tags)
				require.ErrorContains(t, err, "reading "+refs[1])
				require.NotErrorIs(t, err, ErrRemoteRefused)
				require.Nil(t, outcomes)
			case "receipt":
				outcome, err := f.git.PushReceipt(ctx, remote, f.receipts[0])
				require.ErrorContains(t, err, "reading "+f.receipts[0].Ref())
				require.NotErrorIs(t, err, ErrRemoteRefused)
				require.Zero(t, outcome)
			}
			require.NoFileExists(t, remote)
			require.Equal(t, canonical, gitRefs(t, f.bare, refs...))
			require.Equal(t, local, gitRefs(t, f.root, refs...))

			require.NoError(t, os.Remove(hook))
			require.NoError(t, os.Symlink(f.bare, remote))
			switch operation {
			case "atomic":
				_, err := f.git.PushWithReceipts(ctx, remote, f.tags, f.receipts)
				require.NoError(t, err)
			case "tag":
				outcomes, err := f.git.PushReleaseRefs(ctx, remote, f.tags)
				require.NoError(t, err)
				require.Equal(t, []RefOutcome{{Name: f.tags[0].Name, Result: RefCreated},
					{Name: f.tags[1].Name, Result: RefCreated}}, outcomes)
			case "receipt":
				outcome, err := f.git.PushReceipt(ctx, remote, f.receipts[0])
				require.NoError(t, err)
				require.Equal(t, RefCreated, outcome.Result)
			}
		})
	}
}
