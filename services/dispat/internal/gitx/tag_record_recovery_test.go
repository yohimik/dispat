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

func TestLocalTagRecordRefusesDamagedOrOversizeObjectsAndReadsTheExactReplacement(t *testing.T) {
	root, git := initRepo(t)
	ctx := t.Context()
	head, err := git.HeadSHA(ctx)
	require.NoError(t, err)
	const tag = "core@1.2.0"
	const message = "release core@1.2.0"
	ref := "refs/tags/" + tag
	require.NoError(t, git.CreateTag(ctx, tag, message, head))
	refFile := filepath.Join(root, ".git", filepath.FromSlash(ref))
	valid, err := os.ReadFile(refFile)
	require.NoError(t, err)
	header := fmt.Sprintf("object %s\ntype commit\ntag %s\ntagger Test <test@example.com> 0 +0000\n", head, tag)
	for _, test := range []struct {
		name, data, want string
		cause            error
	}{
		{name: "missing target header", data: strings.SplitN(header, "\n", 2)[1] + "\n" + message + "\n",
			want: fmt.Sprintf(gitTagMissingObjectHeaderErrorFormat, tag)},
		{name: "missing message boundary", data: header, want: fmt.Sprintf(gitTagMissingMessageErrorFormat, tag)},
		{name: "exceeds the maximum object bytes", data: header + "\n" + strings.Repeat("x", gitTagMessageMaximumBytes) + "\n",
			cause: ErrTransportLimit},
	} {
		t.Run(test.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "annotation")
			require.NoError(t, os.WriteFile(file, []byte(test.data), 0o600))
			oid := strings.TrimSpace(runGit(t, root, "hash-object", "--literally", "-t", "tag", "-w", file))
			// Restore a damaged loose ref as a cold reader might find it.
			// Git only accepts structurally valid new objects via update-ref.
			require.NoError(t, os.WriteFile(refFile, []byte(oid+"\n"), 0o600))
			t.Cleanup(func() { require.NoError(t, os.WriteFile(refFile, valid, 0o600)) })
			got, err := git.TagMessage(t.Context(), tag)
			if test.cause != nil {
				require.ErrorIs(t, err, test.cause)
			} else {
				require.EqualError(t, err, test.want)
			}
			require.Empty(t, got)
			retained, err := os.ReadFile(refFile)
			require.NoError(t, err)
			require.Equal(t, oid+"\n", string(retained))
		})
		got, err := git.TagMessage(ctx, tag)
		require.NoError(t, err)
		require.Equal(t, message+"\n", got)
	}
}

func TestRemoteTagMessageKeepsLightweightCommitTextOutOfReleaseEvidence(t *testing.T) {
	root, git := initRepo(t)
	bare := addBareRemote(t, root)
	ctx := t.Context()
	const tag = "core@1.2.0"
	runGit(t, root, "commit", "-q", "--allow-empty", "-m", "release "+tag)
	head, err := git.HeadSHA(ctx)
	require.NoError(t, err)
	runGit(t, root, "tag", tag, head)
	runGit(t, root, "push", "-q", "origin", "refs/tags/"+tag)

	message, err := git.RemoteTagMessage(ctx, bare, tag)
	require.NoError(t, err)
	require.Empty(t, message)
	require.Equal(t, map[string]string{"refs/tags/" + tag: head}, gitRefs(t, bare, "refs/tags/"+tag))
}
