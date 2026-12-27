// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestHistoryAndTrackingReadsRecoverAfterCancellation(t *testing.T) {
	root, git := initRepo(t)
	addBareRemote(t, root)
	ctx := t.Context()
	branch, err := git.CurrentBranch(ctx)
	require.NoError(t, err)
	runGit(t, root, "push", "-q", "origin", branch)
	base := revParseHead(t, root)
	const tagName = "core@1.2.0"
	require.NoError(t, git.CreateTag(ctx, tagName, "release candidate", base))
	runGit(t, root, "commit", "-q", "--allow-empty", "-m", "recent work")
	tip := revParseHead(t, root)
	path := filepath.Join(root, "packages", "core", "main.txt")
	require.NoError(t, os.WriteFile(path, []byte("pending edit"), 0o644))

	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	tag, found, err := git.FindTag(cancelled, tagName)
	require.ErrorContains(t, err, context.Canceled.Error())
	require.Zero(t, tag)
	require.False(t, found)
	found, err = git.TagExists(cancelled, tagName)
	require.ErrorContains(t, err, context.Canceled.Error())
	require.False(t, found)
	commits, err := git.CommitsSinceAny(cancelled, []string{base})
	require.ErrorContains(t, err, context.Canceled.Error())
	require.Empty(t, commits)
	paths, err := git.UncommittedPaths(cancelled)
	require.ErrorContains(t, err, context.Canceled.Error())
	require.Empty(t, paths)
	published, err := git.IsHeadPublished(cancelled, "origin")
	require.ErrorContains(t, err, context.Canceled.Error())
	require.False(t, published)
	tracked, err := git.RemoteBranchCommit(cancelled, "origin", branch)
	require.ErrorContains(t, err, context.Canceled.Error())
	require.Empty(t, tracked)

	tag, found, err = git.FindTag(ctx, tagName)
	require.NoError(t, err)
	require.True(t, found)
	require.Equal(t, base, tag.Commit)
	found, err = git.TagExists(ctx, tagName)
	require.NoError(t, err)
	require.True(t, found)
	commits, err = git.CommitsSinceAny(ctx, nil)
	require.NoError(t, err)
	require.Len(t, commits, 2)
	require.Equal(t, tip, commits[0].SHA)
	require.Equal(t, base, commits[1].SHA)
	paths, err = git.UncommittedPaths(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"packages/core/main.txt"}, paths)
	published, err = git.IsHeadPublished(ctx, "origin")
	require.NoError(t, err)
	require.False(t, published)
	tracked, err = git.RemoteBranchCommit(ctx, "origin", branch)
	require.NoError(t, err)
	require.Equal(t, base, tracked)
	known, err := git.IsAncestor(ctx, "", tip)
	require.NoError(t, err)
	require.False(t, known)
}

func TestStreamingCommitGraphKeepsParentsAcrossShortWrites(t *testing.T) {
	root, git := initRepo(t)
	base := revParseHead(t, root)
	main, err := git.CurrentBranch(t.Context())
	require.NoError(t, err)
	runGit(t, root, "checkout", "-q", "-b", "side")
	runGit(t, root, "commit", "-q", "--allow-empty", "-m", "side work")
	side := revParseHead(t, root)
	runGit(t, root, "checkout", "-q", main)
	runGit(t, root, "commit", "-q", "--allow-empty", "-m", "main work")
	mainTip := revParseHead(t, root)
	runGit(t, root, "merge", "--no-ff", "-qm", "merge both parents", "side")
	merge := revParseHead(t, root)
	wire := runGit(t, root, "rev-list", "--parents", "HEAD")
	builder := newCommitGraphBuilder()
	for _, chunk := range []string{wire[:1], wire[1:3], wire[3:7], wire[7:]} {
		n, err := io.WriteString(builder, chunk)
		require.NoError(t, err)
		require.Equal(t, len(chunk), n)
	}
	graph := builder.graph()
	for _, parent := range []string{mainTip, side, base} {
		yes, known := graph.isAncestor(parent, merge)
		require.True(t, known)
		require.True(t, yes)
	}
	yes, known := graph.isAncestor(side, mainTip)
	require.True(t, known)
	require.False(t, yes)
}

func TestTagInventoryDoesNotMixPartialAndUnrelatedHistory(t *testing.T) {
	root, git := initRepo(t)
	head := revParseHead(t, root)
	const included = "core@1.0.0"
	const excluded = "cli@1.0.0"
	runGit(t, root, "tag", "-a", "-m", "release", included)
	runGit(t, root, "tag", excluded)
	inventory := runGit(t, root, "for-each-ref", "--format=%(refname:short)%09%(objectname)%09%(*objectname)", "refs/tags")
	tags, err := parseTags("\r\n"+inventory+"\n", "core", DefaultTagFormat)
	require.NoError(t, err)
	require.Len(t, tags, 1)
	require.Equal(t, included, tags[0].Name)
	require.Equal(t, head, tags[0].Commit)

	bad, err := parseTags(inventory+"interrupted record\n", "core", DefaultTagFormat)
	require.ErrorContains(t, err, "malformed tag inventory")
	require.Empty(t, bad)
	unknown, err := parseTags(inventory, "core", TagFormat("invalid-without-version"))
	require.NoError(t, err)
	require.Empty(t, unknown)

	all := parseAllTagSnapshot("incomplete\r\nmissing\t\t\n" + inventory)
	require.Len(t, all, 2)
	require.Equal(t, head, all[excluded].Object)
	require.Equal(t, head, all[included].Peeled)
	matcher := NewTagSnapshotMatcher([]TagNamespace{{Package: "core", Release: DefaultTagFormat}})
	relevant := parseRelevantTagSnapshot("incomplete\r\nmissing\t\t\n"+inventory, matcher)
	require.Equal(t, TagSnapshot{included: all[included]}, relevant)
	require.Equal(t, all[included].Object, gitAt(t, root, nil, "rev-parse", "refs/tags/"+included))

	empty, found, err := git.FindTag(t.Context(), "")
	require.ErrorContains(t, err, "may not be empty")
	require.Zero(t, empty)
	require.False(t, found)
}

func TestResolveOursReportsAPathOutsideTheMergeAndThenKeepsTheDeletion(t *testing.T) {
	root, git := initRepo(t)
	ctx := t.Context()
	main, err := git.CurrentBranch(ctx)
	require.NoError(t, err)
	const path = "packages/core/main.txt"
	runGit(t, root, "checkout", "-q", "-b", "incoming")
	require.NoError(t, os.WriteFile(filepath.Join(root, path), []byte("incoming change"), 0o644))
	runGit(t, root, "commit", "-qam", "edit the file")
	runGit(t, root, "checkout", "-q", main)
	runGit(t, root, "rm", "-q", "--", path)
	runGit(t, root, "commit", "-qm", "retire the file")
	run := exec.Command("git", "-C", root, "merge", "--no-edit", "incoming")
	output, err := run.CombinedOutput()
	require.Error(t, err, "%s", output)
	require.Contains(t, string(output), "CONFLICT")

	err = git.ResolveOurs(ctx, []string{"a-path-never-in-the-tree", path})
	require.ErrorContains(t, err, "resolving a-path-never-in-the-tree")
	require.Contains(t, runGit(t, root, "ls-files", "-u"), path)

	require.NoError(t, git.ResolveOurs(ctx, []string{path}))
	require.Empty(t, strings.TrimSpace(runGit(t, root, "ls-files", "-u")))
	require.NoFileExists(t, filepath.Join(root, path))
	runGit(t, root, "commit", "-qm", "merge while preserving retirement")
	require.NoFileExists(t, filepath.Join(root, path))
	parents, err := git.CommitParents(ctx, revParseHead(t, root))
	require.NoError(t, err)
	require.Len(t, parents, 2)
}

func TestBehindRemoteWaitsForALocalBranchToBeSelected(t *testing.T) {
	root, git := initRepo(t)
	bare := addBareRemote(t, root)
	ctx := t.Context()
	branch, err := git.CurrentBranch(ctx)
	require.NoError(t, err)
	runGit(t, root, "push", "-q", "origin", branch)
	before := revParseHead(t, root)
	runGit(t, root, "commit", "-q", "--allow-empty", "-m", "remote release")
	tip := revParseHead(t, root)
	runGit(t, root, "push", "-q", "origin", branch)
	runGit(t, root, "symbolic-ref", "HEAD", "refs/heads/not-created-yet")
	defer runGit(t, root, "symbolic-ref", "HEAD", "refs/heads/"+branch)

	behind, err := git.BehindRemote(ctx, bare, branch)
	require.ErrorContains(t, err, "HEAD")
	require.False(t, behind)
	require.Equal(t, tip, gitAt(t, bare, nil, "rev-parse", "refs/heads/"+branch))

	runGit(t, root, "checkout", "-q", "--detach", before)
	behind, err = git.BehindRemote(ctx, bare, branch)
	require.NoError(t, err)
	require.True(t, behind)
	runGit(t, root, "checkout", "-q", branch)
	behind, err = git.BehindRemote(ctx, bare, branch)
	require.NoError(t, err)
	require.False(t, behind)
}

func TestControlHistoryMetadataKeepsTheWholeLinkTransition(t *testing.T) {
	root, git := initRepo(t)
	ctx := t.Context()
	source := revParseHead(t, root)
	const link = "sources/link"
	runGit(t, root, "update-index", "--add", "--cacheinfo", "160000,"+source+","+link)
	runGit(t, root, "commit", "-qm", "add linked source")
	tip := revParseHead(t, root)
	input := runGit(t, root, "log", "--topo-order", "--format=%x00"+controlHistoryMarker+"%x00%H%x00%P%x00%an%x00%ae%x00%B%x00",
		"--raw", "--root", "--no-abbrev", "--no-renames", "--diff-merges=first-parent", "-z", "HEAD")
	const raw = ":000000 160000"
	require.Contains(t, input, raw)
	withWideSeparator := strings.Replace(input, raw, ":000000\u2003160000", 1)
	history, err := parseControlGitlinkHistory(withWideSeparator)
	require.NoError(t, err)
	require.Len(t, history, 2)
	require.Equal(t, tip, history[0].SHA)
	require.Equal(t, GitlinkTransition{From: strings.Repeat("0", len(source)), To: source}, history[0].Gitlinks[link])

	withExtraField := strings.Replace(input, " A\x00"+link+"\x00", " A extra\x00"+link+"\x00", 1)
	require.NotEqual(t, input, withExtraField)
	history, err = parseControlGitlinkHistory(withExtraField)
	require.ErrorContains(t, err, "malformed control history raw metadata")
	require.Empty(t, history)
	history, err = git.ControlGitlinkHistory(ctx)
	require.NoError(t, err)
	require.Equal(t, tip, history[0].SHA)
	require.Equal(t, source, history[0].Gitlinks[link].To)
}
