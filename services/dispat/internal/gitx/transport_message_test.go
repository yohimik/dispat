// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"os/exec"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeMessageByProcesses writes the same message the way the transport did
// before, one git process per object, under the stamp of the commit it is
// compared with.
func writeMessageByProcesses(t *testing.T, root string, git *LocalGitx, message TransportMessage, stamp string) string {
	t.Helper()
	plumbing := NewPlumbing(git)
	document := plumbing.HashObject(t.Context(), strings.NewReader(string(message.Document)))
	signature := plumbing.HashObject(t.Context(), strings.NewReader(message.Signature))
	inner := plumbing.MakeTree(t.Context(), []TreeEntry{
		{Mode: TreeModeFile, Type: "blob", OID: document, Name: message.Kind + ".json"},
		{Mode: TreeModeFile, Type: "blob", OID: signature, Name: message.Kind + ".sig"},
	})
	tree := plumbing.MakeTree(t.Context(), append([]TreeEntry{
		{Mode: TreeModeDir, Type: "tree", OID: inner, Name: message.Folder}}, message.Carried...))
	require.NoError(t, plumbing.Err())
	args := []string{"commit-tree", tree}
	for _, parent := range message.Parents {
		args = append(args, "-p", parent)
	}
	command := exec.Command("git", append([]string{"-C", root}, append(args, "-m", transportMessagePrefix+message.Kind)...)...)
	command.Env = append(command.Environ(), "GIT_AUTHOR_NAME="+TransportIdentityName, "GIT_AUTHOR_EMAIL="+TransportIdentityEmail,
		"GIT_AUTHOR_DATE="+stamp, "GIT_COMMITTER_NAME="+TransportIdentityName,
		"GIT_COMMITTER_EMAIL="+TransportIdentityEmail, "GIT_COMMITTER_DATE="+stamp)
	out, err := command.CombinedOutput()
	require.NoError(t, err, "%s", out)
	return strings.TrimSpace(string(out))
}

func commitStamp(t *testing.T, root, commit string) string {
	t.Helper()
	for _, line := range strings.Split(runGit(t, root, "cat-file", "-p", commit), "\n") {
		if _, stamp, found := strings.Cut(line, "> "); found && strings.HasPrefix(line, "author ") {
			return stamp
		}
	}
	t.Fatal("the commit has no author line")
	return ""
}

// TestTransportMessageMatchesTheObjectsGitWrites: in a store left to git, one
// pack written by one unpack-objects holds exactly the objects that
// hash-object, mktree and commit-tree wrote for the same message, in a SHA-1
// and a SHA-256 repository, with carried entries git sorts specially (a file
// and a folder whose names share a prefix), an executable and a symlink, and
// two parents.
func TestTransportMessageMatchesTheObjectsGitWrites(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			root := t.TempDir()
			runGit(t, root, "init", "-q", "--object-format="+format)
			runGit(t, root, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "one")
			first := strings.TrimSpace(runGit(t, root, "rev-parse", "HEAD"))
			runGit(t, root, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "two")
			second := strings.TrimSpace(runGit(t, root, "rev-parse", "HEAD"))
			git := &LocalGitx{Dir: root}
			blob := NewPlumbing(git).HashObject(t.Context(), strings.NewReader("output\n"))
			folder := NewPlumbing(git).MakeTree(t.Context(), []TreeEntry{{Mode: TreeModeFile, Type: "blob", OID: blob, Name: "x"}})
			message := TransportMessage{Kind: "choreography-claim", Folder: "dispat", Document: []byte(`{"a":1}`),
				Signature: "signature", Parents: []string{second, first}, Carried: []TreeEntry{
					{Mode: TreeModeFile, Type: "blob", OID: blob, Name: "a.b"},
					{Mode: TreeModeDir, Type: "tree", OID: folder, Name: "a"},
					{Mode: "100755", Type: "blob", OID: blob, Name: "run"},
					{Mode: "120000", Type: "blob", OID: blob, Name: "link"},
				}}
			written, err := git.WriteTransportMessage(t.Context(), message)
			require.NoError(t, err)
			assert.Equal(t, writeMessageByProcesses(t, root, git, message, commitStamp(t, root, written)), written)
			runGit(t, root, "fsck", "--strict", "--no-dangling")
		})
	}
}

// TestTransportMessageRefusesMissingObjects: as mktree and commit-tree did,
// the write refuses a carried entry or a parent the store does not hold, and
// a duplicate parent.
func TestTransportMessageRefusesMissingObjects(t *testing.T) {
	root, git := initRepo(t)
	head := strings.TrimSpace(runGit(t, root, "rev-parse", "HEAD"))
	missing := strings.Repeat("a", 40)
	for name, message := range map[string]TransportMessage{
		"missing parent":   {Parents: []string{missing}},
		"duplicate parent": {Parents: []string{head, head}},
		"missing entry":    {Carried: []TreeEntry{{Mode: TreeModeFile, Type: "blob", OID: missing, Name: "x"}}},
		"two-level name":   {Carried: []TreeEntry{{Mode: TreeModeFile, Type: "blob", OID: head, Name: "a/b"}}},
	} {
		t.Run(name, func(t *testing.T) {
			message.Kind, message.Folder, message.Document, message.Signature = "slot", "dispat", []byte("{}"), "s"
			_, err := git.WriteTransportMessage(t.Context(), message)
			require.Error(t, err)
		})
	}
}

// BenchmarkTransportMessageWrite reports the git processes one signed
// message costs: written in this process, as a store that keeps a shared
// object reader does, written as one pack, and written one process per object.
func BenchmarkTransportMessageWrite(b *testing.B) {
	root := b.TempDir()
	out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput()
	if err != nil {
		b.Fatalf("%s", out)
	}
	git := &LocalGitx{Dir: root}
	message := TransportMessage{Kind: "choreography-ledger", Folder: "dispat", Signature: "signature"}
	report := func(b *testing.B, write func(int)) {
		before := GitInvocations()
		for index := range b.N {
			write(index)
		}
		b.ReportMetric(float64(GitInvocations()-before)/float64(b.N), "git-invocations/message")
	}
	b.Run("in-process", func(b *testing.B) {
		sharing := &LocalGitx{Dir: root}
		sharing.RememberImmutableObjects()
		defer sharing.CloseObjectReader()
		report(b, func(index int) {
			message.Document = []byte("in process " + strconv.Itoa(index))
			if _, err := sharing.WriteTransportMessage(b.Context(), message); err != nil {
				b.Fatal(err)
			}
		})
	})
	b.Run("one-pack", func(b *testing.B) {
		report(b, func(index int) {
			message.Document = []byte(strconv.Itoa(index))
			if _, err := git.WriteTransportMessage(b.Context(), message); err != nil {
				b.Fatal(err)
			}
		})
	})
	b.Run("process-per-object", func(b *testing.B) {
		report(b, func(index int) {
			plumbing := NewPlumbing(git)
			document := plumbing.HashObject(b.Context(), strings.NewReader(strconv.Itoa(index)))
			signature := plumbing.HashObject(b.Context(), strings.NewReader(message.Signature))
			inner := plumbing.MakeTree(b.Context(), []TreeEntry{
				{Mode: TreeModeFile, Type: "blob", OID: document, Name: message.Kind + ".json"},
				{Mode: TreeModeFile, Type: "blob", OID: signature, Name: message.Kind + ".sig"}})
			tree := plumbing.MakeTree(b.Context(), []TreeEntry{{Mode: TreeModeDir, Type: "tree", OID: inner, Name: message.Folder}})
			plumbing.CommitTree(b.Context(), tree, nil, message.Kind)
			if plumbing.Err() != nil {
				b.Fatal(plumbing.Err())
			}
		})
	})
}
