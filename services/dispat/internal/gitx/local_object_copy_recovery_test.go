// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	copyRecoveryOffline    = "offline-store"
	copyRecoverySource     = "source absent"
	copyRecoveryTarget     = "destination absent"
	copyRecoveryTreePrefix = "40000 child\x00"
	copyRecoveryBlob       = "a blob is not a subtree"
	copyRecoveryInvalid    = "object with no commit tree"
)

func TestLocalObjectCopyCanRetryAfterEitherRepositoryReturns(t *testing.T) {
	for _, unavailable := range []string{copyRecoverySource, copyRecoveryTarget} {
		t.Run(unavailable, func(t *testing.T) {
			f := newCopyFixture(t)
			ctx := t.Context()
			tip := revParse(t, f.root, "HEAD")
			offline := filepath.Join(t.TempDir(), copyRecoveryOffline)
			path := f.root
			if unavailable == copyRecoveryTarget {
				path = f.bare
			}
			before := f.countObjects(t)
			require.NoError(t, os.Rename(path, offline))
			err := f.copier().copyClosures(ctx, []string{tip})
			require.ErrorContains(t, err, "reading the object format of "+path)
			require.NotErrorIs(t, err, errLocalCopyOverCeiling)
			require.NoError(t, os.Rename(offline, path))
			require.Equal(t, before, f.countObjects(t))

			require.NoError(t, f.copier().copyClosures(ctx, []string{tip}))
			requireReadableGraph(t, f.bare, tip)
			out := runGit(t, f.bare, "for-each-ref")
			require.Empty(t, out, "a completed copy publishes objects without changing refs")
		})
	}
}

func TestLocalObjectCopyRefusesMalformedHistoryBeforePublishingAnyObject(t *testing.T) {
	f := newCopyFixture(t)
	ctx := t.Context()
	blob := writeLooseBlob(t, f.root, copyRecoveryBlob)
	rawBlobID, err := hex.DecodeString(blob)
	require.NoError(t, err)
	badTree := strings.TrimSpace(runGitInput(t, f.root, copyRecoveryTreePrefix+string(rawBlobID),
		"hash-object", "-t", "tree", "--literally", "-w", "--stdin"))
	badCommit := strings.TrimSpace(runGitInput(t, f.root, copyRecoveryInvalid,
		"hash-object", "-t", "commit", "--literally", "-w", "--stdin"))
	badTreeCommit := strings.TrimSpace(runGit(t, f.root, "commit-tree", badTree, "-m", copyRecoveryInvalid))
	tip := revParse(t, f.root, "HEAD")
	before := f.countObjects(t)
	for _, test := range []struct {
		name      string
		brokenTip string
		want      string
	}{
		{copyRecoveryInvalid, badCommit, badCommit},
		{copyRecoveryBlob, badTreeCommit, blob},
	} {
		t.Run(test.name, func(t *testing.T) {
			err := f.copier().copyClosures(ctx, []string{tip, test.brokenTip})
			require.ErrorIs(t, err, errLocalCopyDeclined)
			require.ErrorContains(t, err, test.want)
			require.Equal(t, before, f.countObjects(t), "the valid tip is also withheld after a malformed tip")
		})
	}
	require.NoError(t, f.copier().copyClosures(ctx, []string{tip}))
	requireReadableGraph(t, f.bare, tip)
}
