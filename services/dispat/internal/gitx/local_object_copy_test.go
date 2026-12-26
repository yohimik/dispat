// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"compress/zlib"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// copyLooseObject puts one loose object of a store into another, as an
// interrupted transfer or a partly pruned store leaves it: the object without
// what it names.
func copyLooseObject(t *testing.T, fromObjects, toObjects, oid string) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(fromObjects, oid[:2], oid[2:]))
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(toObjects, oid[:2]), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(toObjects, oid[:2], oid[2:]), content, 0o444))
}

func revParse(t *testing.T, dir, revision string) string {
	t.Helper()
	return strings.TrimSpace(runGit(t, dir, "rev-parse", revision))
}

// TestLocalRemoteFetchCopiesWhatAHeldCommitLacks: a checkout that holds the
// fetched tip as a loose commit without its tree, as a killed fetch leaves
// it, ends with the tree and everything below it, as a fetch over file://
// ends: the copy never takes a held object for a held closure.
func TestLocalRemoteFetchCopiesWhatAHeldCommitLacks(t *testing.T) {
	for _, strategy := range remoteStrategies {
		t.Run(strategy.name, func(t *testing.T) {
			f := newFetchFixture(t)
			copyLooseObject(t, filepath.Join(f.root, ".git", "objects"), filepath.Join(f.checkout, ".git", "objects"), f.third)
			git, log := newFetchingGitx(f.checkout)
			defer git.CloseObjectReader()
			defer git.CloseLocalRemotes()

			require.NoError(t, git.FetchRefs(t.Context(), strategy.address(f.bare), []string{"dispat-a"}))
			if strategy.isDirect {
				log.requireNoTransport(t)
			}
			runGit(t, f.checkout, "fsck", "--strict", "--no-dangling")
			tree := revParse(t, f.root, f.third+"^{tree}")
			assert.Equal(t, runGit(t, f.root, "ls-tree", "-r", tree), runGit(t, f.checkout, "ls-tree", "-r", tree))
		})
	}
}

// TestLocalRemoteWriteCopiesWhatAHeldTreeLacks: a repository that holds the
// pushed commit's trees, unreferenced and without the blob below them, ends
// connected after a write named by its path, as after a push over file://.
func TestLocalRemoteWriteCopiesWhatAHeldTreeLacks(t *testing.T) {
	for _, strategy := range remoteStrategies {
		t.Run(strategy.name, func(t *testing.T) {
			f := newWriteFixture(t)
			f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
			for _, revision := range []string{"^{tree}", ":payload", ":payload/nested"} {
				copyLooseObject(t, filepath.Join(f.root, ".git", "objects"), filepath.Join(f.bare, "objects"),
					revParse(t, f.root, f.third+revision))
			}
			git, log := newLoggedGitx(f.root)
			defer git.CloseLocalRemotes()

			require.NoError(t, git.PushAdvance(t.Context(), strategy.address(f.bare), f.third, "dispat-a", f.first))
			if strategy.isDirect {
				log.requireNoTransport(t)
			}
			runGit(t, f.bare, "fsck", "--strict", "--no-dangling")
			assert.Equal(t, map[string]string{"refs/heads/dispat-a": f.third}, f.refs(t))
		})
	}
}

// writeEmptyLooseObject leaves a zero-length file under an object's name, as
// an unsynced write followed by a power loss leaves it.
func writeEmptyLooseObject(t *testing.T, objects, oid string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Join(objects, oid[:2]), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(objects, oid[:2], oid[2:]), nil, 0o444))
}

// requireReadableGraph walks every object a tip reaches and reads each one
// whole, blobs included, which `git fsck --connectivity-only` does not: it
// finds a missing object, not an unreadable one, and `rev-list --objects`
// opens no blob.
func requireReadableGraph(t *testing.T, dir, tip string) {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-list", "--objects", tip).Output()
	require.NoError(t, err, "the tip %s reaches an object git cannot read", tip)
	for line := range strings.Lines(string(out)) {
		oid, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		requireObjectReadable(t, dir, oid)
	}
}

// TestLocalRemoteWriteOverAnEmptyLooseObject: a repository holding an empty
// file under the name of the pushed tree, as a power loss after an unsynced
// write leaves it, never gets a branch onto that tree. The direct path leaves
// the write to git, which refuses it as it does over file://, and the file is
// kept.
func TestLocalRemoteWriteOverAnEmptyLooseObject(t *testing.T) {
	for _, strategy := range remoteStrategies {
		t.Run(strategy.name, func(t *testing.T) {
			f := newWriteFixture(t)
			f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
			writeEmptyLooseObject(t, filepath.Join(f.bare, "objects"), revParse(t, f.root, f.third+"^{tree}"))
			git, _ := newLoggedGitx(f.root)
			defer git.CloseLocalRemotes()

			err := git.PushAdvance(t.Context(), strategy.address(f.bare), f.third, "dispat-a", f.first)
			assert.ErrorIs(t, err, ErrRemoteRefused)
			assert.Equal(t, map[string]string{"refs/heads/dispat-a": f.first}, f.refs(t))
		})
	}
}

// TestLocalRemoteFetchOverAnEmptyLooseObject is the same state in a checkout
// a fetch writes into: the fetch fails, as over file://, and sets no ref.
func TestLocalRemoteFetchOverAnEmptyLooseObject(t *testing.T) {
	for _, strategy := range remoteStrategies {
		t.Run(strategy.name, func(t *testing.T) {
			f := newFetchFixture(t)
			writeEmptyLooseObject(t, filepath.Join(f.checkout, ".git", "objects"), revParse(t, f.root, f.third+"^{tree}"))
			git, _ := newFetchingGitx(f.checkout)
			defer git.CloseObjectReader()
			defer git.CloseLocalRemotes()

			require.Error(t, git.FetchRefs(t.Context(), strategy.address(f.bare), []string{"dispat-a"}))
			assert.Empty(t, readRefMap(t, f.checkout, TransportRefPrefix))
		})
	}
}

// writeLooseObjectWithTrailingBytes puts the root's whole loose file of an
// object into a store with bytes after its zlib stream, which git refuses as
// garbage at the end of the loose object.
func writeLooseObjectWithTrailingBytes(t *testing.T, f *writeFixture, objects, oid string) {
	t.Helper()
	whole, err := os.ReadFile(filepath.Join(f.root, ".git", "objects", oid[:2], oid[2:]))
	require.NoError(t, err)
	path := filepath.Join(objects, oid[:2], oid[2:])
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	if _, err := os.Lstat(path); err == nil {
		require.NoError(t, os.Chmod(path, 0o644))
	}
	require.NoError(t, os.WriteFile(path, append(whole, "after the stream"...), 0o444))
}

// TestLocalRemoteWriteOverABoundaryCommitWithBytesAfterItsStream: the
// commit a branch of the repository points at is loose with bytes after its
// stream, so git cannot read it whole. The copy does not stop at it as a
// commit the repository holds: the write goes to git, which refuses it as
// over file://, and the branch stays.
func TestLocalRemoteWriteOverABoundaryCommitWithBytesAfterItsStream(t *testing.T) {
	for _, strategy := range remoteStrategies {
		t.Run(strategy.name, func(t *testing.T) {
			f := newWriteFixture(t)
			f.seed(t, map[string]string{"refs/heads/dispat-a": f.second})
			writeLooseObjectWithTrailingBytes(t, f, filepath.Join(f.bare, "objects"), f.second)
			git, _ := newLoggedGitx(f.root)
			defer git.CloseLocalRemotes()

			err := git.PushAdvance(t.Context(), strategy.address(f.bare), f.third, "dispat-a", f.second)
			assert.NotEqual(t, "applied", classifyPushError(err))
			assert.Equal(t, map[string]string{"refs/heads/dispat-a": f.second}, f.refs(t))
		})
	}
}

// TestLocalRemoteOverALooseObjectWithBytesAfterItsStream: a loose file that
// inflates to its whole object and goes on after the stream is one git
// cannot read. A write into a repository and a fetch into a checkout end as
// git's do over file://, with no ref set, and a node's cache writes the
// object again and fetches it.
func TestLocalRemoteOverALooseObjectWithBytesAfterItsStream(t *testing.T) {
	for _, strategy := range remoteStrategies {
		t.Run("write, "+strategy.name, func(t *testing.T) {
			f := newWriteFixture(t)
			f.seed(t, map[string]string{"refs/heads/dispat-a": f.first})
			writeLooseObjectWithTrailingBytes(t, f, filepath.Join(f.bare, "objects"), revParse(t, f.root, f.third+"^{tree}"))
			git, _ := newLoggedGitx(f.root)
			defer git.CloseLocalRemotes()
			err := git.PushAdvance(t.Context(), strategy.address(f.bare), f.third, "dispat-a", f.first)
			assert.ErrorIs(t, err, ErrRemoteRefused)
			assert.Equal(t, map[string]string{"refs/heads/dispat-a": f.first}, f.refs(t))
		})
		for _, isNodeCache := range []bool{false, true} {
			t.Run(fmt.Sprintf("fetch, %s, node cache %v", strategy.name, isNodeCache), func(t *testing.T) {
				f := newFetchFixture(t)
				objects := filepath.Join(f.checkout, ".git", "objects")
				tree := revParse(t, f.root, f.third+"^{tree}")
				writeLooseObjectWithTrailingBytes(t, f.writeFixture, objects, tree)
				git, log := newFetchingGitx(f.checkout)
				if isNodeCache {
					git.MarkDispensableCache()
				}
				defer git.CloseObjectReader()
				defer git.CloseLocalRemotes()
				err := git.FetchRefs(t.Context(), strategy.address(f.bare), []string{"dispat-a"})
				if !isNodeCache {
					require.Error(t, err)
					assert.Empty(t, readRefMap(t, f.checkout, TransportRefPrefix))
					return
				}
				require.NoError(t, err, log.String())
				requireReadableGraph(t, f.checkout, f.third)
				if strategy.isDirect {
					requireReplacedLooseObject(t, objects, tree, looseObjectTrailingBytesText, log.String())
				}
			})
		}
	}
}

// truncateLooseObject leaves the first half of an object's loose file of the
// root under its name in a store, as a power loss after an unsynced write can.
func truncateLooseObject(t *testing.T, f *fetchFixture, objects, oid string) {
	t.Helper()
	copyLooseObject(t, filepath.Join(f.root, ".git", "objects"), objects, oid)
	path := filepath.Join(objects, oid[:2], oid[2:])
	content, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.Chmod(path, 0o644))
	require.NoError(t, os.WriteFile(path, content[:len(content)/2], 0o444))
}

// unheldObjectDamages are the files a node's cache can hold under an object's
// name without holding the object: what a power loss after an unsynced write
// leaves, another object's whole file, a folder, and a link to a cut file.
var unheldObjectDamages = []struct {
	name string
	// isKept is a name that is no regular file, which the cache keeps.
	isKept bool
	damage func(t *testing.T, f *fetchFixture, oid, other string)
}{
	{name: "empty", damage: func(t *testing.T, f *fetchFixture, oid, _ string) {
		writeEmptyLooseObject(t, filepath.Join(f.checkout, ".git", "objects"), oid)
	}},
	{name: "truncated", damage: func(t *testing.T, f *fetchFixture, oid, _ string) {
		truncateLooseObject(t, f, filepath.Join(f.checkout, ".git", "objects"), oid)
	}},
	{name: "another object", damage: func(t *testing.T, f *fetchFixture, oid, other string) {
		content, err := os.ReadFile(filepath.Join(f.root, ".git", "objects", other[:2], other[2:]))
		require.NoError(t, err)
		path := filepath.Join(f.checkout, ".git", "objects", oid[:2], oid[2:])
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, content, 0o444))
	}},
	{name: "folder", isKept: true, damage: func(t *testing.T, f *fetchFixture, oid, _ string) {
		require.NoError(t, os.MkdirAll(filepath.Join(f.checkout, ".git", "objects", oid[:2], oid[2:]), 0o755))
	}},
	{name: "link to a cut file", isKept: true, damage: func(t *testing.T, f *fetchFixture, oid, _ string) {
		elsewhere := filepath.Join(t.TempDir(), "objects")
		truncateLooseObject(t, f, elsewhere, oid)
		path := filepath.Join(f.checkout, ".git", "objects", oid[:2], oid[2:])
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.Symlink(filepath.Join(elsewhere, oid[:2], oid[2:]), path))
	}},
}

// requireNoTemporaryObjects fails when a store holds a temporary object file.
func requireNoTemporaryObjects(t *testing.T, objects string) {
	t.Helper()
	strays, err := filepath.Glob(filepath.Join(objects, "*", looseObjectTemporaryPrefix+"*"))
	require.NoError(t, err)
	require.Empty(t, strays)
}

// requireReplacedLooseObject checks the file a node's cache wrote again: a
// regular file that git reads as the object, read-only like every object
// file, reported at warn once with its id and what was wrong with the old
// file, and no temporary file left beside it.
func requireReplacedLooseObject(t *testing.T, objects, oid, reason, log string) {
	t.Helper()
	path := filepath.Join(objects, oid[:2], oid[2:])
	info, err := os.Lstat(path)
	require.NoError(t, err)
	require.True(t, info.Mode().IsRegular(), "the name holds a %v", info.Mode())
	assert.Zero(t, info.Mode().Perm()&0o222, "the object file is read-only")
	requireNoTemporaryObjects(t, objects)
	require.Equal(t, 1, strings.Count(log, looseObjectUnheldFileText), log)
	for line := range strings.Lines(log) {
		if !strings.Contains(line, looseObjectUnheldFileText) {
			continue
		}
		assert.Contains(t, line, `"object":"`+oid+`"`)
		assert.Contains(t, line, `"reason":"`+reason+`"`)
		assert.NotContains(t, line, errObjectWriteLeftToGit.Error())
	}
}

// TestLocalRemoteFetchWritesAnUnheldObjectInANodeCacheAgain: a node's cache
// is dispensable, so a regular file under the fetched tree's name that is not
// that tree is replaced by the fetched object, once reported, and the fetch
// sets its ref, for a copy below git's unpack limit and one above it. Any
// other store keeps the file and ends as git's own fetch over file:// ends,
// and so does a node's cache that holds a folder under the name.
func TestLocalRemoteFetchWritesAnUnheldObjectInANodeCacheAgain(t *testing.T) {
	const manyCount = 150
	type outcome struct {
		isFailed bool
		refs     map[string]string
	}
	fetch := func(t *testing.T, count int, damage func(*testing.T, *fetchFixture, string, string), strategy remoteStrategy,
		isNodeCache bool) (*fetchFixture, string, string, outcome, *localRemoteLog) {
		t.Helper()
		f := newFetchFixture(t)
		tip := f.third
		if count > 0 {
			tip = manyFilesCommit(t, f.root, count)
			f.seed(t, map[string]string{"refs/heads/dispat-a": tip})
		}
		tree := revParse(t, f.root, tip+"^{tree}")
		damage(t, f, tree, revParse(t, f.root, f.third+":payload/nested/file.txt"))
		git, log := newFetchingGitx(f.checkout)
		if isNodeCache {
			git.MarkDispensableCache()
		}
		defer git.CloseObjectReader()
		defer git.CloseLocalRemotes()
		err := git.FetchRefs(t.Context(), strategy.address(f.bare), []string{"dispat-a"})
		return f, tip, tree, outcome{isFailed: err != nil, refs: labelRefs(f.writeFixture, readRefMap(t, f.checkout, TransportRefPrefix))}, log
	}
	for _, count := range []int{0, manyCount} {
		for _, damage := range unheldObjectDamages {
			t.Run(fmt.Sprintf("%s, %d new files", damage.name, count), func(t *testing.T) {
				_, _, _, gits, _ := fetch(t, count, damage.damage, remoteStrategies[0], false)
				require.True(t, gits.isFailed, "git's own fetch fails over the file")
				for _, isNodeCache := range []bool{false, true} {
					f, tip, tree, got, log := fetch(t, count, damage.damage, remoteStrategies[1], isNodeCache)
					objects := filepath.Join(f.checkout, ".git", "objects")
					path := filepath.Join(objects, tree[:2], tree[2:])
					if !isNodeCache || damage.isKept {
						assert.Equal(t, gits, got, "node cache %v ends as git's fetch", isNodeCache)
						assert.NotContains(t, log.String(), looseObjectUnheldFileText)
						assert.Equal(t, isNodeCache, strings.Contains(log.String(), looseObjectUnheldKeptText), log.String())
						if damage.isKept {
							info, err := os.Lstat(path)
							require.NoError(t, err)
							assert.False(t, info.Mode().IsRegular(), "the name is kept as it was")
						}
						continue
					}
					require.False(t, got.isFailed, log.String())
					log.requireNoTransport(t)
					requireReadableGraph(t, f.checkout, tip)
					assert.Equal(t, tip, readRefMap(t, f.checkout, TransportRefPrefix)[TransportRefPrefix+"dispat-a"])
					reason := map[string]string{"empty": "unexpected EOF", "truncated": "unexpected EOF",
						"another object": looseObjectContentMismatchText}[damage.name]
					requireReplacedLooseObject(t, objects, tree, reason, log.String())
					assert.Equal(t, count > 0, strings.Contains(log.String(), `"synced":true`))
				}
			})
		}
	}
}

// TestLocalRemoteFetchWritesEveryKindOfUnheldObjectAgain: a cut commit,
// nested tree or blob in a node's cache is replaced as a cut root tree is,
// and a fetch after the replacement finds the object whole and says nothing.
func TestLocalRemoteFetchWritesEveryKindOfUnheldObjectAgain(t *testing.T) {
	kinds := map[string]func(f *fetchFixture) string{
		"commit":      func(f *fetchFixture) string { return f.third },
		"nested tree": func(f *fetchFixture) string { return revParse(t, f.root, f.third+":payload/nested") },
		"blob":        func(f *fetchFixture) string { return revParse(t, f.root, f.third+":payload/nested/file.txt") },
	}
	for name, find := range kinds {
		t.Run(name, func(t *testing.T) {
			f := newFetchFixture(t)
			oid := find(f)
			objects := filepath.Join(f.checkout, ".git", "objects")
			truncateLooseObject(t, f, objects, oid)
			git, log := newFetchingGitx(f.checkout)
			git.MarkDispensableCache()
			defer git.CloseObjectReader()
			defer git.CloseLocalRemotes()
			require.NoError(t, git.FetchRefs(t.Context(), f.bare, []string{"dispat-a"}), log.String())
			log.requireNoTransport(t)
			requireReadableGraph(t, f.checkout, f.third)
			requireReplacedLooseObject(t, objects, oid, "unexpected EOF", log.String())
			log.Reset()
			require.NoError(t, git.FetchRefs(t.Context(), f.bare, []string{"dispat-a"}))
			assert.NotContains(t, log.String(), looseObjectUnheldFileText)
		})
	}
}

// TestLocalRemoteFetchWritesAnUnheldObjectBesideAPackedOne: a node's cache
// holds packs, so a copy with one object in a pack and another cut loose is
// the common shape. The copy is left to git for the packed object, and the
// cut file is written again first, so git's fetch finds it whole and sets
// the ref; the replacement is reported once, and the next fetch says nothing.
// Any other store keeps the cut file, and its fetch fails as git's does.
func TestLocalRemoteFetchWritesAnUnheldObjectBesideAPackedOne(t *testing.T) {
	for _, isNodeCache := range []bool{false, true} {
		t.Run(fmt.Sprintf("node cache %v", isNodeCache), func(t *testing.T) {
			f := newFetchFixture(t)
			objects := filepath.Join(f.checkout, ".git", "objects")
			tree := revParse(t, f.root, f.third+"^{tree}")
			blob := revParse(t, f.root, f.third+":payload/nested/file.txt")
			copyLooseObject(t, filepath.Join(f.root, ".git", "objects"), objects, blob)
			pack := exec.Command("git", "-C", f.checkout, "pack-objects", "-q", filepath.Join(objects, "pack", "pack"))
			pack.Stdin = strings.NewReader(blob + "\n")
			out, err := pack.CombinedOutput()
			require.NoError(t, err, "%s", out)
			require.NoError(t, os.Remove(filepath.Join(objects, blob[:2], blob[2:])))
			truncateLooseObject(t, f, objects, tree)
			git, log := newFetchingGitx(f.checkout)
			if isNodeCache {
				git.MarkDispensableCache()
			}
			defer git.CloseObjectReader()
			defer git.CloseLocalRemotes()
			err = git.FetchRefs(t.Context(), f.bare, []string{"dispat-a"})
			if !isNodeCache {
				require.Error(t, err)
				assert.NotContains(t, log.String(), looseObjectUnheldFileText)
				return
			}
			require.NoError(t, err, log.String())
			requireReadableGraph(t, f.checkout, f.third)
			requireReplacedLooseObject(t, objects, tree, "unexpected EOF", log.String())
			log.Reset()
			require.NoError(t, git.FetchRefs(t.Context(), f.bare, []string{"dispat-a"}))
			assert.NotContains(t, log.String(), looseObjectUnheldFileText)
		})
	}
}

// TestLocalRemoteFetchOverATransportRefWhoseObjectIsGone: a transport ref
// that already names the remote's tip in a checkout that lost the commit, as a
// synced ref file with unsynced objects leaves it, is no boundary. The fetch
// copies the commit and everything it reaches, as git fetch fetches it again.
func TestLocalRemoteFetchOverATransportRefWhoseObjectIsGone(t *testing.T) {
	for _, strategy := range remoteStrategies {
		t.Run(strategy.name, func(t *testing.T) {
			f := newFetchFixture(t)
			ref := filepath.Join(f.checkout, ".git", filepath.FromSlash(TransportRefPrefix), "dispat-a")
			require.NoError(t, os.MkdirAll(filepath.Dir(ref), 0o755))
			require.NoError(t, os.WriteFile(ref, []byte(f.third+"\n"), 0o644))
			git, log := newFetchingGitx(f.checkout)
			defer git.CloseObjectReader()
			defer git.CloseLocalRemotes()

			require.NoError(t, git.FetchRefs(t.Context(), strategy.address(f.bare), []string{"dispat-a"}))
			if strategy.isDirect {
				log.requireNoTransport(t)
			}
			requireReadableGraph(t, f.checkout, f.third)
		})
	}
}

// TestLocalRemoteWriteRenewsOnlyAWholeLooseObject: a held loose file is read
// back whole before it counts as held. A cut file, one whose content differs,
// and one with bytes after the object leave the write to git; a whole one is
// renewed and not written again.
func TestLocalRemoteWriteRenewsOnlyAWholeLooseObject(t *testing.T) {
	object := transportObject{kind: transportBlobKind, content: []byte("held\n")}
	object.oid = formatObjectID(transportObjectFormatSHA1, object.kind, object.content)
	deflate := func(raw string) []byte {
		var buffer bytes.Buffer
		writer := zlib.NewWriter(&buffer)
		_, _ = writer.Write([]byte(raw))
		require.NoError(t, writer.Close())
		return buffer.Bytes()
	}
	whole := deflate("blob 5\x00held\n")
	for name, content := range map[string][]byte{
		"whole":     whole,
		"cut":       whole[:len(whole)-3],
		"different": deflate("blob 5\x00hold\n"),
		"trailing":  deflate("blob 5\x00held\nmore"),
		"empty":     nil,
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "object")
			require.NoError(t, os.WriteFile(path, content, 0o444))
			err := verifyLooseObject(path, object)
			if name == "whole" {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, errObjectWriteLeftToGit)
		})
	}
	require.ErrorIs(t, verifyLooseObject(filepath.Join(t.TempDir(), "absent"), object), os.ErrNotExist)
}

// TestLocalRemoteWriteRenewsAReusedObject: a new commit that names an old
// object the repository holds unreferenced renews it, as git renews an object
// it is asked to write again, so a prune that runs next does not take it.
func TestLocalRemoteWriteRenewsAReusedObject(t *testing.T) {
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-a": f.third})
	reused := writeLooseBlob(t, f.bare, "reused\n")
	reusedFile := filepath.Join(f.bare, "objects", reused[:2], reused[2:])
	old := time.Now().Add(-30 * 24 * time.Hour)
	require.NoError(t, os.Chtimes(reusedFile, old, old))
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "reused.txt"), []byte("reused\n"), 0o644))
	runGit(t, f.root, "add", ".")
	runGit(t, f.root, "commit", "-q", "-m", "reuse")
	tip := revParse(t, f.root, "HEAD")
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()

	require.NoError(t, git.PushAdvance(t.Context(), f.bare, tip, "dispat-a", f.third))
	log.requireNoTransport(t)
	info, err := os.Stat(reusedFile)
	require.NoError(t, err)
	assert.WithinDuration(t, time.Now(), info.ModTime(), time.Hour, "the reused object was renewed")
	runGit(t, f.bare, "prune", "--expire=1.day.ago")
	runGit(t, f.bare, "fsck", "--strict", "--no-dangling")
}

// TestLocalRemoteWriteExtendingALeasedTipCopiesOnlyTheDifference: a commit on
// top of the leased tip copies the commit and the parts of its tree that
// differ from the tip's, and nothing the tip reaches.
func TestLocalRemoteWriteExtendingALeasedTipCopiesOnlyTheDifference(t *testing.T) {
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-a": f.third})
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "payload", "added.txt"), []byte("added\n"), 0o644))
	runGit(t, f.root, "add", ".")
	runGit(t, f.root, "commit", "-q", "-m", "fourth")
	tip := revParse(t, f.root, "HEAD")
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()

	require.NoError(t, git.PushAdvance(t.Context(), f.bare, tip, "dispat-a", f.third))
	log.requireNoTransport(t)
	// The commit, the root tree, the payload tree and the added blob; the
	// nested tree and its blob are the leased tip's.
	assert.Equal(t, 4, strings.Count(log.String(), looseObjectWrittenMessage), log.String())
	runGit(t, f.bare, "fsck", "--strict", "--no-dangling")
}

// TestLocalRemoteWriteWidensItsBoundaryToOtherBranches: a new branch whose
// commit's parent is another branch of the repository copies only the new
// commit's difference: every branch tip is a boundary once a parent outside
// the leased refs is met.
func TestLocalRemoteWriteWidensItsBoundaryToOtherBranches(t *testing.T) {
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-other": f.third})
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "added.txt"), []byte("added\n"), 0o644))
	runGit(t, f.root, "add", ".")
	runGit(t, f.root, "commit", "-q", "-m", "fourth")
	tip := revParse(t, f.root, "HEAD")
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()

	require.NoError(t, git.PushCreate(t.Context(), f.bare, tip, "dispat-a"))
	log.requireNoTransport(t)
	assert.Equal(t, 3, strings.Count(log.String(), looseObjectWrittenMessage), log.String())
	runGit(t, f.bare, "fsck", "--strict", "--no-dangling")
}

// TestLocalRemoteFetchWidensItsBoundaryToEveryRef: a checkout holding a
// fetched commit's parent under a branch of its own, not under a transport
// ref, copies only the new commit's difference, as git fetch's negotiation
// counts every ref the checkout has.
func TestLocalRemoteFetchWidensItsBoundaryToEveryRef(t *testing.T) {
	f := newFetchFixture(t)
	runGit(t, f.checkout, "fetch", "-q", f.bare, "refs/heads/dispat-b:refs/heads/main")
	git, log := newFetchingGitx(f.checkout)
	defer git.CloseObjectReader()
	defer git.CloseLocalRemotes()

	require.NoError(t, git.FetchRefs(t.Context(), f.bare, []string{"dispat-a"}))
	log.requireNoTransport(t)
	assert.Zero(t, log.countVerb("update-ref"), "the transport ref is set through the kept session")
	// The commit, the root tree, payload/, payload/nested/ and the file.
	assert.Equal(t, 5, strings.Count(log.String(), looseObjectWrittenMessage), log.String())
	runGit(t, f.checkout, "fsck", "--strict", "--no-dangling")
}

// TestLocalRemoteWriteVerifiesTheRefsItsCopyStoppedAt: a branch outside the
// write's leases that the copy stopped at, moved before the transaction, fails
// the transaction through its verify line; nothing moves, and the write is
// left to git push, which copies against the refs as they are then.
func TestLocalRemoteWriteVerifiesTheRefsItsCopyStoppedAt(t *testing.T) {
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/dispat-other": f.third})
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "added.txt"), []byte("added\n"), 0o644))
	runGit(t, f.root, "add", ".")
	runGit(t, f.root, "commit", "-q", "-m", "fourth")
	tip := revParse(t, f.root, "HEAD")
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()
	local := localRemoteOf(t, git, f.bare)
	isMoved := false
	local.session.onStep = func(step string, _ *os.Process) {
		if step == refTransactionPrepareStep && !isMoved {
			isMoved = true
			runGit(t, f.bare, "update-ref", "refs/heads/dispat-other", f.second)
		}
	}

	require.NoError(t, git.PushCreate(t.Context(), f.bare, tip, "dispat-a"))
	assert.Equal(t, 1, log.countVerb("push"), "the write was left to git push:\n%s", log.String())
	assert.Equal(t, map[string]string{"refs/heads/dispat-a": tip, "refs/heads/dispat-other": f.second}, f.refs(t))
	runGit(t, f.bare, "fsck", "--strict", "--no-dangling")
}

// TestLocalRemoteFetchVerifiesTheRefsItsCopyStoppedAt: a fetch states the
// value each transport ref was read at and every other ref its copy stopped
// at. A checkout branch read at a value it no longer has, here through a
// parse of packed-refs made to hold the old value, fails the transaction, and
// git fetch fetches against the refs as they are.
func TestLocalRemoteFetchVerifiesTheRefsItsCopyStoppedAt(t *testing.T) {
	f := newFetchFixture(t)
	runGit(t, f.checkout, "fetch", "-q", f.bare, "refs/heads/dispat-b:refs/heads/main")
	runGit(t, f.checkout, "update-ref", "refs/heads/main", f.first)
	runGit(t, f.checkout, "pack-refs", "--all", "--prune")
	git, log := newFetchingGitx(f.checkout)
	defer git.CloseObjectReader()
	defer git.CloseLocalRemotes()
	checkout, err := localRemoteOf(t, git, f.bare).resolveCheckout(t.Context())
	require.NoError(t, err)
	_, err = checkout.refFiles.readPackedRefs()
	require.NoError(t, err)
	checkout.refFiles.mu.Lock()
	checkout.refFiles.packed.refs["refs/heads/main"] = f.second
	checkout.refFiles.packed.parsedAt = time.Now().Add(time.Hour)
	checkout.refFiles.mu.Unlock()

	require.NoError(t, git.FetchRefs(t.Context(), f.bare, []string{"dispat-a"}))
	assert.Equal(t, 1, log.countVerb("fetch"), "the fetch was left to git fetch:\n%s", log.String())
	assert.Equal(t, f.third, readRefMap(t, f.checkout, TransportRefPrefix)[TransportRefPrefix+"dispat-a"])
	runGit(t, f.checkout, "fsck", "--strict", "--no-dangling")
}

// TestLocalRemoteWriteStopsAtAClosureItCopiedBefore: a commit this process
// copied whole into the repository, though no ref points at it any more, is
// where the next copy stops, so its objects are not read back and renewed
// again. A store that states its own prune expiry, a remembered commit that
// is gone, and a closure remembered longer than the memo's lifetime, are
// copied again.
func TestLocalRemoteWriteStopsAtAClosureItCopiedBefore(t *testing.T) {
	commitFile := func(t *testing.T, root, name string) string {
		t.Helper()
		require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(name+"\n"), 0o644))
		runGit(t, root, "add", ".")
		runGit(t, root, "commit", "-q", "-m", name)
		return revParse(t, root, "HEAD")
	}
	cases := []struct {
		name        string
		prepare     func(t *testing.T, f *writeFixture, local *localRepositoryRemote)
		wantWritten int
	}{
		// The new commit, its root tree and its blob.
		{name: "remembered", wantWritten: 3},
		{name: "prune expiry stated", wantWritten: 6, prepare: func(t *testing.T, f *writeFixture, _ *localRepositoryRemote) {
			runGit(t, f.bare, "config", "gc.pruneExpire", "now")
		}},
		{name: "remembered commit pruned", wantWritten: 6, prepare: func(t *testing.T, f *writeFixture, local *localRepositoryRemote) {
			for oid := range local.writtenClosures.remembered {
				require.NoError(t, os.Remove(filepath.Join(f.bare, "objects", oid[:2], oid[2:])))
			}
		}},
		{name: "lifetime over", wantWritten: 6, prepare: func(t *testing.T, _ *writeFixture, local *localRepositoryRemote) {
			local.writtenClosures.mu.Lock()
			defer local.writtenClosures.mu.Unlock()
			for oid := range local.writtenClosures.remembered {
				local.writtenClosures.remembered[oid] = time.Now().Add(-localClosureMemoLifetime)
			}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newWriteFixture(t)
			f.seed(t, map[string]string{"refs/heads/base": f.third})
			first := commitFile(t, f.root, "first.txt")
			second := commitFile(t, f.root, "second.txt")
			git, log := newLoggedGitx(f.root)
			defer git.CloseLocalRemotes()
			local := localRemoteOf(t, git, f.bare)
			require.NoError(t, git.PushCreate(t.Context(), f.bare, first, "dispat-a"))
			runGit(t, f.bare, "update-ref", "-d", "refs/heads/dispat-a")
			if c.prepare != nil {
				c.prepare(t, f, local)
			}

			log.Reset()
			require.NoError(t, git.PushCreate(t.Context(), f.bare, second, "dispat-b"))
			log.requireNoTransport(t)
			assert.Equal(t, c.wantWritten, strings.Count(log.String(), looseObjectWrittenMessage), log.String())
			runGit(t, f.bare, "fsck", "--strict", "--no-dangling")
		})
	}
}

// TestLocalRemoteWriteOfARememberedClosureTheSourceLostFails: a remembered
// commit is no reason to leave objects out when this side no longer holds
// it, since git push would read it here and fail, and so does the write.
func TestLocalRemoteWriteOfARememberedClosureTheSourceLostFails(t *testing.T) {
	f := newWriteFixture(t)
	f.seed(t, map[string]string{"refs/heads/base": f.third})
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "lost.txt"), []byte("lost\n"), 0o644))
	runGit(t, f.root, "add", ".")
	runGit(t, f.root, "commit", "-q", "-m", "lost")
	lost := revParse(t, f.root, "HEAD")
	git, _ := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()
	require.NoError(t, git.PushCreate(t.Context(), f.bare, lost, "dispat-a"))
	runGit(t, f.bare, "update-ref", "-d", "refs/heads/dispat-a")
	runGit(t, f.root, "reset", "-q", "--hard", f.third)
	require.NoError(t, os.Remove(filepath.Join(f.root, ".git", "objects", lost[:2], lost[2:])))

	require.Error(t, git.PushCreate(t.Context(), f.bare, lost, "dispat-b"))
	assert.NotContains(t, runGit(t, f.bare, "for-each-ref"), "dispat-b")
}

// commitTree writes a commit over a tree given as mktree lines, on parent.
func commitTree(t *testing.T, root, parent string, lines ...string) string {
	t.Helper()
	tree := strings.TrimSpace(runGitInput(t, root, strings.Join(lines, "\n")+"\n", "mktree"))
	args := []string{"commit-tree", tree, "-m", "shape"}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	return revParse(t, root, strings.TrimSpace(runGit(t, root, args...)))
}

// TestLocalRemoteLeavesWhatTheCopyCannotReadToTheTransport: a tree holding an
// entry mode git accepts and does not write itself (100664) is pushed and
// fetched by git, which carries it, with the transport's answer, and never
// fails for being unreadable here.
func TestLocalRemoteLeavesWhatTheCopyCannotReadToTheTransport(t *testing.T) {
	f := newFetchFixture(t)
	blob := writeLooseBlob(t, f.root, "group writable\n")
	tip := commitTree(t, f.root, f.third, fmt.Sprintf("100664 blob %s\tgroup.txt", blob))
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()

	require.NoError(t, git.PushAdvance(t.Context(), f.bare, tip, "dispat-a", f.third))
	assert.Equal(t, 1, log.countVerb("push"), "the write went to git")
	assert.Equal(t, tip, f.refs(t)["refs/heads/dispat-a"])

	fetching, fetchLog := newFetchingGitx(f.checkout)
	defer fetching.CloseObjectReader()
	defer fetching.CloseLocalRemotes()
	require.NoError(t, fetching.FetchRefs(t.Context(), f.bare, []string{"dispat-a"}))
	assert.Equal(t, 1, fetchLog.countVerb("fetch"), "the fetch went to git")
	require.NoError(t, fetching.ResolveFetchedCommit(t.Context(), TransportRefPrefix+"dispat-a", tip, 1))
}

// TestLocalRemoteWriteOfAClosureThisCheckoutLacksGoesToGit: an object below
// the tip this checkout does not hold is the transport's to answer, not a
// failure of unknown outcome.
func TestLocalRemoteWriteOfAClosureThisCheckoutLacksGoesToGit(t *testing.T) {
	f := newWriteFixture(t)
	blob := revParse(t, f.root, f.third+":payload/nested/file.txt")
	require.NoError(t, os.Remove(filepath.Join(f.root, ".git", "objects", blob[:2], blob[2:])))
	git, log := newLoggedGitx(f.root)
	defer git.CloseLocalRemotes()

	err := git.PushCreate(t.Context(), f.bare, f.third, "dispat-a")
	require.Error(t, err)
	assert.Equal(t, 1, log.countVerb("push"), "the write went to git")
	assert.Empty(t, f.refs(t))
}

// TestLocalRemoteFetchFromAShallowRepository: a shallow repository is fetched
// from by git, and both namings of it answer the same.
func TestLocalRemoteFetchFromAShallowRepository(t *testing.T) {
	type answer struct {
		err  bool
		refs string
	}
	answers := map[string]answer{}
	for _, strategy := range remoteStrategies {
		f := newFetchFixture(t)
		shallow := filepath.Join(t.TempDir(), "shallow.git")
		out, err := exec.Command("git", "clone", "-q", "--bare", "--depth", "1", "--branch", "dispat-a", "file://"+f.bare, shallow).CombinedOutput()
		require.NoError(t, err, "%s", out)
		require.FileExists(t, filepath.Join(shallow, "shallow"))
		git, log := newFetchingGitx(f.checkout)
		err = git.FetchRefs(t.Context(), strategy.address(shallow), []string{"dispat-a"})
		if strategy.isDirect {
			assert.Equal(t, 1, log.countVerb("fetch"), "the fetch went to git")
		}
		answers[strategy.name] = answer{err: err != nil, refs: runGit(t, f.checkout, "for-each-ref", "--format=%(refname) %(objectname)")}
		git.CloseLocalRemotes()
		git.CloseObjectReader()
	}
	assert.Equal(t, answers["transport"], answers["local"])
}

// copyFixture is a checkout and an empty bare store a copy writes into.
type copyFixture struct {
	root, bare string
	source     *LocalGitx
	target     *LocalGitx
}

func newCopyFixture(t *testing.T) *copyFixture {
	t.Helper()
	f := newWriteFixture(t)
	source, target := &LocalGitx{Dir: f.root}, &LocalGitx{Dir: f.bare}
	source.RememberImmutableObjects()
	target.RememberImmutableObjects()
	t.Cleanup(source.CloseObjectReader)
	t.Cleanup(target.CloseObjectReader)
	return &copyFixture{root: f.root, bare: f.bare, source: source, target: target}
}

func (f *copyFixture) copier() localObjectCopy {
	return localObjectCopy{source: f.source, destination: f.target, maxCount: localObjectCopyMaximumCount}
}

func (f *copyFixture) countObjects(t *testing.T) string {
	t.Helper()
	return runGit(t, f.bare, "count-objects")
}

// TestLocalObjectCopyOrdersReferencedObjectsFirst: every object is written
// after everything of the copy it names, so a copy stopped after any object
// leaves only complete closures.
func TestLocalObjectCopyOrdersReferencedObjectsFirst(t *testing.T) {
	f := newCopyFixture(t)
	tip := revParse(t, f.root, "HEAD")
	copier := f.copier()
	collected, err := copier.collect(t.Context(), transportObjectFormatSHA1, []string{tip})
	require.NoError(t, err)
	require.Greater(t, len(collected), 3)
	written := map[string]bool{}
	for _, layer := range orderCopiedLayers(collected) {
		for _, object := range layer {
			for _, reference := range object.references {
				if _, isCollected := collected[reference]; isCollected {
					assert.True(t, written[reference], "%s is written before %s", reference, object.object.oid)
				}
			}
		}
		for _, object := range layer {
			written[object.object.oid] = true
		}
	}
	assert.Len(t, written, len(collected))
	require.NoError(t, copier.copyClosures(t.Context(), []string{tip}))
	runGit(t, f.bare, "update-ref", "refs/heads/copied", tip)
	runGit(t, f.bare, "fsck", "--strict", "--no-dangling")
}

// TestLocalObjectCopyCutShortIsNotPastItsCeilings: a copy whose caller ends
// while it reads answers the caller's end. The end kills the reader, and a
// read on a killed reader reports a transport limit; taken for a copy past
// the ceilings, it was remembered, and the next fetch or write of the same
// objects went to the git transport.
func TestLocalObjectCopyCutShortIsNotPastItsCeilings(t *testing.T) {
	f := newCopyFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	tip, parent := revParse(t, f.root, "HEAD"), revParse(t, f.root, "HEAD^")
	copier := f.copier()
	copier.boundary = map[string]string{parent: "refs/heads/dispat-a"}
	// The walk asks whether the destination holds the parent, then reads it
	// for comparison: the caller ends between the two, and the reader is
	// broken as the kill that follows the end breaks it.
	copier.holdsCommit = func(string) bool {
		cancel()
		f.source.objectBatch().reader.isBroken = true
		return true
	}

	_, err := copier.collect(ctx, transportObjectFormatSHA1, []string{tip})

	require.ErrorIs(t, err, context.Canceled)
	require.NotErrorIs(t, err, errLocalCopyOverCeiling, "a copy cut short is not one past the ceilings")
}

// TestLocalObjectCopyDeclinesWhatItDoesNotCarry: a tag, a gitlink, a link and
// a name git checks by rules of its own are each left to the transport before
// anything is written.
func TestLocalObjectCopyDeclinesWhatItDoesNotCarry(t *testing.T) {
	cases := map[string]func(t *testing.T, root string) string{
		"tag": func(t *testing.T, root string) string {
			runGit(t, root, "tag", "-a", "annotated", "-m", "annotated")
			return revParse(t, root, "refs/tags/annotated")
		},
		"gitlink": func(t *testing.T, root string) string {
			return commitTree(t, root, "", fmt.Sprintf("160000 commit %s\tmodule", revParse(t, root, "HEAD")))
		},
		"link": func(t *testing.T, root string) string {
			return commitTree(t, root, "", fmt.Sprintf("120000 blob %s\tlink", writeLooseBlob(t, root, "target")))
		},
	}
	for name, make := range cases {
		t.Run(name, func(t *testing.T) {
			f := newCopyFixture(t)
			tip := make(t, f.root)
			before := f.countObjects(t)
			err := f.copier().copyClosures(t.Context(), []string{tip})
			require.ErrorIs(t, err, errLocalCopyDeclined)
			assert.Equal(t, before, f.countObjects(t), "nothing was written")
		})
	}
}

// TestLocalObjectCopyCarriesNamesGitJudgesOnlyWhenStrict: entry names the
// transport writes without --strict (a dot file, a .gitignore, a non-ASCII
// name) are copied, so most real trees are not left to the transport.
func TestLocalObjectCopyCarriesNamesGitJudgesOnlyWhenStrict(t *testing.T) {
	f := newCopyFixture(t)
	tip := commitTree(t, f.root, "", fmt.Sprintf("100644 blob %s\t.gitignore\n100644 blob %s\tcaf\u00e9.txt",
		writeLooseBlob(t, f.root, "ignored\n"), writeLooseBlob(t, f.root, "named\n")))
	require.NoError(t, f.copier().copyClosures(t.Context(), []string{tip}))
	runGit(t, f.bare, "cat-file", "-e", tip+"^{tree}")
}

// TestLocalObjectCopyCeilingIsTheUnpackLimit: a copy of as many objects as
// an unpack limit an operator stated is left to the transport, as git keeps
// it as a pack, and the same copy is not read again. git's default limit is
// no ceiling: it is where the copy starts syncing.
func TestLocalObjectCopyCeilingIsTheUnpackLimit(t *testing.T) {
	f := newCopyFixture(t)
	tip := revParse(t, f.root, "HEAD")
	collected, err := f.copier().collect(t.Context(), transportObjectFormatSHA1, []string{tip})
	require.NoError(t, err)
	values := settingValues{localRemoteReceiveUnpackLimit: {value: fmt.Sprint(len(collected))}}
	copier := f.copier()
	copier.maxCount = resolveCopyLimits(values, localRemoteReceiveUnpackLimit).maxCount
	memo := &localCopyCeilingMemo{}
	require.ErrorIs(t, memo.copyWithMemo(t.Context(), copier, []string{tip}), errLocalCopyOverCeiling)
	err = memo.copyWithMemo(t.Context(), copier, []string{tip})
	require.ErrorIs(t, err, errLocalCopyOverCeiling)
	assert.Contains(t, err.Error(), localObjectCopyRememberedReasonText)

	values[localRemoteReceiveUnpackLimit] = settingValue{value: fmt.Sprint(len(collected) + 1)}
	copier.maxCount = resolveCopyLimits(values, localRemoteReceiveUnpackLimit).maxCount
	require.NoError(t, memo.copyWithMemo(t.Context(), copier, []string{tip}))

	assert.Equal(t, localCopyLimits{maxCount: localObjectCopyMaximumCount, syncCount: localObjectCopyDefaultUnpackLimit},
		resolveCopyLimits(settingValues{}, localRemoteReceiveUnpackLimit))
	assert.Equal(t, localCopyLimits{maxCount: localObjectCopyMaximumCount, syncCount: localObjectCopyDefaultUnpackLimit},
		resolveCopyLimits(settingValues{localRemoteReceiveUnpackLimit: {value: "-1"}}, localRemoteReceiveUnpackLimit),
		"a negative limit is no limit stated")
	assert.Equal(t, localCopyLimits{maxCount: 6}, resolveCopyLimits(settingValues{localRemoteReceiveUnpackLimit: {value: "-1"},
		localRemoteTransferUnpackLimitSetting: {value: "7"}}, localRemoteReceiveUnpackLimit))
	assert.Equal(t, localCopyLimits{maxCount: localObjectCopyMaximumCount},
		resolveCopyLimits(settingValues{localRemoteFetchUnpackLimit: {value: "2k"}}, localRemoteFetchUnpackLimit))
	assert.Equal(t, localCopyLimits{maxCount: -1},
		resolveCopyLimits(settingValues{localRemoteFetchUnpackLimit: {value: "many"}}, localRemoteFetchUnpackLimit))
}

// manyFilesCommit commits count new files in the checkout and answers the
// commit: count blobs, one tree for them, the root tree and the commit.
func manyFilesCommit(t *testing.T, root string, count int) string {
	t.Helper()
	folder := filepath.Join(root, "many")
	require.NoError(t, os.MkdirAll(folder, 0o755))
	for i := range count {
		require.NoError(t, os.WriteFile(filepath.Join(folder, fmt.Sprintf("f%d", i)), []byte(fmt.Sprintf("%d\n", i)), 0o644))
	}
	runGit(t, root, "add", ".")
	runGit(t, root, "commit", "-q", "-m", "many")
	return revParse(t, root, "HEAD")
}

// TestLocalRemoteCopyFollowsTheUnpackLimitStated: with no unpack limit
// stated, a copy of more objects than git's default limit is made in place
// and synced, file by file and folder by folder, before the ref moves, as
// git syncs the pack it would have kept; a smaller one is not synced, as git
// does not sync loose objects. A limit an operator stated is obeyed: a copy
// of that many objects goes to the transport, and one below it is not
// synced.
func TestLocalRemoteCopyFollowsTheUnpackLimitStated(t *testing.T) {
	const manyCount = 150
	cases := []struct {
		name       string
		count      int
		setting    string
		value      string
		isHanded   bool
		wantSynced bool
	}{
		{name: "no limit, many objects", count: manyCount, wantSynced: true},
		{name: "no limit, few objects", count: 3},
		{name: "receive.unpackLimit at the default", count: manyCount, setting: "receive.unpackLimit", value: "100", isHanded: true},
		{name: "transfer.unpackLimit at the default", count: manyCount, setting: "transfer.unpackLimit", value: "100", isHanded: true},
		{name: "receive.unpackLimit above the copy", count: manyCount, setting: "receive.unpackLimit", value: "500"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := newWriteFixture(t)
			f.seed(t, map[string]string{"refs/heads/base": f.third})
			if c.setting != "" {
				runGit(t, f.bare, "config", c.setting, c.value)
			}
			tip := manyFilesCommit(t, f.root, c.count)
			git, log := newLoggedGitx(f.root)
			defer git.CloseLocalRemotes()

			require.NoError(t, git.PushCreate(t.Context(), f.bare, tip, "dispat-a"))
			runGit(t, f.bare, "fsck", "--strict", "--no-dangling")
			if c.isHanded {
				assert.Equal(t, 1, log.countVerb("push"), log.String())
				assert.Zero(t, strings.Count(log.String(), looseObjectWrittenMessage), "nothing was written before the hand-over")
				return
			}
			log.requireNoTransport(t)
			assert.Equal(t, c.count+3, strings.Count(log.String(), looseObjectWrittenMessage))
			assert.Equal(t, c.wantSynced, strings.Contains(log.String(), `"synced":true`))
			assert.Equal(t, !c.wantSynced, strings.Contains(log.String(), `"synced":false`))
		})
	}
}

// TestLocalRemoteFetchFollowsTheUnpackLimitStated is the same for a fetch,
// whose limit is the checkout's fetch.unpackLimit.
func TestLocalRemoteFetchFollowsTheUnpackLimitStated(t *testing.T) {
	for _, isStated := range []bool{false, true} {
		t.Run(fmt.Sprint("stated ", isStated), func(t *testing.T) {
			f := newFetchFixture(t)
			tip := manyFilesCommit(t, f.root, 150)
			f.seed(t, map[string]string{"refs/heads/dispat-a": tip})
			if isStated {
				runGit(t, f.checkout, "config", "fetch.unpackLimit", "100")
			}
			git, log := newFetchingGitx(f.checkout)
			defer git.CloseObjectReader()
			defer git.CloseLocalRemotes()

			require.NoError(t, git.FetchRefs(t.Context(), f.bare, []string{"dispat-a"}))
			runGit(t, f.checkout, "fsck", "--strict", "--no-dangling")
			if isStated {
				assert.Equal(t, 1, log.countVerb("fetch"), log.String())
				return
			}
			log.requireNoTransport(t)
			assert.Contains(t, log.String(), `"synced":true`)
		})
	}
}

// TestParseCopiedCommit: the tree and every parent of a merge, and nothing of
// a signature or a merged tag's continuation lines.
func TestParseCopiedCommit(t *testing.T) {
	tree, first, second := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)
	signed := "tree " + tree + "\nparent " + first + "\nparent " + second + "\nauthor a <a> 1 +0000\ncommitter a <a> 1 +0000\n" +
		"mergetag object " + second + "\n type commit\n tag v1\n tree " + strings.Repeat("d", 40) + "\n parent " +
		strings.Repeat("e", 40) + "\ngpgsig -----BEGIN PGP SIGNATURE-----\n parent " + strings.Repeat("f", 40) +
		"\n -----END PGP SIGNATURE-----\n\nmessage\nparent " + strings.Repeat("9", 40) + "\n"
	parsedTree, parents, err := parseCopiedCommit([]byte(signed))
	require.NoError(t, err)
	assert.Equal(t, tree, parsedTree)
	assert.Equal(t, []string{first, second}, parents)

	_, _, err = parseCopiedCommit([]byte("author a <a> 1 +0000\n\nno tree\n"))
	require.Error(t, err)
	_, _, err = parseCopiedCommit([]byte("tree " + tree + "\nparent HEAD\n\n"))
	require.Error(t, err)
}
