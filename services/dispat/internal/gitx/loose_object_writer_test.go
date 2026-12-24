// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bufio"
	"bytes"
	"compress/zlib"
	"context"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const looseObjectTestReaderIdle = time.Hour

// looseObjectFixture is one repository whose handle keeps a shared reader, as
// a mailbox's does, with two commits, a blob, a script and a folder to name.
type looseObjectFixture struct {
	root, first, second, blob, folder string
	git                               *LocalGitx
	log                               *bytes.Buffer
}

func newLooseObjectFixture(t *testing.T, format string) looseObjectFixture {
	t.Helper()
	fixture := looseObjectFixture{root: t.TempDir(), log: &bytes.Buffer{}}
	runGit(t, fixture.root, "init", "-q", "--object-format="+format)
	// A handle may be used by several goroutines, and the buffer may not.
	fixture.git = &LocalGitx{Dir: fixture.root, Log: zerolog.New(zerolog.SyncWriter(fixture.log))}
	fixture.git.RememberImmutableObjects()
	fixture.git.objectBatch().idleTimeout = looseObjectTestReaderIdle
	t.Cleanup(fixture.git.CloseObjectReader)
	plumbing := NewPlumbing(fixture.git)
	fixture.blob = plumbing.HashObject(t.Context(), strings.NewReader("output\n"))
	fixture.folder = plumbing.MakeTree(t.Context(), []TreeEntry{{Mode: TreeModeFile, Type: "blob", OID: fixture.blob, Name: "x"}})
	fixture.first = plumbing.CommitTree(t.Context(), fixture.folder, nil, "first")
	fixture.second = plumbing.CommitTree(t.Context(), fixture.folder, []string{fixture.first}, "second")
	require.NoError(t, plumbing.Err())
	return fixture
}

// listFanOutFolders is the loose object folders an objects directory has.
func listFanOutFolders(t *testing.T, objects string) map[string]bool {
	t.Helper()
	entries, err := os.ReadDir(objects)
	require.NoError(t, err)
	folders := map[string]bool{}
	for _, entry := range entries {
		if _, err := hex.DecodeString(entry.Name()); err == nil && len(entry.Name()) == looseObjectFolderNameLength {
			folders[entry.Name()] = true
		}
	}
	return folders
}

func (f looseObjectFixture) message() TransportMessage {
	return TransportMessage{Kind: "choreography-claim", Folder: "dispat", Document: []byte(`{"a":1}`),
		Signature: "signature", Parents: []string{f.second, f.first}, Carried: []TreeEntry{
			{Mode: TreeModeFile, Type: "blob", OID: f.blob, Name: "a.b"},
			{Mode: TreeModeDir, Type: "tree", OID: f.folder, Name: "a"},
			{Mode: "100755", Type: "blob", OID: f.blob, Name: "run"},
		}}
}

// write writes a message and answers the git processes it cost.
func (f looseObjectFixture) write(t *testing.T, message TransportMessage) (string, uint64) {
	t.Helper()
	before := GitInvocations()
	oid, err := f.git.WriteTransportMessage(t.Context(), message)
	require.NoError(t, err)
	return oid, GitInvocations() - before
}

// objects is every object file of the store, with its raw content.
func (f looseObjectFixture) objects(t *testing.T) map[string]string {
	t.Helper()
	found := map[string]string{}
	root := filepath.Join(f.root, ".git", "objects")
	require.NoError(t, filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		content, err := os.ReadFile(path)
		found[strings.ReplaceAll(strings.TrimPrefix(path, root), string(filepath.Separator), "")] = string(content)
		return err
	}))
	return found
}

func (f looseObjectFixture) writer(t *testing.T) *looseObjectWriter {
	t.Helper()
	writer, isLoose := f.git.preferredObjectWriter(t.Context()).(*looseObjectWriter)
	require.True(t, isLoose, "this store is written in process")
	return writer
}

// oneBlobWrite is a write of one object no tree or commit names.
func oneBlobWrite(content string) transportObjectWrite {
	return transportObjectWrite{kind: "slot", format: transportObjectFormatSHA1,
		objects: []transportObject{newTransportObject(transportObjectFormatSHA1, transportBlobKind, []byte(content))}}
}

func decodeLooseObject(t *testing.T, file string) string {
	t.Helper()
	reader, err := zlib.NewReader(strings.NewReader(file))
	require.NoError(t, err)
	content, err := io.ReadAll(reader)
	require.NoError(t, err)
	return string(content)
}

// TestLooseObjectsAreTheObjectsGitWrites: a message written without a git
// process has the ids, the raw bytes, the file modes and the folder modes of
// the one git's own commands write in a twin repository.
func TestLooseObjectsAreTheObjectsGitWrites(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) {
			fixture := newLooseObjectFixture(t, format)
			twin := looseObjectFixture{root: t.TempDir()}
			runGit(t, twin.root, "init", "-q", "--object-format="+format)
			require.NoError(t, os.RemoveAll(filepath.Join(twin.root, ".git", "objects")))
			require.NoError(t, exec.Command("cp", "-Rp", filepath.Join(fixture.root, ".git", "objects"), filepath.Join(twin.root, ".git")).Run())
			twin.git = &LocalGitx{Dir: twin.root}
			before := len(fixture.objects(t))

			written, _ := fixture.write(t, fixture.message())
			byGit := writeMessageByProcesses(t, twin.root, twin.git, fixture.message(), commitStamp(t, fixture.root, written))

			require.Equal(t, byGit, written)
			ours, theirs := fixture.objects(t), twin.objects(t)
			require.Len(t, ours, before+5)
			require.Len(t, theirs, len(ours))
			for oid, file := range theirs {
				require.Contains(t, ours, oid)
				assert.Equal(t, decodeLooseObject(t, file), decodeLooseObject(t, ours[oid]), oid)
				for _, path := range []string{filepath.Join(oid[:2], oid[2:]), oid[:2]} {
					want, err := os.Stat(filepath.Join(twin.root, ".git", "objects", path))
					require.NoError(t, err)
					got, err := os.Stat(filepath.Join(fixture.root, ".git", "objects", path))
					require.NoError(t, err)
					assert.Equal(t, want.Mode(), got.Mode(), path)
				}
			}
			runGit(t, fixture.root, "fsck", "--strict", "--no-dangling")
			assert.Contains(t, fixture.log.String(), looseObjectWrittenMessage)
		})
	}
}

// TestLooseObjectWriteStartsNoGitProcess: once the store is described and its
// reader runs, a message costs no git process, and a traced run names every
// object with its kind, id, message and duration.
func TestLooseObjectWriteStartsNoGitProcess(t *testing.T) {
	fixture := newLooseObjectFixture(t, "sha1")
	fixture.write(t, fixture.message())
	fixture.log.Reset()
	message := fixture.message()
	message.Document = []byte(`{"a":2}`)

	oid, processes := fixture.write(t, message)

	assert.Zero(t, processes)
	assert.Equal(t, 1, fixture.git.objectBatch().starts)
	lines := strings.Split(strings.TrimSpace(fixture.log.String()), "\n")
	require.Len(t, lines, 5, "one line for each object")
	for _, line := range lines {
		assert.Contains(t, line, `"level":"trace"`)
		assert.Contains(t, line, `"took":`)
		assert.Contains(t, line, `"dispat transport choreography-claim"`)
	}
	assert.Contains(t, lines[4], `"args":["write-object","commit","`+oid+`"`)
	assert.Contains(t, lines[1], `"existing":true`, "the signature is the first message's")
	assert.Contains(t, lines[0], `"existing":false`)
}

// TestTreeAndCommitContentMatchGitForEveryShape: the content a message's
// trees and commits are made of is what mktree and commit-tree write, for the
// shapes the messages of today do not all use.
func TestTreeAndCommitContentMatchGitForEveryShape(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		fixture := newLooseObjectFixture(t, format)
		file := func(name string) TreeEntry {
			return TreeEntry{Mode: "100644", Type: "blob", OID: fixture.blob, Name: name}
		}
		folder := func(name string) TreeEntry {
			return TreeEntry{Mode: "040000", Type: "tree", OID: fixture.folder, Name: name}
		}
		for name, entries := range map[string][]TreeEntry{
			"empty": nil,
			"every mode": {file("f"), folder("d"), {Mode: "100755", Type: "blob", OID: fixture.blob, Name: "x"},
				{Mode: "120000", Type: "blob", OID: fixture.blob, Name: "l"},
				{Mode: "160000", Type: "commit", OID: fixture.first, Name: "g"}},
			"a folder sorts as if its name ended in a slash": {folder("a"), file("a.b"), file("a-b"), file("a0"), folder("a.c")},
			"a folder whose mode has no leading zero": {
				{Mode: "40000", Type: "tree", OID: fixture.folder, Name: "a"}, file("a.b"), file("a0")},
			"unusual names": {file("with space"), file("caf\u00e9"), file("\xff\xfe"), file("line\nbreak"),
				file("tab\tand\x01"), file(`"quoted"`), file(" "), file("~")},
		} {
			t.Run(format+"/"+name, func(t *testing.T) {
				plumbing := NewPlumbing(fixture.git)
				want := plumbing.MakeTree(t.Context(), entries)
				require.NoError(t, plumbing.Err())
				content, err := formatTreeContent(entries)
				require.NoError(t, err)
				assert.Equal(t, want, formatObjectID(format, "tree", content))
				assert.Equal(t, runGit(t, fixture.root, "cat-file", "tree", want), string(content))
			})
		}
		many := []string{fixture.first, fixture.second}
		for index := range 40 {
			many = append(many, writeCommitAt(t, fixture.root, fixture.folder, nil, "many "+strconv.Itoa(index)))
		}
		now := time.Unix(1700000000, 0)
		for name, parents := range map[string][]string{
			"no parent": nil, "one parent": many[:1], "two parents": many[:2], "many parents": many,
		} {
			t.Run(format+"/"+name, func(t *testing.T) {
				want := writeCommitAt(t, fixture.root, fixture.folder, parents, transportMessagePrefix+"kind")
				content := formatTransportCommitContent(fixture.folder, parents, "kind", now)
				assert.Equal(t, want, formatObjectID(format, "commit", content))
				assert.Equal(t, runGit(t, fixture.root, "cat-file", "commit", want), string(content))
				assert.True(t, bytes.HasSuffix(content, []byte("\n\ndispat transport kind\n")))
			})
		}
		// commit-tree drops a repeated parent with a warning. A message
		// states its exact parents, so it refuses one instead.
		dropped := writeCommitAt(t, fixture.root, fixture.folder, []string{fixture.first, fixture.first}, "x")
		assert.Equal(t, 1, strings.Count(runGit(t, fixture.root, "cat-file", "commit", dropped), "parent "))
	}
}

func writeCommitAt(t *testing.T, root, tree string, parents []string, text string) string {
	t.Helper()
	args := []string{"-C", root, "commit-tree", tree}
	for _, parent := range parents {
		args = append(args, "-p", parent)
	}
	command := exec.Command("git", append(args, "-m", text)...)
	command.Env = append(command.Environ(), formatTransportIdentity(time.Unix(1700000000, 0))...)
	out, err := command.Output()
	require.NoError(t, err)
	return strings.TrimSpace(string(out))
}

// TestLooseObjectWriterWritesNothingItCannotProve: a message git refuses, and
// one whose rules only git knows, is declined with its reason before any
// object is written; the public write then has git's own answer.
func TestLooseObjectWriterWritesNothingItCannotProve(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		t.Run(format, func(t *testing.T) { testWriterRefusals(t, format) })
	}
}

type writerRefusal struct {
	change       func(*TransportMessage)
	reason       string
	isGitWriting bool
}

func testWriterRefusals(t *testing.T, format string) {
	missing := formatObjectID(format, "blob", []byte("missing"))
	carry := func(mode, oid, name string) func(*TransportMessage) {
		return func(message *TransportMessage) {
			message.Carried = []TreeEntry{{Mode: mode, Type: "blob", OID: oid, Name: name}}
		}
	}
	fixture := newLooseObjectFixture(t, format)
	tag := strings.TrimSpace(runGitInput(t, fixture.root, "object "+fixture.first+"\ntype commit\ntag t\ntagger a <a@a> 0 +0000\n\nt\n", "mktag"))
	refusals := map[string]writerRefusal{
		"a missing parent":          {func(m *TransportMessage) { m.Parents = []string{missing} }, "does not hold " + missing + " as a commit", false},
		"a parent that is a tree":   {func(m *TransportMessage) { m.Parents = []string{fixture.folder} }, "as a commit", false},
		"a parent that is a blob":   {func(m *TransportMessage) { m.Parents = []string{fixture.blob} }, "as a commit", false},
		"a parent that is a tag":    {func(m *TransportMessage) { m.Parents = []string{tag} }, "as a commit", false},
		"a missing file":            {carry("100644", missing, "x"), "does not hold " + missing + " as a blob", false},
		"a missing folder":          {carry("040000", missing, "x"), "as a tree", false},
		"a file that is a folder":   {carry("100644", fixture.folder, "x"), "as a blob", false},
		"a folder that is a file":   {carry("040000", fixture.blob, "x"), "as a tree", false},
		"a script that is a commit": {carry("100755", fixture.first, "x"), "as a blob", false},
		"a link":                    {carry("120000", fixture.blob, "x"), "rules of its own", true},
		"a link that is a folder":   {carry("120000", fixture.folder, "x"), "rules of its own", false},
		"its own folder as a file": {func(m *TransportMessage) {
			carry("100644", describeInnerTree(format, *m).oid, "x")(m)
		}, "needs a blob, and the message's own object", false},
		"its own document as a folder": {func(m *TransportMessage) {
			carry("040000", formatObjectID(format, "blob", m.Document), "x")(m)
		}, "needs a tree, and the message's own object", false},
		"the null object":           {carry("100644", strings.Repeat("0", len(missing)), "x"), "as a blob", false},
		"a group-writable file":     {carry("100664", fixture.blob, "x"), "rules of its own", true},
		"a folder named .git":       {carry("040000", fixture.folder, ".git"), "rules of its own", false},
		"a short name of .git":      {carry("040000", fixture.folder, "GIT~1"), "rules of its own", false},
		"a hidden spelling of .git": {carry("040000", fixture.folder, ".g\u200cit"), "rules of its own", false},
		"a dot":                     {carry("040000", fixture.folder, "."), "rules of its own", false},
		"two dots":                  {carry("040000", fixture.folder, ".."), "rules of its own", false},
		"a .gitmodules link":        {carry("120000", fixture.blob, ".gitmodules"), "rules of its own", false},
		"a .git behind a backslash": {carry("100644", fixture.blob, `a\.git`), "rules of its own", false},
		"a submodule":               {carry("160000", missing, "x"), "rules of its own", true},
		"a name with a space":       {carry("100644", fixture.blob, "a b"), "rules of its own", true},
		"a very long name":          {carry("100644", fixture.blob, strings.Repeat("n", 256)), "rules of its own", true},
		"an object above the bound": {func(m *TransportMessage) { m.Document = make([]byte, looseObjectMaximumBytes+1) }, "are written here", true},
	}
	if format == "sha1" {
		refusals["a 64-digit id in a SHA-1 store"] = writerRefusal{carry("100644", strings.Repeat("a", 64), "x"), "as a blob", false}
	} else {
		refusals["a 40-digit id in a SHA-256 store"] = writerRefusal{carry("100644", strings.Repeat("a", 40), "x"), "as a blob", false}
		// Git reads the beginning of an id as the whole of it.
		refusals["a file's id cut to 40 digits"] = writerRefusal{carry("100644", fixture.blob[:40], "x"), "could not be looked up", false}
		refusals["a parent's id cut to 40 digits"] = writerRefusal{func(m *TransportMessage) { m.Parents = []string{fixture.first[:40]} }, "could not be looked up", false}
	}
	for name, row := range refusals {
		t.Run(name, func(t *testing.T) {
			message := fixture.message()
			message.Document, message.Carried = []byte(name), nil
			row.change(&message)
			before := fixture.objects(t)
			request := describeMessageWrite(format, message)

			err := fixture.writer(t).writeObjects(t.Context(), request)
			require.ErrorIs(t, err, errObjectWriteLeftToGit)
			require.ErrorContains(t, err, row.reason)
			assert.Len(t, fixture.objects(t), len(before), "nothing was written")

			fixture.log.Reset()
			_, err = fixture.git.WriteTransportMessage(t.Context(), message)
			if row.isGitWriting {
				require.NoError(t, err)
				assert.Equal(t, 1, strings.Count(fixture.log.String(), transportWriteLeftToGitLogMessage), "one line says why")
				assert.Contains(t, fixture.log.String(), row.reason)
				return
			}
			require.Error(t, err)
			require.NotErrorIs(t, err, errObjectWriteLeftToGit, "the refusal is git's")
		})
	}
}

// describeMessageWrite is a write whose root carries the message's entries
// alone, so a row tests the writer and not the content builders.
func describeMessageWrite(format string, message TransportMessage) transportObjectWrite {
	return transportObjectWrite{kind: message.Kind, format: format, entries: message.Carried, parents: message.Parents,
		objects: []transportObject{newTransportObject(format, transportBlobKind, message.Document), describeInnerTree(format, message)}}
}

// describeInnerTree is the folder that holds the message's document and its
// signature.
func describeInnerTree(format string, message TransportMessage) transportObject {
	content, _ := formatTreeContent([]TreeEntry{
		{Mode: TreeModeFile, OID: formatObjectID(format, "blob", message.Document), Name: message.Kind + ".json"},
		{Mode: TreeModeFile, OID: formatObjectID(format, "blob", []byte(message.Signature)), Name: message.Kind + ".sig"}})
	return newTransportObject(format, transportTreeKind, content)
}

func writeLargeBlob(t *testing.T, root string) string {
	t.Helper()
	return strings.TrimSpace(runGitInput(t, root, strings.Repeat("0", looseObjectMaximumBytes+1), "hash-object", "-w", "--stdin"))
}

func runGitInput(t *testing.T, root, input string, args ...string) string {
	t.Helper()
	command := exec.Command("git", append([]string{"-C", root}, args...)...)
	command.Stdin = strings.NewReader(input)
	out, err := command.CombinedOutput()
	require.NoError(t, err, "%s", out)
	return string(out)
}

// TestTransportMessageRefusesOneNameForAFileAndAFolder: the two sort apart,
// so a check of neighbours alone misses them; git's strict check does not.
func TestTransportMessageRefusesOneNameForAFileAndAFolder(t *testing.T) {
	fixture := newLooseObjectFixture(t, "sha1")
	message := fixture.message()
	message.Carried = []TreeEntry{{Mode: TreeModeFile, OID: fixture.blob, Name: "a"},
		{Mode: TreeModeFile, OID: fixture.blob, Name: "a.b"}, {Mode: TreeModeDir, OID: fixture.folder, Name: "a"}}
	_, err := fixture.git.WriteTransportMessage(t.Context(), message)
	require.ErrorContains(t, err, `tree entry "a" appears twice`)
}

// TestStoreSettingsDecideWhoWritesItsObjects: a setting or an extension that
// changes how git stores an object leaves the store to git, which honours it;
// the others do not.
func TestStoreSettingsDecideWhoWritesItsObjects(t *testing.T) {
	for setting, value := range map[string]string{
		"core.fsync": "loose-object", "core.fsyncMethod": "batch", "core.fsyncObjectFiles": "true",
		"core.sharedRepository": "group", "core.compression": "9", "core.looseCompression": "0",
		"core.createObject": "rename", "extensions.preciousObjects": "true",
	} {
		t.Run(setting, func(t *testing.T) {
			fixture := newLooseObjectFixture(t, "sha1")
			if strings.HasPrefix(setting, "extensions.") {
				runGit(t, fixture.root, "config", "core.repositoryFormatVersion", "1")
			}
			runGit(t, fixture.root, "config", setting, value)
			objects := filepath.Join(fixture.root, ".git", "objects")
			before := listFanOutFolders(t, objects)
			oid, processes := fixture.write(t, fixture.message())
			assert.Positive(t, processes)
			assert.Contains(t, fixture.log.String(), "the setting "+strings.ToLower(setting))
			assert.Contains(t, fixture.log.String(), `"unpack-objects"`)
			assert.NotContains(t, fixture.log.String(), looseObjectWrittenMessage)
			if setting == "core.sharedRepository" {
				// The fixture's own objects were written before the setting,
				// so only a folder this write made shows what git made of it.
				made := 0
				for name := range listFanOutFolders(t, objects) {
					if before[name] {
						continue
					}
					made++
					info, err := os.Stat(filepath.Join(objects, name))
					require.NoError(t, err)
					assert.NotZero(t, info.Mode().Perm()&0o020, "the group may write the folder %s", name)
				}
				assert.Positive(t, made, "the write of %s made a folder", oid)
			}
		})
	}
	for setting, value := range map[string]string{"extensions.worktreeConfig": "true", "gc.auto": "0", "user.name": "x"} {
		t.Run(setting, func(t *testing.T) {
			fixture := newLooseObjectFixture(t, "sha1")
			runGit(t, fixture.root, "config", "core.repositoryFormatVersion", "1")
			runGit(t, fixture.root, "config", setting, value)
			fixture.write(t, fixture.message())
			assert.Contains(t, fixture.log.String(), looseObjectWrittenMessage)
		})
	}
}

// TestStoreSettingsOfTheEnvironmentAreHonoured: git reads settings from the
// environment as well. The question what is set has the answer unpack-objects
// goes by, except under GIT_CONFIG, which only `git config` reads: the store
// is then left to git.
func TestStoreSettingsOfTheEnvironmentAreHonoured(t *testing.T) {
	folder := t.TempDir()
	syncing, plain := filepath.Join(folder, "syncing"), filepath.Join(folder, "plain")
	require.NoError(t, os.WriteFile(syncing, []byte("[core]\n\tfsync = loose-object\n"), 0o600))
	require.NoError(t, os.WriteFile(plain, []byte("[user]\n\tname = x\n"), 0o600))
	for name, row := range map[string]struct {
		env       map[string]string
		isSyncing bool
		reason    string
	}{
		"GIT_CONFIG_COUNT": {env: map[string]string{"GIT_CONFIG_COUNT": "1",
			"GIT_CONFIG_KEY_0": "core.fsync", "GIT_CONFIG_VALUE_0": "all"}, reason: "the setting core.fsync"},
		"GIT_CONFIG_PARAMETERS": {env: map[string]string{"GIT_CONFIG_PARAMETERS": "'core.fsync=all'"}, reason: "the setting core.fsync"},
		"GIT_CONFIG_GLOBAL":     {env: map[string]string{"GIT_CONFIG_GLOBAL": syncing}, reason: "the setting core.fsync"},
		"GIT_CONFIG_SYSTEM": {env: map[string]string{"GIT_CONFIG_SYSTEM": syncing, "GIT_CONFIG_NOSYSTEM": "0"},
			reason: "the setting core.fsync"},
		"a GIT_CONFIG that hides a setting": {env: map[string]string{"GIT_CONFIG": plain}, isSyncing: true,
			reason: "GIT_CONFIG names the one configuration file"},
		"an empty GIT_CONFIG":                   {env: map[string]string{"GIT_CONFIG": ""}, reason: "GIT_CONFIG names the one configuration file"},
		"GIT_CONFIG_NOSYSTEM without a setting": {env: map[string]string{"GIT_CONFIG_SYSTEM": syncing, "GIT_CONFIG_NOSYSTEM": "1"}},
	} {
		t.Run(name, func(t *testing.T) {
			fixture := newLooseObjectFixture(t, "sha1")
			if row.isSyncing {
				runGit(t, fixture.root, "config", "core.fsync", "loose-object")
			}
			for variable, value := range row.env {
				t.Setenv(variable, value)
			}

			fixture.write(t, fixture.message())

			if row.reason == "" {
				assert.Contains(t, fixture.log.String(), looseObjectWrittenMessage)
				return
			}
			assert.Contains(t, fixture.log.String(), row.reason)
			assert.NotContains(t, fixture.log.String(), looseObjectWrittenMessage)
		})
	}
}

// TestStoreDescriptionExpires: a worker keeps one handle for days. A setting
// made meanwhile is honoured once the description has had its time, and the
// store is not described again before.
func TestStoreDescriptionExpires(t *testing.T) {
	fixture := newLooseObjectFixture(t, "sha1")
	fixture.write(t, fixture.message())
	runGit(t, fixture.root, "config", "core.fsync", "loose-object")
	message := fixture.message()
	message.Document = []byte(`{"a":2}`)
	_, processes := fixture.write(t, message)
	assert.Zero(t, processes, "the description is still young")

	holder := &fixture.git.looseObjects
	holder.describedAt = holder.describedAt.Add(-looseObjectStoreDescriptionLifetime)
	fixture.log.Reset()
	message.Document = []byte(`{"a":3}`)
	fixture.write(t, message)

	assert.Contains(t, fixture.log.String(), "the setting core.fsync")
	assert.NotContains(t, fixture.log.String(), looseObjectWrittenMessage)
}

// TestOnlyAVerifiedGitIsReplaced: what a git syncs by default is known for the
// releases it was verified for. Another one, or one that does not say which it
// is, writes its store itself.
func TestOnlyAVerifiedGitIsReplaced(t *testing.T) {
	for version, want := range map[string]bool{
		"git version 2.31.0": true, "git version 2.43.0": true, "git version 2.56.1": true,
		"git version 2.39.5 (Apple Git-154)": true, "git version 2.56.0.rc1": true,
		"git version 2.30.9": false, "git version 2.57.0": false, "git version 1.40.0": false, "git version 3.40.0": false,
		"git version 2": false, "git version x.y": false, "2.43.0": false, "": false,
	} {
		assert.Equal(t, want, isLooseObjectGitVersion(version), "%q", version)
	}
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	for answer, reason := range map[string]string{
		"git version 2.99.0": "syncs by default is not verified",
		"":                   "did not state its version",
	} {
		t.Run(answer, func(t *testing.T) {
			fixture := newLooseObjectFixture(t, "sha1")
			folder := t.TempDir()
			script := "#!/bin/sh\ncase \"$*\" in *--version) echo '" + answer + "' ;; *) exec '" + realGit + "' \"$@\" ;; esac\n"
			require.NoError(t, os.WriteFile(filepath.Join(folder, "git"), []byte(script), 0o755))
			t.Setenv("PATH", folder+string(os.PathListSeparator)+os.Getenv("PATH"))

			fixture.write(t, fixture.message())

			assert.Contains(t, fixture.log.String(), reason)
			assert.NotContains(t, fixture.log.String(), looseObjectWrittenMessage)
		})
	}
}

// standInGitVersion puts a git first on the path that states version and
// runs the real git for everything else.
func standInGitVersion(t *testing.T, version string) {
	t.Helper()
	realGit, err := exec.LookPath("git")
	require.NoError(t, err)
	folder := t.TempDir()
	script := "#!/bin/sh\ncase \"$*\" in *--version) echo '" + version + "' ;; *) exec '" + realGit + "' \"$@\" ;; esac\n"
	require.NoError(t, os.WriteFile(filepath.Join(folder, "git"), []byte(script), 0o755))
	t.Setenv("PATH", folder+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// TestANewerGitIsWarnedAboutOncePerStore: a git newer than the releases
// verified leaves every write to git processes, which a store warns about
// once, naming the git and the range verified, however often it is
// described again. The writes still land. An older git is no such news.
func TestANewerGitIsWarnedAboutOncePerStore(t *testing.T) {
	const newer = "git version 2.57.0"
	countWarnings := func(fixture looseObjectFixture) int {
		return strings.Count(fixture.log.String(), looseObjectStoreNewerGitMessage)
	}
	fixture := newLooseObjectFixture(t, "sha1")
	standInGitVersion(t, newer)
	for range 3 {
		commit, _ := fixture.write(t, fixture.message())
		types, err := fixture.git.readObjectTypes(t.Context(), []string{commit})
		require.NoError(t, err)
		require.Equal(t, []string{transportCommitKind}, types, "the write landed")
		fixture.git.looseObjects.mu.Lock()
		fixture.git.looseObjects.describedAt = time.Time{}
		fixture.git.looseObjects.mu.Unlock()
	}
	assert.Equal(t, 1, countWarnings(fixture), fixture.log.String())
	assert.Contains(t, fixture.log.String(), `"level":"warn","git":"`+newer+`","verified":"2.31-2.56"`)
	assert.NotContains(t, fixture.log.String(), looseObjectWrittenMessage)

	other := newLooseObjectFixture(t, "sha1")
	other.write(t, other.message())
	assert.Equal(t, 1, countWarnings(other), "each store warns once")

	older := newLooseObjectFixture(t, "sha1")
	standInGitVersion(t, "git version 2.30.9")
	older.write(t, older.message())
	assert.Zero(t, countWarnings(older))
}

// TestFirstMessageDescribesTheStoreOnce: the version, the settings and the
// place of the objects, whose answer holds the format as well, and the reader.
func TestFirstMessageDescribesTheStoreOnce(t *testing.T) {
	fixture := newLooseObjectFixture(t, "sha1")
	_, processes := fixture.write(t, fixture.message())
	assert.Equal(t, uint64(4), processes)
	assert.Equal(t, 1, strings.Count(fixture.log.String(), "--show-object-format"))
}

// TestAStoreLeftToGitSaysWhyOnce: a store git writes for good gives its reason
// at debug with the first message and at trace with each later one. A message
// git has to write is a decision of its own each time.
func TestAStoreLeftToGitSaysWhyOnce(t *testing.T) {
	collectLevels := func(fixture looseObjectFixture) []string {
		var levels []string
		for _, line := range strings.Split(fixture.log.String(), "\n") {
			if strings.Contains(line, transportWriteLeftToGitLogMessage) {
				level, _, _ := strings.Cut(strings.TrimPrefix(line, `{"level":"`), `"`)
				levels = append(levels, level)
			}
		}
		return levels
	}
	left := newLooseObjectFixture(t, "sha1")
	runGit(t, left.root, "config", "core.fsync", "loose-object")
	for range 3 {
		left.write(t, left.message())
	}
	assert.Equal(t, []string{"debug", "trace", "trace"}, collectLevels(left))

	mixed := newLooseObjectFixture(t, "sha1")
	message := mixed.message()
	message.Carried[0].Name = "a name with spaces"
	for range 2 {
		mixed.write(t, message)
	}
	assert.Equal(t, []string{"debug", "debug"}, collectLevels(mixed))
}

// TestAnObjectTooLargeToReadPastIsAskedForOnce: a loose object the message
// names is known by its own header, so one too large for the reader to read
// past costs no process; a packed one is asked for once, and the size is the
// same on any reader, so the message costs the git process that writes it
// and no second reader.
func TestAnObjectTooLargeToReadPastIsAskedForOnce(t *testing.T) {
	fixture := newLooseObjectFixture(t, "sha1")
	fixture.write(t, fixture.message())
	message := fixture.message()
	message.Carried[0].OID = writeLargeBlob(t, fixture.root)

	_, processes := fixture.write(t, message)
	assert.Zero(t, processes, "the loose blob was named by its header")

	runGit(t, fixture.root, "update-ref", "refs/keep-large", message.Carried[0].OID)
	runGit(t, fixture.root, "repack", "-adq")
	message.Document = []byte("another document")
	_, processes = fixture.write(t, message)
	assert.Equal(t, uint64(1), processes)
}

// TestGitSyncsNoLooseObjectUnlessTold holds the reason the writer syncs
// nothing: the unpack-objects it replaces syncs no object by default, and
// does when core.fsync says so. Git reports its syncs since 2.36.
func TestGitSyncsNoLooseObjectUnlessTold(t *testing.T) {
	countSyncs := func(overrides ...string) string {
		fixture := newLooseObjectFixture(t, "sha1")
		pack, err := formatTransportPack("sha1", oneBlobWrite("synced").objects)
		require.NoError(t, err)
		trace := filepath.Join(t.TempDir(), "trace")
		command := exec.Command("git", append(append([]string{"-C", fixture.root}, overrides...), "unpack-objects", "-q", "--strict")...)
		command.Stdin, command.Env = bytes.NewReader(pack), append(command.Environ(), "GIT_TRACE2_EVENT="+trace)
		out, err := command.CombinedOutput()
		require.NoError(t, err, "%s", out)
		content, err := os.ReadFile(trace)
		require.NoError(t, err)
		return string(content)
	}
	if !strings.Contains(countSyncs("-c", "core.fsync=loose-object"), `"category":"fsync"`) {
		t.Skip("this git does not report its syncs")
	}
	assert.NotContains(t, countSyncs(), `"category":"fsync"`)
}

// TestLooseObjectsGoWhereGitKeepsThem: a bare store, a linked worktree and a
// store named by GIT_OBJECT_DIRECTORY.
func TestLooseObjectsGoWhereGitKeepsThem(t *testing.T) {
	write := func(t *testing.T, dir, objects string) {
		t.Helper()
		var log bytes.Buffer
		git := &LocalGitx{Dir: dir, Log: zerolog.New(&log)}
		git.RememberImmutableObjects()
		defer git.CloseObjectReader()
		oid, err := git.WriteTransportMessage(t.Context(), TransportMessage{Kind: "slot", Folder: "dispat",
			Document: []byte("{}"), Signature: "s"})
		require.NoError(t, err)
		assert.Contains(t, log.String(), looseObjectWrittenMessage)
		assert.FileExists(t, filepath.Join(objects, oid[:2], oid[2:]))
		assert.Equal(t, "commit\n", runGit(t, dir, "cat-file", "-t", oid))
	}
	t.Run("bare", func(t *testing.T) {
		dir := t.TempDir()
		runGit(t, dir, "init", "-q", "--bare")
		write(t, dir, filepath.Join(dir, "objects"))
	})
	t.Run("linked worktree", func(t *testing.T) {
		fixture := newLooseObjectFixture(t, "sha1")
		linked := filepath.Join(t.TempDir(), "linked")
		runGit(t, fixture.root, "worktree", "add", "-q", "--detach", linked, fixture.first)
		write(t, linked, filepath.Join(fixture.root, ".git", "objects"))
	})
	t.Run("GIT_OBJECT_DIRECTORY", func(t *testing.T) {
		fixture, elsewhere := newLooseObjectFixture(t, "sha1"), t.TempDir()
		t.Setenv("GIT_OBJECT_DIRECTORY", elsewhere)
		write(t, fixture.root, elsewhere)
	})
}

// TestExistingObjectsAreRenewedAndNotRewritten: a loose object the store has
// keeps its file and gets a new time, as git's own write does. A packed one
// is left to git, and gets no loose copy.
func TestExistingObjectsAreRenewedAndNotRewritten(t *testing.T) {
	fixture := newLooseObjectFixture(t, "sha1")
	request := oneBlobWrite("held")
	require.NoError(t, fixture.writer(t).writeObjects(t.Context(), request))
	path := fixture.writer(t).formatObjectPath(request.objects[0].oid)
	old := time.Now().Add(-24 * time.Hour)
	require.NoError(t, os.Chtimes(path, old, old))
	before, err := os.Stat(path)
	require.NoError(t, err)

	require.NoError(t, fixture.writer(t).writeObjects(t.Context(), request))
	after, err := os.Stat(path)
	require.NoError(t, err)
	assert.True(t, os.SameFile(before, after), "the file was not replaced")
	assert.Greater(t, after.ModTime().Unix(), old.Unix(), "a collection does not expire it")

	runGit(t, fixture.root, "update-ref", "refs/keep", request.objects[0].oid)
	runGit(t, fixture.root, "repack", "-adq")
	require.NoFileExists(t, path)
	require.ErrorContains(t, fixture.writer(t).writeObjects(t.Context(), request), "outside its loose objects")
	require.NoError(t, fixture.git.objectWriter(t.Context()).writeObjects(t.Context(), request))
	assert.NoFileExists(t, path)
}

// TestWrittenObjectsAreSeenByARunningReader: the shared reader was started
// before the message existed and answers its commit without a restart.
func TestWrittenObjectsAreSeenByARunningReader(t *testing.T) {
	fixture := newLooseObjectFixture(t, "sha1")
	_, err := fixture.git.CommitParents(t.Context(), fixture.first)
	require.NoError(t, err)
	oid, _ := fixture.write(t, fixture.message())
	parents, err := fixture.git.CommitParents(t.Context(), oid)
	require.NoError(t, err)
	assert.Equal(t, []string{fixture.second, fixture.first}, parents)
	assert.Equal(t, 1, fixture.git.objectBatch().starts)
	assert.Equal(t, "commit\n", runGit(t, fixture.root, "cat-file", "-t", oid))
}

// TestConcurrentLooseObjectWrites: goroutines on two handles of one store,
// and git beside them, write the same objects and different objects of the
// same folders at once. Every write succeeds and no temporary file is left.
func TestConcurrentLooseObjectWrites(t *testing.T) {
	fixture := newLooseObjectFixture(t, "sha1")
	other := &LocalGitx{Dir: fixture.root}
	other.RememberImmutableObjects()
	defer other.CloseObjectReader()
	handles := []*LocalGitx{fixture.git, other}
	var group sync.WaitGroup
	failures := make(chan error, 200)
	for worker := range 8 {
		group.Go(func() {
			for index := range 20 {
				failures <- handles[worker%2].objectWriter(context.Background()).writeObjects(context.Background(), oneBlobWrite("same "+strconv.Itoa(index)))
				failures <- handles[worker%2].objectWriter(context.Background()).writeObjects(context.Background(), oneBlobWrite(strconv.Itoa(worker)+" "+strconv.Itoa(index)))
				if index%5 == 0 {
					command := exec.Command("git", "-C", fixture.root, "hash-object", "-w", "--stdin")
					command.Stdin = strings.NewReader("same " + strconv.Itoa(index+1))
					failures <- command.Run()
				}
			}
		})
	}
	go func() { group.Wait(); close(failures) }()
	for err := range failures {
		assert.NoError(t, err)
	}
	for name := range fixture.objects(t) {
		assert.NotContains(t, name, looseObjectTemporaryPrefix)
	}
	runGit(t, fixture.root, "fsck", "--strict", "--no-dangling")
}

// TestAnObjectAppearsWholeOrNotAtAll: a process that ends before the object
// got its name leaves a temporary file. Git accepts the store with it, does
// not take it for the object, and removes it with its garbage.
func TestAnObjectAppearsWholeOrNotAtAll(t *testing.T) {
	fixture := newLooseObjectFixture(t, "sha1")
	object := oneBlobWrite("cut short").objects[0]
	path := fixture.writer(t).formatObjectPath(object.oid)
	temporary, err := createTemporaryObject(filepath.Dir(path))
	require.NoError(t, err)
	_, err = temporary.Write([]byte("half"))
	require.NoError(t, err)
	require.NoError(t, temporary.Close())

	assert.NoFileExists(t, path)
	runGit(t, fixture.root, "fsck", "--strict", "--no-dangling")
	types, err := fixture.git.readObjectTypes(t.Context(), []string{object.oid})
	require.NoError(t, err)
	assert.Equal(t, []string{transportAbsentObjectText}, types)
	require.NoError(t, fixture.writer(t).writeObjects(t.Context(), oneBlobWrite("cut short")))
	assert.FileExists(t, path)
	runGit(t, fixture.root, "prune", "--expire=now")
	assert.NoFileExists(t, temporary.Name())
}

type failingWriter struct{ remaining int }

func (w *failingWriter) Write(content []byte) (int, error) {
	if len(content) > w.remaining {
		return w.remaining, errors.New("no space left on device")
	}
	w.remaining -= len(content)
	return len(content), nil
}

// TestAFailedObjectWriteNamesTheStoreAndTheObject: a full disk, a folder that
// cannot be made, and a store that is gone fail the message, and leave
// neither the object nor a temporary file.
func TestAFailedObjectWriteNamesTheStoreAndTheObject(t *testing.T) {
	object := newTransportObject(transportObjectFormatSHA1, transportBlobKind, bytes.Repeat([]byte("content"), 100))
	compressor, err := zlib.NewWriterLevel(io.Discard, zlib.BestSpeed)
	require.NoError(t, err)
	require.ErrorContains(t, writeObjectContent(&failingWriter{}, object, compressor), "no space left")
	require.ErrorContains(t, writeObjectContent(&failingWriter{remaining: 3}, object, compressor), "no space left")
	incompressible := newTransportObject(transportObjectFormatSHA1, transportBlobKind, randomContent(4*looseObjectWriteBuffer))
	for _, room := range []int{0, looseObjectWriteBuffer, 2 * looseObjectWriteBuffer} {
		require.ErrorContains(t, writeObjectContent(&failingWriter{remaining: room}, incompressible, compressor), "no space left")
	}

	fixture := newLooseObjectFixture(t, "sha1")
	request := oneBlobWrite("blocked")
	writer := fixture.writer(t)
	folder := filepath.Dir(writer.formatObjectPath(request.objects[0].oid))
	require.NoError(t, os.WriteFile(folder, nil, 0o600))
	before := len(fixture.objects(t))
	err = fixture.git.objectWriter(t.Context()).writeObjects(t.Context(), request)
	require.ErrorContains(t, err, writer.store.directory)
	require.ErrorContains(t, err, request.objects[0].oid)
	require.NotErrorIs(t, err, errObjectWriteLeftToGit)
	assert.Len(t, fixture.objects(t), before)
	require.NoError(t, os.Remove(folder))

	gone := newLooseObjectWriter(looseObjectWriterOptions{objects: heldTypes{},
		store: looseObjectStore{directory: filepath.Join(t.TempDir(), "gone"), format: transportObjectFormatSHA1}})
	require.ErrorIs(t, gone.writeObjects(t.Context(), request), os.ErrNotExist)
	assert.NoDirExists(t, gone.store.directory, "a store that is gone is not created")
}

// TestPublishObjectKeepsAFileThatIsThere: a name another writer took first
// keeps its file, for the link and for the rename a file system without links
// gets, and a failure of both is a failure.
func TestPublishObjectKeepsAFileThatIsThere(t *testing.T) {
	root := t.TempDir()
	temporary, taken := filepath.Join(root, "temporary"), filepath.Join(root, "taken")
	require.NoError(t, os.WriteFile(temporary, []byte("second"), 0o444))
	require.NoError(t, os.WriteFile(taken, []byte("first"), 0o444))
	for _, publish := range []func(string, string) (bool, error){publishObject, renameNewObject} {
		isExisting, err := publish(temporary, taken)
		require.NoError(t, err)
		assert.True(t, isExisting)
		content, err := os.ReadFile(taken)
		require.NoError(t, err)
		assert.Equal(t, "first", string(content))
	}

	// No file system links a folder, and every one renames it.
	unlinkable, renamed := filepath.Join(root, "unlinkable"), filepath.Join(root, "renamed")
	require.NoError(t, os.Mkdir(unlinkable, 0o755))
	isExisting, err := publishObject(unlinkable, renamed)
	require.NoError(t, err)
	assert.False(t, isExisting)
	assert.DirExists(t, renamed)

	_, err = publishObject(filepath.Join(root, "gone"), filepath.Join(root, "never"))
	require.Error(t, err)
	assert.NoFileExists(t, filepath.Join(root, "never"))
}

func randomContent(size int) []byte {
	content := make([]byte, 0, size)
	for index := 0; len(content) < size; index++ {
		content = append(content, formatObjectID(transportObjectFormatSHA256, transportBlobKind, []byte(strconv.Itoa(index)))...)
	}
	return bytes.ToValidUTF8(content, nil)
}

// heldTypes is a store that answers it holds nothing, or fails.
type heldTypes struct{ err error }

func (h heldTypes) readObjectTypes(_ context.Context, oids []string) ([]string, error) {
	return make([]string, len(oids)), h.err
}

// oneBlobType is a store that answers it holds one blob.
type oneBlobType struct{}

func (oneBlobType) readObjectTypes(context.Context, []string) ([]string, error) {
	return []string{transportBlobObjectTypeName}, nil
}

// landingStore is a store where another write lands the loose file while it
// is asked, and then answers it holds the object.
type landingStore struct {
	t      *testing.T
	writer *looseObjectWriter
	object transportObject
}

func (l landingStore) readObjectTypes(context.Context, []string) ([]string, error) {
	other := newLooseObjectWriter(looseObjectWriterOptions{store: l.writer.store, objects: heldTypes{}})
	require.NoError(l.t, other.writeObjects(l.t.Context(), transportObjectWrite{kind: "slot", format: transportObjectFormatSHA1, objects: []transportObject{l.object}}))
	return []string{transportBlobObjectTypeName}, nil
}

// TestALooseObjectWrittenAlongsideIsHeld: when another write lands the same
// object between the look at its file and the lookup, the object is held,
// not judged to be in a pack.
func TestALooseObjectWrittenAlongsideIsHeld(t *testing.T) {
	store := looseObjectStore{directory: t.TempDir(), format: transportObjectFormatSHA1}
	request := oneBlobWrite("landing")
	writer := newLooseObjectWriter(looseObjectWriterOptions{store: store})
	writer.objects = landingStore{t: t, writer: writer, object: request.objects[0]}

	require.NoError(t, writer.writeObjects(t.Context(), request))
	assert.FileExists(t, writer.formatObjectPath(request.objects[0].oid))
}

// TestAHeldObjectThatCannotBeRenewedNamesTheCause: a held object without a
// loose file is in a pack, and any other failure is reported as what it is.
func TestAHeldObjectThatCannotBeRenewedNamesTheCause(t *testing.T) {
	store := looseObjectStore{directory: t.TempDir(), format: transportObjectFormatSHA1}
	writer := newLooseObjectWriter(looseObjectWriterOptions{store: store, objects: oneBlobType{}})
	request := oneBlobWrite("held")

	err := writer.writeObjects(t.Context(), request)
	require.ErrorIs(t, err, errObjectWriteLeftToGit)
	require.ErrorContains(t, err, "outside its loose objects")

	require.NoError(t, os.WriteFile(filepath.Dir(writer.formatObjectPath(request.objects[0].oid)), nil, 0o600))
	err = writer.writeObjects(t.Context(), request)
	require.ErrorIs(t, err, errObjectWriteLeftToGit)
	require.ErrorIs(t, err, syscall.ENOTDIR)
	require.ErrorContains(t, err, "could not be renewed")
	require.NotContains(t, err.Error(), "outside its loose objects")
}

// TestLooseObjectWriteStopsAtCancellation: nothing is written after the
// caller gave up, and the failure is the cancellation.
func TestLooseObjectWriteStopsAtCancellation(t *testing.T) {
	fixture := newLooseObjectFixture(t, "sha1")
	writer := fixture.writer(t)
	before := len(fixture.objects(t))
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	require.ErrorIs(t, writer.writeObjects(ctx, oneBlobWrite("late")), context.Canceled)
	assert.Len(t, fixture.objects(t), before)
}

// TestStoresOnlyGitMayWrite: each reason a store is left to git, and that a
// description git could not give is asked for again.
func TestStoresOnlyGitMayWrite(t *testing.T) {
	require.True(t, isLooseObjectPlatform("linux"))
	require.True(t, isLooseObjectPlatform("darwin"))
	require.False(t, isLooseObjectPlatform("windows"))

	for _, description := range []string{"", "sha1\n", "sha3\n/objects\n", "sha1\nobjects\n", "sha1\n/a\nb\n"} {
		_, isRead := parseLooseObjectStore(description)
		assert.False(t, isRead, "%q", description)
	}
	store, isRead := parseLooseObjectStore("sha256\n/a b/objects\n")
	require.True(t, isRead)
	assert.Equal(t, looseObjectStore{directory: "/a b/objects", format: "sha256"}, store)

	writer := newLooseObjectWriter(looseObjectWriterOptions{store: store, objects: heldTypes{}})
	require.ErrorContains(t, writer.writeObjects(t.Context(), oneBlobWrite("x")), "the message is in sha1 and the store in sha256")
	writer = newLooseObjectWriter(looseObjectWriterOptions{objects: heldTypes{err: errors.New("the reader ended")},
		store: looseObjectStore{directory: "/objects", format: "sha1"}})
	err := writer.writeObjects(t.Context(), oneBlobWrite("x"))
	require.ErrorIs(t, err, errObjectWriteLeftToGit)
	require.ErrorContains(t, err, "the reader ended")

	unread := &LocalGitx{Dir: t.TempDir()}
	require.ErrorContains(t, unread.preferredObjectWriter(t.Context()).writeObjects(t.Context(), oneBlobWrite("x")), "keeps no shared object reader")
	unread.RememberImmutableObjects()
	require.ErrorContains(t, unread.preferredObjectWriter(t.Context()).writeObjects(t.Context(), oneBlobWrite("x")), "could not be described")
	runGit(t, unread.Dir, "init", "-q")
	defer unread.CloseObjectReader()
	require.NoError(t, unread.preferredObjectWriter(t.Context()).writeObjects(t.Context(), oneBlobWrite("x")))
}

// TestObjectTypesAreReadInOneExchange: more ids than one chunk holds, held
// and missing ones mixed, are answered in order and leave the reader usable;
// an object too large to read past ends it.
func TestObjectTypesAreReadInOneExchange(t *testing.T) {
	fixture := newLooseObjectFixture(t, "sha1")
	oids, want := []string{}, []string{}
	for index := range 3 * objectTypeRequestMaximumCount {
		oids = append(oids, fixture.first, formatObjectID("sha1", "blob", []byte(strconv.Itoa(index))), fixture.folder, fixture.blob)
		want = append(want, "commit", "", "tree", "blob")
	}
	types, err := fixture.git.readObjectTypes(t.Context(), oids)
	require.NoError(t, err)
	require.Equal(t, want, types)
	_, err = fixture.git.CommitParents(t.Context(), fixture.second)
	require.NoError(t, err)
	require.Equal(t, 1, fixture.git.objectBatch().starts)

	_, err = fixture.git.readObjectTypes(t.Context(), []string{writeLargeBlob(t, fixture.root), fixture.first})
	require.ErrorIs(t, err, ErrTransportLimit)
	require.Nil(t, fixture.git.objectBatch().reader)
}

type discardCloser struct{ io.Writer }

func (discardCloser) Close() error { return nil }

// TestMalformedObjectTypeAnswersEndTheReader: an answer about another object,
// with no length, cut short or without its end is no answer, and the reader
// that gave it is not asked again.
func TestMalformedObjectTypeAnswersEndTheReader(t *testing.T) {
	oid, other := strings.Repeat("a", 40), strings.Repeat("b", 40)
	for name, answer := range map[string]string{
		"nothing":                  "",
		"another object":           other + " blob 1\nx\n",
		"another object's absence": other + " missing\n",
		"no length":                oid + " blob\n",
		"a negative length":        oid + " blob -1\nx\n",
		"a length beyond bounds":   oid + " blob 99999999999\nx\n",
		"content cut short":        oid + " blob 5\nx",
		"no end":                   oid + " blob 1\nx",
		"another end":              oid + " blob 1\nxy",
	} {
		t.Run(name, func(t *testing.T) {
			reader := &ObjectReader{stdin: discardCloser{io.Discard}, stdout: bufio.NewReader(strings.NewReader(answer))}
			_, err := reader.readObjectTypes([]string{oid})
			require.Error(t, err)
			assert.True(t, reader.isBroken)
		})
	}
	reader := &ObjectReader{stdin: discardCloser{&failingWriter{}}, stdout: bufio.NewReader(strings.NewReader(""))}
	_, err := reader.readObjectTypes([]string{oid})
	require.ErrorContains(t, err, "asking the object reader for 1 objects")
	assert.True(t, reader.isBroken)
}

// TestIsEmptyTreeKnowsTheIDOfBothHashes: the ids are the ones mktree writes.
func TestIsEmptyTreeKnowsTheIDOfBothHashes(t *testing.T) {
	for _, format := range []string{"sha1", "sha256"} {
		fixture := newLooseObjectFixture(t, format)
		assert.True(t, IsEmptyTree(strings.TrimSpace(runGitInput(t, fixture.root, "", "mktree"))))
		assert.False(t, IsEmptyTree(fixture.folder))
	}
	assert.False(t, IsEmptyTree(""), "a tree that could not be written is not an empty one")
}

// TestASyncedWriteFlushesItsObjectsAtOnce: the objects of a synced copy are
// flushed at once, every one of them before the first gets its name, and
// the write still syncs every file, every folder and the store before it
// returns.
func TestASyncedWriteFlushesItsObjectsAtOnce(t *testing.T) {
	fixture := newLooseObjectFixture(t, "sha1")
	request := transportObjectWrite{kind: "closure copy", format: transportObjectFormatSHA1, isCopy: true, isSynced: true}
	for index := range 3 {
		request.objects = append(request.objects, oneBlobWrite("layer " + strconv.Itoa(index)).objects[0])
	}
	blob := request.objects[0]
	rawBlobID, err := hex.DecodeString(blob.oid)
	require.NoError(t, err)
	folder := newTransportObject(transportObjectFormatSHA1, transportTreeKind,
		[]byte("100644 a\x00"+string(rawBlobID)))
	request.objects = append(request.objects, folder)
	request.entries = []TreeEntry{{Mode: TreeModeFile, Type: "blob", OID: blob.oid, Name: "a"}}
	request.layerEnds = []int{3, 4}
	writer := fixture.writer(t)
	var mu sync.Mutex
	inFlight, mostInFlight := 0, 0
	together := make(chan struct{})
	var meeting sync.Once
	var flushed []string
	var namedEarly []string
	writer.flush = func(file *os.File) error {
		mu.Lock()
		inFlight++
		mostInFlight = max(mostInFlight, inFlight)
		flushed = append(flushed, file.Name())
		if strings.HasPrefix(filepath.Base(file.Name()), looseObjectTemporaryPrefix) {
			for _, object := range request.objects {
				if _, err := os.Stat(writer.formatObjectPath(object.oid)); err == nil {
					namedEarly = append(namedEarly, object.oid)
				}
			}
		}
		if inFlight == 2 {
			meeting.Do(func() { close(together) })
		}
		mu.Unlock()
		select {
		case <-together:
		case <-time.After(time.Second):
		}
		mu.Lock()
		inFlight--
		mu.Unlock()
		return nil
	}

	require.NoError(t, writer.writeObjects(t.Context(), request))

	assert.GreaterOrEqual(t, mostInFlight, 2, "the files are flushed at once")
	assert.Empty(t, namedEarly, "no object gets its name before every object is on disk")
	folders := map[string]bool{}
	for _, object := range request.objects {
		assert.FileExists(t, writer.formatObjectPath(object.oid))
		folders[filepath.Dir(writer.formatObjectPath(object.oid))] = true
	}
	assert.Len(t, flushed, len(request.objects)+len(folders)+1, "every file, every folder and the store")
	assert.Equal(t, writer.store.directory, flushed[len(flushed)-1], "the store is synced last")
	for name := range fixture.objects(t) {
		assert.NotContains(t, name, looseObjectTemporaryPrefix)
	}
	runGit(t, fixture.root, "fsck", "--strict", "--no-dangling")
}

// TestWriteLayersFollowTheirEnds: a request without layer ends is one layer
// per object, and an empty layer is skipped.
func TestWriteLayersFollowTheirEnds(t *testing.T) {
	request := transportObjectWrite{objects: make([]transportObject, 3)}
	assert.Equal(t, []looseObjectLayer{{0, 1}, {1, 2}, {2, 3}}, request.formatLayers())
	request.layerEnds = []int{2, 2, 3}
	assert.Equal(t, []looseObjectLayer{{0, 2}, {2, 3}}, request.formatLayers())
}
