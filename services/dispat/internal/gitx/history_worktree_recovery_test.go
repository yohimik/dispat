// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestHistoryWorktreeRetriesAnUnknownCommitWithoutMovingTheMainCheckout(t *testing.T) {
	ctx := t.Context()
	root, git := initRepo(t)
	base := revParseHead(t, root)
	gitAt(t, root, nil, "commit", "-q", "--allow-empty", "-m", "current checkout")
	tip := revParseHead(t, root)
	missing := strings.Repeat("3", len(tip))

	folders := t.TempDir()
	path := filepath.Join(folders, "reader")
	require.ErrorContains(t, git.AddHistoryWorktree(ctx, path, missing), "adding a history worktree at "+missing)
	require.NoFileExists(t, filepath.Join(path, ".git"))
	require.NotContains(t, gitAt(t, root, nil, "worktree", "list", "--porcelain"), path)

	require.NoError(t, git.AddHistoryWorktree(ctx, path, base))
	require.Equal(t, base, revParseHead(t, path))
	require.NoFileExists(t, filepath.Join(path, "packages", "core", "main.txt"))
	reader := &LocalGitx{Dir: path}
	commits, err := reader.FirstParentMessages(ctx, missing, 1)
	require.ErrorContains(t, err, "reading the first-parent line of "+missing)
	require.Empty(t, commits)
	commits, err = reader.FirstParentMessages(ctx, "HEAD", 0)
	require.NoError(t, err)
	require.Empty(t, commits)
	commits, err = reader.FirstParentMessages(ctx, "HEAD", 1)
	require.NoError(t, err)
	require.Equal(t, []CommitMessage{{SHA: base, Message: "feat(core): initial\n"}}, commits)

	unrelated := filepath.Join(folders, "unrelated")
	require.NoError(t, os.Mkdir(unrelated, 0o755))
	marker := filepath.Join(unrelated, "operator-data")
	require.NoError(t, os.WriteFile(marker, []byte("keep"), 0o600))
	require.ErrorContains(t, git.RemoveWorktree(ctx, unrelated), "removing the worktree "+unrelated)
	data, err := os.ReadFile(marker)
	require.NoError(t, err)
	require.Equal(t, "keep", string(data))
	require.NoError(t, git.RemoveWorktree(ctx, path))
	require.NoDirExists(t, path)
	require.Equal(t, tip, revParseHead(t, root))
}

func TestTagDateRecoversAfterAnInterruptedRead(t *testing.T) {
	root, git := initRepo(t)
	const tag = "history-review"
	const timestamp = "2026-10-25T00:00:05+04:00"
	gitAt(t, root, []string{"GIT_COMMITTER_DATE=" + timestamp}, "tag", "-a", tag, "-m", "history review")

	date, err := git.TagDate(t.Context(), tag+"..invalid")
	require.ErrorContains(t, err, tag+"..invalid")
	require.True(t, date.IsZero())

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	date, err = git.TagDate(ctx, tag)
	require.ErrorContains(t, err, "reading the date of tag "+tag)
	require.True(t, date.IsZero())

	date, err = git.TagDate(t.Context(), tag)
	require.NoError(t, err)
	require.Equal(t, time.Date(2026, 10, 24, 20, 0, 5, 0, time.UTC), date.UTC())
}

func TestOwnedWorktreePruneKeepsLiveAndForeignLockedRecords(t *testing.T) {
	ctx := t.Context()
	root, git := initRepo(t)
	commit := revParseHead(t, root)
	folders := t.TempDir()
	owned := filepath.Join(folders, "owned")
	require.NoError(t, os.Mkdir(owned, 0o755))
	alias := filepath.Join(folders, "alias")
	require.NoError(t, os.Symlink(owned, alias))

	gone := filepath.Join(owned, "gone")
	live := filepath.Join(owned, "live")
	foreign := filepath.Join(folders, "gone-foreign")
	for _, path := range []string{gone, live, foreign} {
		require.NoError(t, git.AddHistoryWorktree(ctx, path, commit))
		gitAt(t, root, nil, "worktree", "lock", "--reason", "storage fixture", path)
	}
	for _, path := range []string{gone, foreign} {
		require.NoError(t, os.RemoveAll(path))
	}

	NewPlumbing(git).WorktreePruneOwned(ctx, alias)
	records := filepath.Join(root, ".git", worktreePruneRecordsDir)
	require.NoDirExists(t, filepath.Join(records, filepath.Base(gone)))
	for _, path := range []string{live, foreign} {
		require.FileExists(t, filepath.Join(records, filepath.Base(path), worktreePruneLockedFile))
	}
	require.Equal(t, commit, revParseHead(t, live))
	require.Equal(t, commit, revParseHead(t, root))
}

func TestWorktreeAdmissionsRecoverTheCommonDirectoryAfterPointerRepair(t *testing.T) {
	root, git := initRepo(t)
	tip := revParseHead(t, root)
	path := filepath.Join(t.TempDir(), "history")
	require.NoError(t, git.AddHistoryWorktree(t.Context(), path, tip))
	pointer := filepath.Join(path, ".git")
	original, err := os.ReadFile(pointer)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(pointer, []byte("interrupted gitdir pointer\n"), 0o644))

	admission := newTestWorktreeAdmission()
	wantPath, err := filepath.Abs(path)
	require.NoError(t, err)
	common, resolved := admission.resolveCommonDir(path)
	require.False(t, resolved)
	require.Equal(t, wantPath, common)

	require.NoError(t, os.WriteFile(pointer, original, 0o644))
	wantCommon, resolved := admission.resolveCommonDir(root)
	require.True(t, resolved)
	common, resolved = admission.resolveCommonDir(path)
	require.True(t, resolved)
	require.Equal(t, wantCommon, common)
	require.Equal(t, tip, revParseHead(t, path))
}

func TestWorktreeContentRejectsBlockedPathsAndInterruptedHashing(t *testing.T) {
	root, git := initRepo(t)
	const file = "packages/core/main.txt"
	const link = "file-link"
	require.NoError(t, os.Symlink(file, filepath.Join(root, link)))

	blocked, err := git.WorktreePathContent(t.Context(), file+"/child")
	require.ErrorContains(t, err, "not a directory")
	require.Empty(t, blocked)

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	content, err := git.WorktreePathContent(ctx, file)
	require.ErrorContains(t, err, "hashing "+file)
	require.Empty(t, content)
	content, err = git.WorktreePathContent(ctx, link)
	require.ErrorContains(t, err, "hashing a blob")
	require.Empty(t, content.Object)

	content, err = git.WorktreePathContent(t.Context(), file)
	require.NoError(t, err)
	require.Equal(t, PathContent{Mode: worktreeContentRegularMode,
		Object: gitAt(t, root, nil, "rev-parse", "HEAD:"+file)}, content)
	content, err = git.WorktreePathContent(t.Context(), link)
	require.NoError(t, err)
	require.Equal(t, worktreeContentSymlinkMode, content.Mode)
	gitAt(t, root, nil, "add", "--", link)
	require.Equal(t, gitAt(t, root, nil, "rev-parse", ":"+link), content.Object)
}
