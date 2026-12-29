// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
)

func TestWorkspaceRecordRetriesLostReceiptLeaseOnlyAfterProvingAbsence(t *testing.T) {
	for _, scenario := range []string{"removed", "replaced"} {
		t.Run(scenario, func(t *testing.T) {
			workspace, releasePlan, sourceRemote, controlRemote := interruptedWorkspaceRecordFixture(t)
			source := workspace.byName[recoverySourceRepository]
			rel := releasePlan.Releases["lib"]
			root := source.repo.Root
			require.NoError(t, workspace.RecordDurably(t.Context(), rel))
			receipt, isHeld := workspace.heldReceipt(source, rel.TagName())
			require.True(t, isHeld)
			recordGit(t, root, "commit", "--allow-empty", "-qm", "chore: record release")
			head := recordGit(t, root, "rev-parse", "HEAD")
			require.NoError(t, workspace.prepareHeldReceipt(t.Context(), source, receipt.Tag, head))
			recordGit(t, root, "tag", receipt.Tag, head)
			controlBefore := recoveryRefs(t, controlRemote)
			var logs bytes.Buffer
			source.git.Log = zerolog.New(&logs)

			if scenario == "removed" {
				recordGit(t, sourceRemote, "update-ref", "-d", receipt.Ref(), receipt.Object)
			} else {
				recordGit(t, root, "update-ref", "-d", receipt.Ref(), receipt.Object)
				replacement := receipt
				replacement.Object = ""
				replacement.Integrity = recoveryIntegrityIdentity
				replacement, err := source.git.WriteReceipt(t.Context(), replacement)
				require.NoError(t, err)
				require.NotEqual(t, receipt.Object, replacement.Object)
				recordGit(t, sourceRemote, "update-ref", "-d", receipt.Ref(), receipt.Object)
				_, err = source.git.PushReceipt(t.Context(), source.remote(), replacement)
				require.NoError(t, err)
				require.Equal(t, replacement.Object, recordGit(t, sourceRemote, "rev-parse", receipt.Ref()))
				recordGit(t, root, "update-ref", receipt.Ref(), receipt.Object, replacement.Object)
			}
			localBefore, sourceBefore := recoveryRefs(t, root), recoveryRefs(t, sourceRemote)

			err := workspace.pushRecord(t.Context(), source, []string{receipt.Tag}, nil)
			if scenario == "removed" {
				require.NoError(t, err)
				require.Contains(t, logs.String(), "the receipt is gone from the remote already; pushing the record alone")
				require.Equal(t, head, recordGit(t, sourceRemote, "rev-parse", "refs/tags/"+receipt.Tag))
				require.Equal(t, head, recordGit(t, sourceRemote, "rev-parse", recoveryBranchRef))
				require.Empty(t, recordGit(t, root, "for-each-ref", "refs/dispat"))
				_, isHeld = workspace.heldReceipt(source, rel.TagName())
				require.False(t, isHeld)
			} else {
				require.ErrorIs(t, err, gitx.ErrLeaseRejected)
				require.NotContains(t, logs.String(), "pushing the record alone")
				require.Equal(t, localBefore, recoveryRefs(t, root))
				require.Equal(t, sourceBefore, recoveryRefs(t, sourceRemote))
				stillHeld, isHeld := workspace.heldReceipt(source, rel.TagName())
				require.True(t, isHeld)
				require.Equal(t, receipt, stillHeld)
			}
			require.Equal(t, controlBefore, recoveryRefs(t, controlRemote))
		})
	}
}
