// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"bytes"
	"compress/zlib"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// cacheObjectKinds are the objects of the fixture's third commit, one of
// each kind a fetch can find damaged.
var cacheObjectKinds = []struct {
	name string
	find func(t *testing.T, f *fetchFixture) string
}{
	{name: "commit", find: func(_ *testing.T, f *fetchFixture) string { return f.third }},
	{name: "root tree", find: func(t *testing.T, f *fetchFixture) string { return revParse(t, f.root, f.third+"^{tree}") }},
	{name: "nested tree", find: func(t *testing.T, f *fetchFixture) string { return revParse(t, f.root, f.third+":payload/nested") }},
	{name: cacheBlobKindName, find: func(t *testing.T, f *fetchFixture) string {
		return revParse(t, f.root, f.third+":payload/nested/file.txt")
	}},
}

// cacheObjectDamages are the files a power loss after an unsynced write
// leaves under an object's name, and another object's whole file.
var cacheObjectDamages = []struct {
	name   string
	damage func(t *testing.T, f *fetchFixture, objects, oid string)
}{
	{name: "empty", damage: func(t *testing.T, _ *fetchFixture, objects, oid string) {
		writeEmptyLooseObject(t, objects, oid)
	}},
	{name: "truncated", damage: func(t *testing.T, f *fetchFixture, objects, oid string) {
		truncateLooseObject(t, f, objects, oid)
	}},
	{name: "zero filled", damage: func(t *testing.T, f *fetchFixture, objects, oid string) {
		content, err := os.ReadFile(filepath.Join(f.root, ".git", "objects", oid[:2], oid[2:]))
		require.NoError(t, err)
		writeLooseFile(t, objects, oid, make([]byte, len(content)))
	}},
	{name: "another object", damage: func(t *testing.T, f *fetchFixture, objects, oid string) {
		other := f.first
		if oid == other {
			other = f.second
		}
		content, err := os.ReadFile(filepath.Join(f.root, ".git", "objects", other[:2], other[2:]))
		require.NoError(t, err)
		writeLooseFile(t, objects, oid, content)
	}},
}

// writeLooseFile puts content under an object's name in a store, read-only
// as git leaves its object files.
func writeLooseFile(t *testing.T, objects, oid string, content []byte) {
	t.Helper()
	path := filepath.Join(objects, oid[:2], oid[2:])
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	if _, err := os.Lstat(path); err == nil {
		require.NoError(t, os.Chmod(path, 0o644))
	}
	require.NoError(t, os.WriteFile(path, content, 0o444))
}

// cacheFetchStrategies are the ways a node's cache fetches: git writes the
// fetch for a mailbox named by a URL and for a store left to git, and the
// node writes it in place otherwise.
var cacheFetchStrategies = []struct {
	name    string
	address func(bare string) string
	setting []string
	// isWrittenByGit is a fetch git writes into the cache.
	isWrittenByGit bool
}{
	{name: "a mailbox named by a URL", address: remoteStrategies[0].address, isWrittenByGit: true},
	{name: "a store left to git", address: remoteStrategies[1].address, setting: []string{"core.fsync", "none"},
		isWrittenByGit: true},
	{name: "in place", address: remoteStrategies[1].address},
}

// cacheBlobKindName is the kind of object git does not read when it unpacks
// a fetch the cache already holds it for.
const cacheBlobKindName = "blob"

// TestCacheFetchRepairsEveryKindAndDamage: a node's cache holding a damaged
// loose file of any kind of object the fetch brings, however it is damaged,
// fetches it whole in one FetchRefs, whoever writes the fetch, and every
// object the tip reaches is readable afterwards. A blob is the exception
// where git writes a small fetch: git unpacks it and reads no blob the cache
// holds, as on any repository (see TestCacheFetchRepairsAHeldBlobInAPackGitKeeps).
func TestCacheFetchRepairsEveryKindAndDamage(t *testing.T) {
	for _, strategy := range cacheFetchStrategies {
		for _, kind := range cacheObjectKinds {
			if strategy.isWrittenByGit && kind.name == cacheBlobKindName {
				continue
			}
			for _, damage := range cacheObjectDamages {
				t.Run(strategy.name+", "+kind.name+", "+damage.name, func(t *testing.T) {
					f := newFetchFixture(t)
					objects := filepath.Join(f.checkout, ".git", "objects")
					oid := kind.find(t, f)
					damage.damage(t, f, objects, oid)
					if strategy.setting != nil {
						runGit(t, f.checkout, "config", strategy.setting[0], strategy.setting[1])
					}
					git, log := newFetchingGitx(f.checkout)
					git.MarkDispensableCache()
					defer git.CloseObjectReader()
					defer git.CloseLocalRemotes()

					require.NoError(t, git.FetchRefs(t.Context(), strategy.address(f.bare), []string{"dispat-a"}), log.String())
					requireReadableGraph(t, f.checkout, f.third)
					assert.Equal(t, f.third, readRefMap(t, f.checkout, TransportRefPrefix)[TransportRefPrefix+"dispat-a"])
					assert.LessOrEqual(t, log.countVerb("fetch"), 2, "the fetch is run at most once more")
					requireNoTemporaryObjects(t, objects)
				})
			}
		}
	}
}

// TestCacheFetchRemovesALooseFileGitFoundCorrupt: any store but a node's
// cache keeps a cut file a fetch git writes fails over, and its fetch fails
// as git's does.
func TestCacheFetchRemovesALooseFileGitFoundCorrupt(t *testing.T) {
	for _, strategy := range cacheFetchStrategies[:2] {
		t.Run(strategy.name, func(t *testing.T) {
			f := newFetchFixture(t)
			objects := filepath.Join(f.checkout, ".git", "objects")
			tree := revParse(t, f.root, f.third+"^{tree}")
			truncateLooseObject(t, f, objects, tree)
			path := filepath.Join(objects, tree[:2], tree[2:])
			cut, err := os.ReadFile(path)
			require.NoError(t, err)
			if strategy.setting != nil {
				runGit(t, f.checkout, "config", strategy.setting[0], strategy.setting[1])
			}
			git, log := newFetchingGitx(f.checkout)
			defer git.CloseObjectReader()
			defer git.CloseLocalRemotes()

			require.Error(t, git.FetchRefs(t.Context(), strategy.address(f.bare), []string{"dispat-a"}))
			kept, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, cut, kept, "the cut file stays")
			assert.NotContains(t, log.String(), cacheCorruptObjectRemovedText)
			assert.Equal(t, 1, log.countVerb("fetch"))
		})
	}
}

// TestCacheFetchRunsOnceMoreAndRepairsWhatEachFetchNames: two cut files of
// one fetch git writes are named one per git run. The cache runs the fetch
// once more and never a third time; the files each run named are gone, so
// the next FetchRefs succeeds with one fetch.
func TestCacheFetchRunsOnceMoreAndRepairsWhatEachFetchNames(t *testing.T) {
	f := newFetchFixture(t)
	objects := filepath.Join(f.checkout, ".git", "objects")
	tree := revParse(t, f.root, f.third+"^{tree}")
	nested := revParse(t, f.root, f.third+":payload/nested")
	truncateLooseObject(t, f, objects, tree)
	truncateLooseObject(t, f, objects, nested)
	git, log := newFetchingGitx(f.checkout)
	git.MarkDispensableCache()
	defer git.CloseObjectReader()
	defer git.CloseLocalRemotes()

	err := git.FetchRefs(t.Context(), "file://"+f.bare, []string{"dispat-a"})
	assert.Equal(t, 2, log.countVerb("fetch"), "the fetch is run exactly once more: %s", log.String())
	assert.Equal(t, 2, strings.Count(log.String(), cacheCorruptObjectRemovedText), log.String())
	assert.NoFileExists(t, filepath.Join(objects, tree[:2], tree[2:]))
	assert.NoFileExists(t, filepath.Join(objects, nested[:2], nested[2:]))
	if err == nil {
		requireReadableGraph(t, f.checkout, f.third)
		return
	}
	log.Reset()
	require.NoError(t, git.FetchRefs(t.Context(), "file://"+f.bare, []string{"dispat-a"}), log.String())
	assert.Equal(t, 1, log.countVerb("fetch"))
	requireReadableGraph(t, f.checkout, f.third)
}

// TestCacheFetchNeverAnswersSuccessWithoutWhatItRemoved: a cut tree below a
// commit the cache already holds, shared by the tip a fetch brings. git
// fails over it, the cache removes it, and the fetch run again either brings
// it back, and the tip is readable, or fails naming the cache, the object
// and the file. It never answers success with the object missing.
func TestCacheFetchNeverAnswersSuccessWithoutWhatItRemoved(t *testing.T) {
	f := newFetchFixture(t)
	objects := filepath.Join(f.checkout, ".git", "objects")
	// The cache holds the third commit loose, as an unpacked fetch leaves it.
	runGit(t, f.checkout, "-c", "fetch.unpackLimit=100000", "fetch", "-q", "--no-tags", f.bare,
		"+refs/heads/dispat-a:"+TransportRefPrefix+"dispat-a")
	require.NoError(t, os.WriteFile(filepath.Join(f.root, "top.txt"), []byte("fourth\n"), 0o644))
	runGit(t, f.root, "add", ".")
	runGit(t, f.root, "commit", "-q", "-m", "fourth")
	fourth := revParse(t, f.root, "HEAD")
	f.seed(t, map[string]string{"refs/heads/dispat-a": fourth})
	payload := revParse(t, f.root, fourth+":payload")
	require.Equal(t, payload, revParse(t, f.root, f.third+":payload"))
	whole, err := os.ReadFile(filepath.Join(f.root, ".git", "objects", payload[:2], payload[2:]))
	require.NoError(t, err)
	writeLooseFile(t, objects, payload, whole[:len(whole)/2])
	git, log := newFetchingGitx(f.checkout)
	git.MarkDispensableCache()
	defer git.CloseObjectReader()
	defer git.CloseLocalRemotes()

	err = git.FetchRefs(t.Context(), "file://"+f.bare, []string{"dispat-a"})
	require.Contains(t, log.String(), cacheCorruptObjectRemovedText, "git named the shared tree")
	if !isRefetchVersion(git.GitVersion(t.Context())) {
		path := filepath.Join(objects, payload[:2], payload[2:])
		for _, part := range []string{f.checkout, payload, path} {
			assert.ErrorContains(t, err, part)
		}
		return
	}
	require.NoError(t, err, "--refetch brings the tree below the held commit: %s", log.String())
	requireReadableGraph(t, f.checkout, fourth)
}

// TestCacheFetchAgainFailsForAnObjectItDidNotBringBack: the fetch run again
// succeeds but does not bring an object the cache removed, as for an object
// no fetched ref reaches. The fetch fails, and the error names the cache, the
// object and its file.
func TestCacheFetchAgainFailsForAnObjectItDidNotBringBack(t *testing.T) {
	f := newFetchFixture(t)
	git, log := newFetchingGitx(f.checkout)
	git.MarkDispensableCache()
	defer git.CloseObjectReader()
	absent := cacheRemovedObject{oid: randomObjectID(t, 20), path: filepath.Join(f.checkout, ".git", "objects", "ab", "cd")}
	args := []string{"fetch", "--no-tags", "--no-write-fetch-head", "--", "file://" + f.bare,
		"+refs/heads/dispat-a:" + TransportRefPrefix + "dispat-a"}

	err := git.fetchCacheAgain(t.Context(), cacheFetchAgain{remote: "file://" + f.bare, branches: []string{"dispat-a"},
		args: args, removed: []cacheRemovedObject{absent}})
	require.Error(t, err, log.String())
	for _, part := range []string{f.checkout, absent.oid, absent.path} {
		assert.ErrorContains(t, err, part)
	}
	assert.Equal(t, f.third, readRefMap(t, f.checkout, TransportRefPrefix)[TransportRefPrefix+"dispat-a"],
		"the fetch itself ran")
}

// TestCacheRemovesOnlyALooseFileThatDoesNotHoldItsObject: of the objects
// git's error names, the cache removes a regular file that is not its
// object, another object's whole file among them, and keeps a whole file, a
// link and a name with no file; unmarked handles remove nothing.
func TestCacheRemovesOnlyALooseFileThatDoesNotHoldItsObject(t *testing.T) {
	f := newFetchFixture(t)
	rootObjects := filepath.Join(f.root, ".git", "objects")
	objects := filepath.Join(f.checkout, ".git", "objects")
	cut := revParse(t, f.root, f.third+"^{tree}")
	whole := revParse(t, f.root, f.third+":payload/nested/file.txt")
	linked := revParse(t, f.root, f.third+":payload/nested")
	other := f.third
	absent := f.second
	truncateLooseObject(t, f, objects, cut)
	copyLooseObject(t, rootObjects, objects, whole)
	content, err := os.ReadFile(filepath.Join(rootObjects, f.first[:2], f.first[2:]))
	require.NoError(t, err)
	writeLooseFile(t, objects, other, content)
	elsewhere := filepath.Join(t.TempDir(), "objects")
	truncateLooseObject(t, f, elsewhere, linked)
	require.NoError(t, os.MkdirAll(filepath.Join(objects, linked[:2]), 0o755))
	require.NoError(t, os.Symlink(filepath.Join(elsewhere, linked[:2], linked[2:]), filepath.Join(objects, linked[:2], linked[2:])))
	for _, isNodeCache := range []bool{false, true} {
		git, log := newFetchingGitx(f.checkout)
		if isNodeCache {
			git.MarkDispensableCache()
		}
		assert.Empty(t, git.removeCorruptLooseObjects(t.Context(), nameCorruptObjects(whole, linked, absent)), log.String())
		removed := git.removeCorruptLooseObjects(t.Context(), nameCorruptObjects(whole, cut, linked, other, absent))
		if isNodeCache {
			assert.Equal(t, []cacheRemovedObject{
				{oid: cut, path: filepath.Join(objects, cut[:2], cut[2:])},
				{oid: other, path: filepath.Join(objects, other[:2], other[2:])},
			}, removed)
			assert.Equal(t, 2, strings.Count(log.String(), cacheCorruptObjectRemovedText), log.String())
		} else {
			assert.Empty(t, removed)
			assert.NotContains(t, log.String(), cacheCorruptObjectRemovedText)
		}
		git.CloseObjectReader()
	}
	assert.NoFileExists(t, filepath.Join(objects, cut[:2], cut[2:]))
	assert.NoFileExists(t, filepath.Join(objects, other[:2], other[2:]))
	assert.FileExists(t, filepath.Join(objects, whole[:2], whole[2:]))
	info, err := os.Lstat(filepath.Join(objects, linked[:2], linked[2:]))
	require.NoError(t, err)
	assert.NotZero(t, info.Mode()&os.ModeSymlink, "the link is kept")
}

// nameCorruptObjects is a git error naming each object as a corrupt loose
// object, in two of git's phrasings.
func nameCorruptObjects(oids ...string) error {
	var lines []string
	for _, oid := range oids {
		lines = append(lines, fmt.Sprintf("error: corrupt loose object '%s'", oid),
			fmt.Sprintf("fatal: loose object %s (stored in .git/objects/%s/%s) is corrupt", oid, oid[:2], oid[2:]))
	}
	return errors.New(strings.Join(lines, "\n"))
}

// TestFindCorruptLooseObjectsReadsGitsPhrasings: every phrasing git uses for
// a loose file it could not read gives the id, once, in the order named;
// an id of the other hash length is not taken; more ids than one fetch is
// repaired for are refused.
func TestFindCorruptLooseObjectsReadsGitsPhrasings(t *testing.T) {
	oid := strings.Repeat("ab", 20)
	phrasings := []string{
		"error: object file .git/objects/ab/" + oid[2:] + " is empty",
		"fatal: bad tree object " + oid,
		"fatal: bad object " + oid,
		"error: corrupt loose object '" + oid + "'",
		"fatal: loose object " + oid + " (stored in .git/objects/ab/" + oid[2:] + ") is corrupt",
		"error: garbage at end of loose object '" + oid + "'",
		"error: unable to unpack " + oid + " header",
		"fatal: cannot read existing object info " + oid,
		"error: Object " + oid + " not a tree",
		"fatal: SHA1 COLLISION FOUND WITH " + oid + " !",
	}
	for _, phrasing := range phrasings {
		oids, isOver := findCorruptLooseObjects(phrasing, len(oid))
		assert.Equal(t, []string{oid}, oids, phrasing)
		assert.False(t, isOver)
		assert.True(t, isCorruptLooseObjectNamed(phrasing), phrasing)
	}
	oids, _ := findCorruptLooseObjects(strings.Join(phrasings, "\n"), len(oid))
	assert.Equal(t, []string{oid}, oids, "an id named in several ways is read once")
	oids, _ = findCorruptLooseObjects(phrasings[0], hex.EncodedLen(32))
	assert.Empty(t, oids, "an id of the other hash length is not taken")
	oids, _ = findCorruptLooseObjects("fatal: bad object "+strings.Repeat("cd", 32), len(oid))
	assert.Empty(t, oids)
	assert.False(t, isCorruptLooseObjectNamed("fatal: could not read from remote repository"))

	var many []string
	for index := range cacheCorruptObjectMaximumCount + 1 {
		many = append(many, fmt.Sprintf("fatal: bad object %040x", index+1))
	}
	oids, isOver := findCorruptLooseObjects(strings.Join(many[:cacheCorruptObjectMaximumCount], "\n"), len(oid))
	assert.Len(t, oids, cacheCorruptObjectMaximumCount)
	assert.False(t, isOver)
	_, isOver = findCorruptLooseObjects(strings.Join(many, "\n"), len(oid))
	assert.True(t, isOver)
}

// TestCacheRemovesNothingOverTheBound: a failed fetch naming more broken
// loose files than one fetch is repaired for removes none of them and says
// so; at the bound every one goes.
func TestCacheRemovesNothingOverTheBound(t *testing.T) {
	f := newFetchFixture(t)
	objects := filepath.Join(f.checkout, ".git", "objects")
	var oids []string
	for range cacheCorruptObjectMaximumCount + 1 {
		oid := randomObjectID(t, 20)
		writeLooseFile(t, objects, oid, []byte("not an object"))
		oids = append(oids, oid)
	}
	git, log := newFetchingGitx(f.checkout)
	git.MarkDispensableCache()
	defer git.CloseObjectReader()

	assert.Empty(t, git.removeCorruptLooseObjects(t.Context(), nameCorruptObjects(oids...)))
	assert.Contains(t, log.String(), cacheCorruptObjectsOverText)
	for _, oid := range oids {
		assert.FileExists(t, filepath.Join(objects, oid[:2], oid[2:]))
	}
	removed := git.removeCorruptLooseObjects(t.Context(), nameCorruptObjects(oids[:cacheCorruptObjectMaximumCount]...))
	assert.Len(t, removed, cacheCorruptObjectMaximumCount)
}

// randomObjectID is an object id of the given byte length that names no
// object.
func randomObjectID(t *testing.T, size int) string {
	t.Helper()
	raw := make([]byte, size)
	_, err := rand.Read(raw)
	require.NoError(t, err)
	return hex.EncodeToString(raw)
}

// TestCacheRemovalKeepsWhatItShouldNotTouch: an id of the other hash
// length, a file behind a linked fan-out folder, and any file once the
// context has ended are kept.
func TestCacheRemovalKeepsWhatItShouldNotTouch(t *testing.T) {
	f := newFetchFixture(t)
	objects := filepath.Join(f.checkout, ".git", "objects")
	git, log := newFetchingGitx(f.checkout)
	git.MarkDispensableCache()
	defer git.CloseObjectReader()

	long := randomObjectID(t, 32)
	writeLooseFile(t, objects, long, []byte("not an object"))
	assert.Empty(t, git.removeCorruptLooseObjects(t.Context(), nameCorruptObjects(long)))
	assert.FileExists(t, filepath.Join(objects, long[:2], long[2:]))

	linked := randomObjectID(t, 20)
	elsewhere := filepath.Join(t.TempDir(), "fan-out")
	require.NoError(t, os.MkdirAll(elsewhere, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(elsewhere, linked[2:]), []byte("not an object"), 0o444))
	require.NoError(t, os.Symlink(elsewhere, filepath.Join(objects, linked[:2])))
	assert.Empty(t, git.removeCorruptLooseObjects(t.Context(), nameCorruptObjects(linked)))
	assert.FileExists(t, filepath.Join(elsewhere, linked[2:]))
	assert.Contains(t, log.String(), cacheCorruptObjectFolderText)

	// A file name that is a link is judged as a link, never as its target.
	pointed := randomObjectID(t, 20)
	target := filepath.Join(t.TempDir(), "cut")
	require.NoError(t, os.WriteFile(target, []byte("not an object"), 0o444))
	require.NoError(t, os.MkdirAll(filepath.Join(objects, pointed[:2]), 0o755))
	require.NoError(t, os.Symlink(target, filepath.Join(objects, pointed[:2], pointed[2:])))
	assert.Empty(t, git.removeCorruptLooseObjects(t.Context(), nameCorruptObjects(pointed)))
	assert.FileExists(t, target)
	assert.Contains(t, log.String(), cacheCorruptObjectNoFileText)

	ended := randomObjectID(t, 20)
	writeLooseFile(t, objects, ended, []byte("not an object"))
	store, isOwn := git.describeCacheStore(t.Context())
	require.True(t, isOwn)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	assert.Empty(t, git.removeNamedLooseFiles(cancelled, store, []string{ended}))
	assert.FileExists(t, filepath.Join(objects, ended[:2], ended[2:]))
	assert.Len(t, git.removeNamedLooseFiles(t.Context(), store, []string{ended}), 1)
}

// TestCacheRemovesOnlyTheFileItJudged: a file judged through one handle is
// removed only while its name still names that file, so a whole object
// renamed over it meanwhile stays.
func TestCacheRemovesOnlyTheFileItJudged(t *testing.T) {
	folder := t.TempDir()
	judged := filepath.Join(folder, "judged")
	path := filepath.Join(folder, "object")
	require.NoError(t, os.WriteFile(judged, []byte("cut"), 0o444))
	require.NoError(t, os.WriteFile(path, []byte("whole"), 0o444))
	info, err := os.Lstat(judged)
	require.NoError(t, err)

	assert.ErrorContains(t, removeJudgedFile(path, info), cacheCorruptObjectMovedText)
	assert.FileExists(t, path)
	_, err = judgeLooseFile(path, info, randomObjectID(t, 20), transportObjectFormatSHA1)
	assert.ErrorContains(t, err, cacheCorruptObjectMovedText)
	assert.NoError(t, removeJudgedFile(judged, info))
	assert.NoFileExists(t, judged)
}

// TestCacheKeepsAStoreOutsideItsFolder: a store named by
// GIT_OBJECT_DIRECTORY outside the cache's folder is not the cache's own:
// neither the fetch run again nor the in-place write touches a cut file
// there, and the fetch fails as git's does.
func TestCacheKeepsAStoreOutsideItsFolder(t *testing.T) {
	for _, strategy := range []struct {
		name    string
		address func(bare string) string
	}{
		{name: "a mailbox named by a URL", address: remoteStrategies[0].address},
		{name: "in place", address: remoteStrategies[1].address},
	} {
		t.Run(strategy.name, func(t *testing.T) {
			f := newFetchFixture(t)
			outside := filepath.Join(t.TempDir(), "objects")
			for _, folder := range []string{"info", "pack"} {
				require.NoError(t, os.MkdirAll(filepath.Join(outside, folder), 0o755))
			}
			tree := revParse(t, f.root, f.third+"^{tree}")
			truncateLooseObject(t, f, outside, tree)
			t.Setenv("GIT_OBJECT_DIRECTORY", outside)
			path := filepath.Join(outside, tree[:2], tree[2:])
			cut, err := os.ReadFile(path)
			require.NoError(t, err)
			git, log := newFetchingGitx(f.checkout)
			git.MarkDispensableCache()
			defer git.CloseObjectReader()
			defer git.CloseLocalRemotes()

			require.Error(t, git.FetchRefs(t.Context(), strategy.address(f.bare), []string{"dispat-a"}))
			kept, err := os.ReadFile(path)
			require.NoError(t, err)
			assert.Equal(t, cut, kept, "the cut file stays")
			assert.NotContains(t, log.String(), cacheCorruptObjectRemovedText)
			assert.NotContains(t, log.String(), looseObjectUnheldFileText)
		})
	}
}

// TestCacheNamedByARelativeFolderRepairs: a cache named by a folder relative
// to the working directory, as a relative --state-dir names it, is still its
// own store: the fetch run again and the in-place write both repair it.
func TestCacheNamedByARelativeFolderRepairs(t *testing.T) {
	for _, strategy := range []struct {
		name    string
		address func(bare string) string
		said    string
	}{
		{name: "a mailbox named by a URL", address: remoteStrategies[0].address, said: cacheCorruptObjectRemovedText},
		{name: "in place", address: remoteStrategies[1].address, said: looseObjectUnheldFileText},
	} {
		t.Run(strategy.name, func(t *testing.T) {
			f := newFetchFixture(t)
			objects := filepath.Join(f.checkout, ".git", "objects")
			truncateLooseObject(t, f, objects, revParse(t, f.root, f.third+"^{tree}"))
			t.Chdir(filepath.Dir(f.checkout))
			git, log := newFetchingGitx(filepath.Base(f.checkout))
			git.MarkDispensableCache()
			defer git.CloseObjectReader()
			defer git.CloseLocalRemotes()

			require.NoError(t, git.FetchRefs(t.Context(), strategy.address(f.bare), []string{"dispat-a"}), log.String())
			assert.Contains(t, log.String(), strategy.said)
			requireReadableGraph(t, f.checkout, f.third)
		})
	}
}

// TestCheckPathInsideSaysWhy: a path is inside a folder named relative to
// the working directory, and a path outside is refused with both names.
func TestCheckPathInsideSaysWhy(t *testing.T) {
	folder := t.TempDir()
	inside := filepath.Join(folder, "objects")
	require.NoError(t, os.MkdirAll(inside, 0o755))
	t.Chdir(filepath.Dir(folder))
	assert.NoError(t, checkPathInside(inside, filepath.Base(folder)))
	assert.NoError(t, checkPathInside(folder, folder))
	err := checkPathInside(filepath.Dir(folder), folder)
	assert.ErrorContains(t, err, "is not inside")
}

// TestReadLooseFileJudgesEveryDamage: of the files a commit, a tree and a
// blob can be left as, only the whole file reads as its object; a cut, empty
// or zero-filled file, and one with bytes after its stream, do not; a file
// whose header states more than its bytes can inflate to is not read on;
// and a read error of the file is told from a malformed stream.
func TestReadLooseFileJudgesEveryDamage(t *testing.T) {
	f := newFetchFixture(t)
	objects := filepath.Join(f.root, ".git", "objects")
	for _, kind := range cacheObjectKinds {
		oid := kind.find(t, f)
		whole, err := os.ReadFile(filepath.Join(objects, oid[:2], oid[2:]))
		require.NoError(t, err)
		object, err := readLooseFile(bytes.NewReader(whole), transportObjectFormatSHA1, int64(len(whole)))
		require.NoError(t, err, kind.name)
		assert.Equal(t, oid, object.oid, kind.name)
		for name, damaged := range map[string][]byte{
			"empty":       nil,
			"truncated":   whole[:len(whole)/2],
			"zero filled": make([]byte, len(whole)),
			"trailing":    append(append([]byte{}, whole...), 0),
		} {
			object, err := readLooseFile(bytes.NewReader(damaged), transportObjectFormatSHA1, int64(len(damaged)))
			assert.Error(t, err, "%s, %s: %v", kind.name, name, object)
			var unreadable *looseFileReadError
			assert.False(t, errors.As(err, &unreadable), "%s, %s", kind.name, name)
		}
		_, err = readLooseFile(&failingReader{content: whole[:len(whole)/2]}, transportObjectFormatSHA1, 0)
		var unreadable *looseFileReadError
		assert.True(t, errors.As(err, &unreadable), "%s: %v", kind.name, err)
		// A read that fails after the whole stream does not end the file.
		_, err = readLooseFile(&failingReader{content: whole}, transportObjectFormatSHA1, 0)
		assert.True(t, errors.As(err, &unreadable), "%s, read error after the stream: %v", kind.name, err)
	}
	var stated bytes.Buffer
	compressor := zlib.NewWriter(&stated)
	_, err := compressor.Write([]byte("blob 1000000000\x00"))
	require.NoError(t, err)
	require.NoError(t, compressor.Close())
	_, err = readLooseFile(bytes.NewReader(stated.Bytes()), transportObjectFormatSHA1, int64(stated.Len()))
	assert.ErrorContains(t, err, looseFileTooSmallErrorText)
}

// failingReader yields its content and then a read error that is not EOF.
type failingReader struct {
	content []byte
}

func (r *failingReader) Read(p []byte) (int, error) {
	if len(r.content) == 0 {
		return 0, errors.New("input/output error")
	}
	count := copy(p, r.content)
	r.content = r.content[count:]
	return count, nil
}

// TestCacheKeepsAFileItCouldNotRead: a loose file that could not be read to
// its end says nothing about what it holds, and is kept.
func TestCacheKeepsAFileItCouldNotRead(t *testing.T) {
	// A folder opens, and every read of it fails.
	folder := t.TempDir()
	info, err := os.Lstat(folder)
	require.NoError(t, err)
	_, err = judgeLooseFile(folder, info, randomObjectID(t, 20), transportObjectFormatSHA1)
	var unread *looseFileReadError
	assert.True(t, errors.As(err, &unread), "a read error keeps the file: %v", err)
	reader := &looseFileSource{reader: &failingReader{}}
	_, readErr := io.ReadAll(reader)
	require.Error(t, readErr)
	var unreadable *looseFileReadError
	assert.True(t, errors.As(reader.fail(errors.New("malformed")), &unreadable))
}

// TestCacheFetchConfigurationFollowsTheNodes: the cache's fetch setting is
// added after the ones the node's environment states, and alone for a
// foreign repository.
func TestCacheFetchConfigurationFollowsTheNodes(t *testing.T) {
	t.Setenv(cacheConfigurationCountName, "2")
	git := &LocalGitx{}
	assert.Equal(t, []string{"GIT_CONFIG_KEY_2=" + cacheFetchConfigurationKey,
		"GIT_CONFIG_VALUE_2=" + cacheFetchConfigurationValue, "GIT_CONFIG_COUNT=3"}, git.formatCacheFetchEnvironment())
	git.isForeignRepository = true
	assert.Equal(t, "GIT_CONFIG_COUNT=1", git.formatCacheFetchEnvironment()[2])
}

// TestIsRefetchVersion: --refetch is used from git 2.36 on.
func TestIsRefetchVersion(t *testing.T) {
	for version, want := range map[string]bool{
		"git version 2.35.9":             false,
		"git version 2.36.0":             true,
		"git version 2.47.3":             true,
		"git version 3.0.0":              true,
		"git version 1.99.0":             false,
		"":                               false,
		"git version 2.39.5 (Apple Git)": true,
	} {
		assert.Equal(t, want, isRefetchVersion(version), version)
	}
}

// TestUnheldWriteSaysNothingWhenTheRenameFailed: the warning that a cache's
// file was written again comes only after the rename succeeded.
func TestUnheldWriteSaysNothingWhenTheRenameFailed(t *testing.T) {
	var log bytes.Buffer
	objects := filepath.Join(t.TempDir(), "objects")
	writer := looseObjectWriter{store: looseObjectStore{directory: objects, format: transportObjectFormatSHA1},
		log: zerolog.New(&log), isDispensable: true}
	object := transportObject{oid: randomObjectID(t, 20)}
	err := writer.publishPrepared(object, filepath.Join(objects, "gone"), errors.New("unexpected EOF"))
	require.Error(t, err)
	assert.NotContains(t, log.String(), looseObjectUnheldFileText)
}

// TestCacheFetchWithNothingToRepairWritesAsAnyRepository: a fetch git
// writes into a node's cache with nothing to repair runs git as it runs for
// any other repository: the same git fetch, once, without --refetch, and
// git unpacks the small fetch into loose files and keeps no pack, as the
// unmarked repository beside it does.
func TestCacheFetchWithNothingToRepairWritesAsAnyRepository(t *testing.T) {
	for _, strategy := range cacheFetchStrategies {
		if !strategy.isWrittenByGit {
			continue
		}
		t.Run(strategy.name, func(t *testing.T) {
			f := newFetchFixture(t)
			other := filepath.Join(t.TempDir(), "other")
			runGit(t, t.TempDir(), "init", "-q", other)
			for _, checkout := range []string{f.checkout, other} {
				if strategy.setting != nil {
					runGit(t, checkout, "config", strategy.setting[0], strategy.setting[1])
				}
			}
			marked, markedLog := newFetchingGitx(f.checkout)
			marked.MarkDispensableCache()
			defer marked.CloseObjectReader()
			defer marked.CloseLocalRemotes()
			unmarked, unmarkedLog := newFetchingGitx(other)
			defer unmarked.CloseObjectReader()
			defer unmarked.CloseLocalRemotes()

			for _, branch := range []string{"dispat-b", "dispat-a"} {
				require.NoError(t, marked.FetchRefs(t.Context(), strategy.address(f.bare), []string{branch}))
				require.NoError(t, unmarked.FetchRefs(t.Context(), strategy.address(f.bare), []string{branch}))
			}
			assert.Equal(t, 2, markedLog.countVerb("fetch"), markedLog.String())
			assert.Equal(t, unmarkedLog.countVerb("fetch"), markedLog.countVerb("fetch"))
			assert.NotContains(t, markedLog.String(), cacheRefetchFlag)
			for _, checkout := range []string{f.checkout, other} {
				objects := filepath.Join(checkout, ".git", "objects")
				packs, err := filepath.Glob(filepath.Join(objects, "pack", "*.pack"))
				require.NoError(t, err)
				assert.Empty(t, packs, "git unpacks a small fetch")
			}
			assert.Equal(t, countLooseFiles(t, filepath.Join(other, ".git", "objects")),
				countLooseFiles(t, filepath.Join(f.checkout, ".git", "objects")))
			requireReadableGraph(t, f.checkout, f.third)
		})
	}
}

// countLooseFiles is how many loose object files a store holds.
func countLooseFiles(t *testing.T, objects string) int {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(objects, "??", "*"))
	require.NoError(t, err)
	return len(files)
}

// cachePackedFetchFileCount is files enough for a fetch git keeps as a pack:
// git's default unpack limit is 100 objects.
const cachePackedFetchFileCount = 120

// TestCacheFetchRepairsAHeldBlobInAPackGitKeeps: a fetch git writes that
// brings as many objects as git keeps as a pack reads every object of it the
// cache holds, a blob too. A damaged loose blob the fetch brings is then
// named, removed and fetched whole in one FetchRefs.
func TestCacheFetchRepairsAHeldBlobInAPackGitKeeps(t *testing.T) {
	for _, strategy := range cacheFetchStrategies {
		if !strategy.isWrittenByGit {
			continue
		}
		t.Run(strategy.name, func(t *testing.T) {
			f := newFetchFixture(t)
			folder := filepath.Join(f.root, "many")
			require.NoError(t, os.MkdirAll(folder, 0o755))
			for index := range cachePackedFetchFileCount {
				name := filepath.Join(folder, fmt.Sprintf("file-%03d.txt", index))
				require.NoError(t, os.WriteFile(name, []byte(fmt.Sprintf("many %d\n", index)), 0o644))
			}
			runGit(t, f.root, "add", ".")
			runGit(t, f.root, "commit", "-q", "-m", "many")
			tip := revParse(t, f.root, "HEAD")
			f.seed(t, map[string]string{"refs/heads/dispat-a": tip})
			objects := filepath.Join(f.checkout, ".git", "objects")
			blob := revParse(t, f.root, tip+":payload/nested/file.txt")
			truncateLooseObject(t, f, objects, blob)
			if strategy.setting != nil {
				runGit(t, f.checkout, "config", strategy.setting[0], strategy.setting[1])
			}
			git, log := newFetchingGitx(f.checkout)
			git.MarkDispensableCache()
			defer git.CloseObjectReader()
			defer git.CloseLocalRemotes()

			require.NoError(t, git.FetchRefs(t.Context(), strategy.address(f.bare), []string{"dispat-a"}), log.String())
			assert.Equal(t, 1, strings.Count(log.String(), cacheCorruptObjectRemovedText), log.String())
			requireReadableGraph(t, f.checkout, tip)
		})
	}
}

// TestUnheldFilesReplacedBeforeTheHandOverAreFlushed: a synced write that a
// node's cache leaves to git replaces the unheld files it found first, and
// flushes each replacement to disk before its name, as the write would.
func TestUnheldFilesReplacedBeforeTheHandOverAreFlushed(t *testing.T) {
	objects := filepath.Join(t.TempDir(), "objects")
	unheld := transportObject{kind: transportBlobKind, content: []byte("unheld\n")}
	unheld.oid = formatObjectID(transportObjectFormatSHA1, unheld.kind, unheld.content)
	declined := transportObject{kind: transportBlobKind, content: []byte("declined\n")}
	declined.oid = formatObjectID(transportObjectFormatSHA1, declined.kind, declined.content)
	writeLooseFile(t, objects, unheld.oid, nil)
	// A folder under the second name leaves the write to git.
	require.NoError(t, os.MkdirAll(filepath.Join(objects, declined.oid[:2], declined.oid[2:]), 0o755))
	var flushed []string
	writer := looseObjectWriter{store: looseObjectStore{directory: objects, format: transportObjectFormatSHA1},
		log: zerolog.Nop(), isDispensable: true, flush: func(file *os.File) error {
			flushed = append(flushed, file.Name())
			return nil
		}}

	err := writer.writeObjects(t.Context(), transportObjectWrite{kind: transportBlobKind,
		format: transportObjectFormatSHA1, objects: []transportObject{unheld, declined}, isSynced: true})
	require.ErrorIs(t, err, errObjectWriteLeftToGit)
	written, err := os.ReadFile(filepath.Join(objects, unheld.oid[:2], unheld.oid[2:]))
	require.NoError(t, err)
	object, err := readLooseFile(bytes.NewReader(written), transportObjectFormatSHA1, int64(len(written)))
	require.NoError(t, err, "the unheld file is replaced")
	assert.Equal(t, unheld.oid, object.oid)
	folder := filepath.Join(objects, unheld.oid[:2])
	var temporaries int
	for _, name := range flushed {
		if filepath.Dir(name) == folder && strings.HasPrefix(filepath.Base(name), looseObjectTemporaryPrefix) {
			temporaries++
		}
	}
	assert.Equal(t, 1, temporaries, "the replacement is flushed before its name: %v", flushed)
	assert.Contains(t, flushed, folder, "then its folder")
}

// requireObjectReadable fails when git cannot read an object's content.
func requireObjectReadable(t *testing.T, dir, oid string) {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "cat-file", "-p", oid).CombinedOutput()
	require.NoError(t, err, "git cannot read %s:\n%s", oid, out)
}

// TestHeldObjectsStopAtTheFirstDeclineOutsideACache: a store that is not a
// node's cache replaces no file, so the look at a write's loose files ends
// at the first one that leaves the write to git, and a later whole file is
// not renewed; a cache reads on, so it can replace what it finds.
func TestHeldObjectsStopAtTheFirstDeclineOutsideACache(t *testing.T) {
	for _, isDispensable := range []bool{false, true} {
		t.Run(fmt.Sprintf("node cache %v", isDispensable), func(t *testing.T) {
			objects := filepath.Join(t.TempDir(), "objects")
			declined := transportObject{kind: transportBlobKind, content: []byte("declined\n")}
			declined.oid = formatObjectID(transportObjectFormatSHA1, declined.kind, declined.content)
			held := transportObject{kind: transportBlobKind, content: []byte("held\n")}
			held.oid = formatObjectID(transportObjectFormatSHA1, held.kind, held.content)
			// A folder under the first name declines in every store.
			require.NoError(t, os.MkdirAll(filepath.Join(objects, declined.oid[:2], declined.oid[2:]), 0o755))
			var whole bytes.Buffer
			compressor := zlib.NewWriter(&whole)
			_, err := compressor.Write([]byte("blob 5\x00held\n"))
			require.NoError(t, err)
			require.NoError(t, compressor.Close())
			writeLooseFile(t, objects, held.oid, whole.Bytes())
			heldPath := filepath.Join(objects, held.oid[:2], held.oid[2:])
			old := time.Now().Add(-30 * 24 * time.Hour)
			require.NoError(t, os.Chtimes(heldPath, old, old))
			writer := looseObjectWriter{store: looseObjectStore{directory: objects, format: transportObjectFormatSHA1},
				log: zerolog.Nop(), isDispensable: isDispensable}

			_, err = writer.findHeldObjects(t.Context(), transportObjectWrite{kind: transportBlobKind,
				format: transportObjectFormatSHA1, objects: []transportObject{declined, held}})
			require.ErrorIs(t, err, errObjectWriteLeftToGit)
			info, err := os.Stat(heldPath)
			require.NoError(t, err)
			assert.Equal(t, isDispensable, info.ModTime().After(old.Add(time.Hour)), "renewed only in a cache")
		})
	}
}
