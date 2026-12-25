// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"crypto/sha1"
	"fmt"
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

// closureMemoCollection is what removes objects from a store between two
// copies through the same handle, once the branches that named the first
// copies are gone.
type closureMemoCollection struct {
	name string
	// isPackedFirst has git pack the first copy while its branch names it,
	// so that copy's objects live in a pack git wrote.
	isPackedFirst bool
	// isBaseKept keeps a ref below the copies, so that the dropping
	// collection leaves a pack where it found one, under another name or the
	// same.
	isBaseKept bool
	collect    func(t *testing.T, store closureMemoStore)
}

// closureMemoStore is the store a collection runs in, with what dispat runs
// there itself through the handle that copies into it.
type closureMemoStore struct {
	dir string
	// maintain runs the automatic maintenance dispat runs after a write or a
	// fetch.
	maintain func()
	// compact collects the garbage as an idle node compacts its cache.
	compact func() error
}

// runGitStep is a collection that runs one git command in the store.
func runGitStep(args ...string) func(t *testing.T, store closureMemoStore) {
	return func(t *testing.T, store closureMemoStore) {
		t.Helper()
		runGit(t, store.dir, args...)
	}
}

// closureMemoCollections are the collections an operator, dispat's own
// maintenance and dispat's idle compaction run. A store whose objects
// already live in packs, as a mailbox has after any collection or a push of
// a hundred objects or more, is the case that matters for each.
var closureMemoCollections = []closureMemoCollection{
	{name: "git repack -ad, loose copies", collect: runGitStep("repack", "-adq")},
	{name: "git repack -ad, packed copy", isPackedFirst: true, collect: runGitStep("repack", "-adq")},
	{name: "git repack -Ad", isPackedFirst: true, collect: runGitStep("repack", "-Adq")},
	{name: "git repack -d", isPackedFirst: true, collect: runGitStep("repack", "-dq")},
	{name: "git gc", isPackedFirst: true, collect: runGitStep("gc", "-q")},
	{name: "git gc --prune=now", isPackedFirst: true, collect: runGitStep("gc", "-q", "--prune=now")},
	{name: "git repack -ad, packed copy, base kept", isPackedFirst: true, isBaseKept: true, collect: runGitStep("repack", "-adq")},
	{name: "git gc --prune=now, base kept", isPackedFirst: true, isBaseKept: true, collect: runGitStep("gc", "-q", "--prune=now")},
	{name: "a collection killed after removing the indexes", isPackedFirst: true, collect: removePackIndexes},
	{name: "git prune --expire=now", isPackedFirst: true, collect: runGitStep("prune", "--expire=now")},
	{name: "automatic maintenance, many loose objects", isPackedFirst: true, collect: runOwedMaintenanceOfLooseObjects},
	{name: "automatic maintenance, many packs", isPackedFirst: true, collect: runOwedMaintenanceOfPacks},
	{name: "idle compaction", isPackedFirst: true, collect: func(t *testing.T, store closureMemoStore) {
		t.Helper()
		require.NoError(t, store.compact())
	}},
}

// removePackIndexes removes the index of every pack and leaves its data file,
// as a collection killed between the two leaves a dropped pack: git removes
// a pack's index first and reads no pack without one.
func removePackIndexes(t *testing.T, store closureMemoStore) {
	t.Helper()
	indexes, err := filepath.Glob(filepath.Join(store.dir, "objects", "pack", "*.idx"))
	require.NoError(t, err)
	require.NotEmpty(t, indexes)
	for _, index := range indexes {
		require.NoError(t, os.Remove(index))
	}
}

// runOwedMaintenanceOfLooseObjects runs the maintenance a run owes after it
// closed its branches, in a store git judges to hold too many loose objects:
// git gc --auto then packs the reachable ones incrementally, here one a tag
// names, and prunes what expired.
func runOwedMaintenanceOfLooseObjects(t *testing.T, store closureMemoStore) {
	t.Helper()
	runGit(t, store.dir, "config", "gc.auto", "1")
	writeLooseBlobsInSampledFolder(t, store.dir, 2)
	kept := strings.TrimSpace(runGitInput(t, store.dir, "a reachable loose object\n", "hash-object", "-w", "--stdin"))
	runGit(t, store.dir, "update-ref", "refs/tags/kept", kept)
	runMaintenanceOnce(t, store)
}

// runOwedMaintenanceOfPacks is runOwedMaintenanceOfLooseObjects in a store
// git judges to hold too many packs: git gc --auto then repacks everything,
// keeping what is unreachable in a cruft pack.
func runOwedMaintenanceOfPacks(t *testing.T, store closureMemoStore) {
	t.Helper()
	runGit(t, store.dir, "config", "gc.autoPackLimit", "1")
	addPack(t, store.dir, "an extra pack\n")
	runMaintenanceOnce(t, store)
}

// runMaintenanceOnce runs dispat's automatic maintenance in store, as the
// first one of its pace interval, and fails when git ran nothing.
func runMaintenanceOnce(t *testing.T, store closureMemoStore) {
	t.Helper()
	// A push the transport makes later runs git gc --auto in the store too,
	// which must not outlive the test in the background.
	runGit(t, store.dir, "config", "gc.autoDetach", "false")
	packs := listStorePacks(t, store.dir)
	abs, err := filepath.Abs(store.dir)
	require.NoError(t, err)
	automaticMaintenance.mu.Lock()
	delete(automaticMaintenance.last, abs)
	automaticMaintenance.mu.Unlock()
	store.maintain()
	require.NotEqual(t, packs, listStorePacks(t, store.dir), "the automatic maintenance did not run")
}

// addPack adds a pack of one new unreachable blob to a bare store, as a
// push of many objects adds one.
func addPack(t *testing.T, store, content string) {
	t.Helper()
	blob := strings.TrimSpace(runGitInput(t, store, content, "hash-object", "-w", "--stdin"))
	runGitInput(t, store, blob+"\n", "pack-objects", "-q", filepath.Join("objects", "pack", "pack"))
}

// writeLooseBlobsInSampledFolder writes count unreachable loose blobs whose
// names start with 17, the folder git gc --auto counts.
func writeLooseBlobsInSampledFolder(t *testing.T, store string, count int) {
	t.Helper()
	var contents []string
	for i := 0; len(contents) < count; i++ {
		content := fmt.Sprintf("sampled %d\n", i)
		if fmt.Sprintf("%x", sha1.Sum(fmt.Appendf(nil, "blob %d\x00%s", len(content), content)))[:2] == "17" {
			contents = append(contents, content)
		}
	}
	for _, content := range contents {
		runGitInput(t, store, content, "hash-object", "-w", "--stdin")
	}
}

func listStorePacks(t *testing.T, store string) []string {
	t.Helper()
	objects := filepath.Join(store, "objects")
	if _, err := os.Stat(filepath.Join(store, ".git")); err == nil {
		objects = filepath.Join(store, ".git", "objects")
	}
	packs, err := filepath.Glob(filepath.Join(objects, "pack", "*.pack"))
	require.NoError(t, err)
	return packs
}

// commitMemoFile commits one new file in the checkout and answers the commit.
func commitMemoFile(t *testing.T, root, name string) string {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(root, name), []byte(name+"\n"), 0o644))
	runGit(t, root, "add", ".")
	runGit(t, root, "commit", "-q", "-m", name)
	return revParse(t, root, "HEAD")
}

// requireWholeOrRefused fails when a write or fetch was applied while the ref
// it set names a commit whose history the store does not hold.
func requireWholeOrRefused(t *testing.T, store, ref string, err error) {
	t.Helper()
	if err != nil {
		return
	}
	out, listErr := exec.Command("git", "-C", store, "rev-list", "--objects", "--quiet", ref).CombinedOutput()
	require.NoError(t, listErr, "the operation was applied and %s names objects the store does not hold: %s", ref, out)
	out, fsckErr := exec.Command("git", "-C", store, "fsck", "--connectivity-only").CombinedOutput()
	require.NoError(t, fsckErr, "%s", out)
}

// TestLocalRemoteWriteAfterACollectionLeavesWholeHistory: a commit this
// handle copied whole, whose branch was deleted, and below which a
// collection removed objects, is no reason to leave a grandchild's history
// out. Every collection an operator or dispat runs between two copies ends
// with the grandchild's branch naming a whole history.
func TestLocalRemoteWriteAfterACollectionLeavesWholeHistory(t *testing.T) {
	for _, c := range closureMemoCollections {
		t.Run(c.name, func(t *testing.T) {
			f := newWriteFixture(t)
			f.seed(t, map[string]string{"refs/heads/base": f.third})
			git, log := newLoggedGitx(f.root)
			defer git.CloseLocalRemotes()
			local := localRemoteOf(t, git, f.bare)

			require.NoError(t, git.PushCreate(t.Context(), f.bare, commitMemoFile(t, f.root, "first.txt"), "dispat-a"))
			if c.isPackedFirst {
				runGit(t, f.bare, "repack", "-adq")
			}
			require.NoError(t, git.PushCreate(t.Context(), f.bare, commitMemoFile(t, f.root, "second.txt"), "dispat-b"))
			runGit(t, f.bare, "update-ref", "-d", "refs/heads/dispat-a")
			runGit(t, f.bare, "update-ref", "-d", "refs/heads/dispat-b")
			if !c.isBaseKept {
				runGit(t, f.bare, "update-ref", "-d", "refs/heads/base")
			}
			c.collect(t, closureMemoStore{dir: f.bare, maintain: func() { local.runOwedMaintenance(t.Context()) },
				compact: func() error { return local.repository.CollectGarbage(t.Context()) }})

			log.Reset()
			err := git.PushCreate(t.Context(), f.bare, commitMemoFile(t, f.root, "third.txt"), "dispat-c")
			requireWholeOrRefused(t, f.bare, "refs/heads/dispat-c", err)
		})
	}
}

// TestLocalRemoteFetchAfterACollectionLeavesWholeHistory is
// TestLocalRemoteWriteAfterACollectionLeavesWholeHistory for the commits a
// fetch copied into a checkout whose transport refs were deleted since.
func TestLocalRemoteFetchAfterACollectionLeavesWholeHistory(t *testing.T) {
	for _, c := range closureMemoCollections {
		t.Run(c.name, func(t *testing.T) {
			f := newFetchFixture(t)
			// A node's cache is bare, and only a bare store is compacted.
			checkout := filepath.Join(t.TempDir(), "cache.git")
			runGit(t, f.root, "init", "-q", "--bare", checkout)
			git, log := newFetchingGitx(checkout)
			defer git.CloseObjectReader()
			defer git.CloseLocalRemotes()
			fetch := func(branch, tip string) error {
				t.Helper()
				runGit(t, f.root, "push", "-q", "-f", f.bare, tip+":refs/heads/"+branch)
				return git.FetchRefs(t.Context(), f.bare, []string{branch})
			}

			if c.isBaseKept {
				require.NoError(t, fetch("dispat-keep", f.third))
			}
			require.NoError(t, fetch("dispat-c", commitMemoFile(t, f.root, "first.txt")))
			if c.isPackedFirst {
				runGit(t, checkout, "repack", "-adq")
			}
			require.NoError(t, fetch("dispat-d", commitMemoFile(t, f.root, "second.txt")))
			log.requireNoTransport(t)
			require.NoError(t, git.DeleteLocalTransportRefs(t.Context(), []string{"dispat-c", "dispat-d"}))
			local := localRemoteOf(t, git, f.bare)
			c.collect(t, closureMemoStore{dir: checkout, maintain: func() { local.runFetchMaintenance(t.Context()) },
				compact: func() error { return git.CollectGarbage(t.Context()) }})

			err := fetch("dispat-e", commitMemoFile(t, f.root, "third.txt"))
			requireWholeOrRefused(t, checkout, TransportRefPrefix+"dispat-e", err)
		})
	}
}

// commitMessage commits one message shaped as dispat's are, a tree of one
// blob on a parent, sharing no tree entry with it, and answers the commit.
func commitMessage(t *testing.T, root, parent, text string) string {
	t.Helper()
	blob := strings.TrimSpace(runGitInput(t, root, text+"\n", "hash-object", "-w", "--stdin"))
	tree := strings.TrimSpace(runGitInput(t, root, "100644 blob "+blob+"\tmessage.json\n", "mktree"))
	args := []string{"-c", "user.name=memo", "-c", "user.email=memo@example.invalid", "commit-tree", tree, "-m", text}
	if parent != "" {
		args = append(args, "-p", parent)
	}
	return strings.TrimSpace(runGitInput(t, root, "", args...))
}

// messageChain is a mailbox holding base, and a chain of messages on it the
// handle writes and fetches.
type messageChain struct {
	f                   *writeFixture
	git                 *LocalGitx
	log                 *localRemoteLog
	base, first, second string
	unrelated           string
}

func newMessageChain(t *testing.T) *messageChain {
	t.Helper()
	f := newWriteFixture(t)
	c := &messageChain{f: f}
	c.base = commitMessage(t, f.root, "", "base")
	c.first = commitMessage(t, f.root, c.base, "first")
	c.second = commitMessage(t, f.root, c.first, "second")
	c.unrelated = commitMessage(t, f.root, "", "unrelated")
	runGit(t, f.root, "push", "-q", f.bare, c.base+":refs/heads/base")
	c.git, c.log = newFetchingGitx(f.root)
	t.Cleanup(c.git.CloseObjectReader)
	t.Cleanup(c.git.CloseLocalRemotes)
	return c
}

func (c *messageChain) drop(t *testing.T, branches ...string) {
	t.Helper()
	for _, branch := range branches {
		runGit(t, c.f.bare, "update-ref", "-d", "refs/heads/"+branch)
	}
}

// requireHole fails unless an operation was applied while its ref names
// objects the store does not hold.
func requireHole(t *testing.T, store, ref string, err error) {
	t.Helper()
	require.NoError(t, err)
	out, listErr := exec.Command("git", "-C", store, "rev-list", "--objects", "--quiet", ref).CombinedOutput()
	require.Error(t, listErr, "%s names a whole history: the known limit no longer holds, update its docs: %s", ref, out)
}

// TestLocalRemoteWriteDoesNotTakeTheReadersWordForARememberedCommit: a
// remembered commit that a collection packed, that the same handle fetched
// back through the mailbox's reader, and whose pack a later collection
// dropped, is not where the next write stops, though the reader still
// answers for it from the deleted pack. The store has no pack at either
// write, and the pack folder's time is set back as a coarse file system
// would keep it, so that the memo still answers for the commit.
func TestLocalRemoteWriteDoesNotTakeTheReadersWordForARememberedCommit(t *testing.T) {
	c := newMessageChain(t)
	require.NoError(t, c.git.PushCreate(t.Context(), c.f.bare, c.first, "dispat-a"))
	before := packFolderTime(t, c.f.bare)
	runGit(t, c.f.bare, "repack", "-dq")
	require.NoFileExists(t, filepath.Join(c.f.bare, "objects", c.first[:2], c.first[2:]))
	require.NoError(t, c.git.FetchRefs(t.Context(), c.f.bare, []string{"dispat-a"}))
	c.log.requireNoTransport(t)
	c.drop(t, "dispat-a", "base")
	runGit(t, c.f.bare, "repack", "-adq")
	require.Empty(t, listStorePacks(t, c.f.bare))
	require.NoError(t, os.Chtimes(filepath.Join(c.f.bare, "objects", "pack"), before, before))

	err := c.git.PushCreate(t.Context(), c.f.bare, c.second, "dispat-c")
	requireWholeOrRefused(t, c.f.bare, "refs/heads/dispat-c", err)
}

// TestLocalRemoteWriteSeesAPackThatCameAndWentWhenThePacksDiffer: a pack a
// collection made and a later one dropped between two copies is seen when
// the packs differ before and after, here because a ref kept history the
// collections packed.
func TestLocalRemoteWriteSeesAPackThatCameAndWentWhenThePacksDiffer(t *testing.T) {
	c := newMessageChain(t)
	runGit(t, c.f.root, "push", "-q", c.f.bare, c.unrelated+":refs/heads/kept")
	require.NoError(t, c.git.PushCreate(t.Context(), c.f.bare, c.first, "dispat-a"))
	c.drop(t, "dispat-a")
	runGit(t, c.f.bare, "repack", "-dq")
	c.drop(t, "base")
	runGit(t, c.f.bare, "repack", "-adq")

	c.log.Reset()
	err := c.git.PushCreate(t.Context(), c.f.bare, c.second, "dispat-c")
	requireWholeOrRefused(t, c.f.bare, "refs/heads/dispat-c", err)
	assert.Contains(t, c.log.String(), localClosureMemoForgottenMessage)
}

// packFolderTime is the modification time of a store's pack folder.
func packFolderTime(t *testing.T, store string) time.Time {
	t.Helper()
	info, err := os.Stat(filepath.Join(store, "objects", "pack"))
	require.NoError(t, err)
	return info.ModTime()
}

// requireHoleUnlessThePackFolderMoved is requireHole while the pack folder's
// time reads as it did before the collections, and requireWholeOrRefused,
// with the memo emptied, once it moved.
func requireHoleUnlessThePackFolderMoved(t *testing.T, store, ref string, before time.Time, log *localRemoteLog, err error) {
	t.Helper()
	if packFolderTime(t, store).Equal(before) {
		requireHole(t, store, ref, err)
		return
	}
	requireWholeOrRefused(t, store, ref, err)
	assert.Contains(t, log.String(), localClosureMemoForgottenMessage)
}

// TestLocalRemoteCopyKnownLimitAPackThatCameAndWentUnseen pins the limit the
// memo states: a collection packs history below a loose remembered commit
// and a later one drops that pack, so the store holds the packs at the next
// copy that it held at the one before, none, or one that a ref kept and that
// comes back under the same name. While the pack folder's time also reads
// the same, the next copy stops at the remembered commit and leaves a ref on
// a history the store lost; once the time moved, the memo is emptied and the
// history is whole. It fails once the limit is closed, so that its statement
// in the code and the docs goes with it.
func TestLocalRemoteCopyKnownLimitAPackThatCameAndWentUnseen(t *testing.T) {
	t.Run("write, no pack", func(t *testing.T) {
		c := newMessageChain(t)
		require.NoError(t, c.git.PushCreate(t.Context(), c.f.bare, c.first, "dispat-a"))
		before := packFolderTime(t, c.f.bare)
		c.drop(t, "dispat-a")
		runGit(t, c.f.bare, "repack", "-dq")
		require.FileExists(t, filepath.Join(c.f.bare, "objects", c.first[:2], c.first[2:]))
		c.drop(t, "base")
		runGit(t, c.f.bare, "repack", "-adq")
		require.Empty(t, listStorePacks(t, c.f.bare))

		c.log.Reset()
		err := c.git.PushCreate(t.Context(), c.f.bare, c.second, "dispat-c")
		requireHoleUnlessThePackFolderMoved(t, c.f.bare, "refs/heads/dispat-c", before, c.log, err)
	})
	t.Run("write, a pack that comes back under its name", func(t *testing.T) {
		c := newMessageChain(t)
		c.drop(t, "base")
		runGit(t, c.f.root, "push", "-q", c.f.bare, c.unrelated+":refs/heads/kept")
		runGit(t, c.f.bare, "repack", "-adq")
		runGit(t, c.f.bare, "update-ref", "refs/heads/base", c.base)
		packs := listStorePacks(t, c.f.bare)
		require.Len(t, packs, 1)
		require.NoError(t, c.git.PushCreate(t.Context(), c.f.bare, c.first, "dispat-a"))
		before := packFolderTime(t, c.f.bare)
		c.drop(t, "dispat-a")
		runGit(t, c.f.bare, "repack", "-dq")
		require.Len(t, listStorePacks(t, c.f.bare), 2)
		require.FileExists(t, filepath.Join(c.f.bare, "objects", c.first[:2], c.first[2:]))
		c.drop(t, "base")
		runGit(t, c.f.bare, "repack", "-adq")
		require.Equal(t, packs, listStorePacks(t, c.f.bare))

		c.log.Reset()
		err := c.git.PushCreate(t.Context(), c.f.bare, c.second, "dispat-c")
		requireHoleUnlessThePackFolderMoved(t, c.f.bare, "refs/heads/dispat-c", before, c.log, err)
	})
	t.Run("fetch, no pack", func(t *testing.T) {
		c := newMessageChain(t)
		cache := filepath.Join(t.TempDir(), "cache.git")
		runGit(t, c.f.root, "init", "-q", "--bare", cache)
		git, log := newFetchingGitx(cache)
		defer git.CloseObjectReader()
		defer git.CloseLocalRemotes()
		fetch := func(branch, tip string) error {
			t.Helper()
			runGit(t, c.f.root, "push", "-q", "-f", c.f.bare, tip+":refs/heads/"+branch)
			return git.FetchRefs(t.Context(), c.f.bare, []string{branch})
		}
		require.NoError(t, fetch("dispat-c", c.base))
		require.NoError(t, fetch("dispat-d", c.first))
		before := packFolderTime(t, cache)
		require.NoError(t, git.DeleteLocalTransportRefs(t.Context(), []string{"dispat-d"}))
		runGit(t, cache, "repack", "-dq")
		require.NoError(t, git.DeleteLocalTransportRefs(t.Context(), []string{"dispat-c"}))
		runGit(t, cache, "repack", "-adq")
		require.Empty(t, listStorePacks(t, cache))

		log.Reset()
		err := fetch("dispat-e", c.second)
		requireHoleUnlessThePackFolderMoved(t, cache, TransportRefPrefix+"dispat-e", before, log, err)
	})
}

// TestLocalRemoteWriteToABorrowingStoreKeepsNoMemo: a mailbox that reads
// history from a lender through objects/info/alternates is written without
// the memo, so a collection in the lender leaves no hole, and the reason is
// a debug line once and trace after.
func TestLocalRemoteWriteToABorrowingStoreKeepsNoMemo(t *testing.T) {
	c := newMessageChain(t)
	lender := filepath.Join(t.TempDir(), "lender.git")
	runGit(t, c.f.root, "init", "-q", "--bare", lender)
	runGit(t, c.f.root, "push", "-q", lender, c.base+":refs/heads/base")
	require.NoError(t, os.MkdirAll(filepath.Join(c.f.bare, "objects", "info"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(c.f.bare, "objects", "info", "alternates"),
		[]byte(filepath.Join(lender, "objects")+"\n"), 0o644))
	require.NoError(t, c.git.PushCreate(t.Context(), c.f.bare, c.first, "dispat-a"))
	c.drop(t, "dispat-a", "base")
	runGit(t, lender, "update-ref", "-d", "refs/heads/base")
	runGit(t, lender, "gc", "-q", "--prune=now")

	err := c.git.PushCreate(t.Context(), c.f.bare, c.second, "dispat-c")
	requireWholeOrRefused(t, c.f.bare, "refs/heads/dispat-c", err)
	assert.Equal(t, 1, countLogLines(c.log.String(), "debug", localClosureMemoBorrowingMessage), c.log.String())
	assert.Equal(t, 1, countLogLines(c.log.String(), "trace", localClosureMemoBorrowingMessage), c.log.String())
}

// TestLocalRemoteFetchIntoAStoreBorrowingThroughTheEnvironmentKeepsNoMemo:
// a checkout whose git processes receive GIT_ALTERNATE_OBJECT_DIRECTORIES
// reads history from a lender, as one with objects/info/alternates does, so
// it is fetched into without the memo, and a collection in the lender leaves
// no hole.
func TestLocalRemoteFetchIntoAStoreBorrowingThroughTheEnvironmentKeepsNoMemo(t *testing.T) {
	c := newMessageChain(t)
	lender := filepath.Join(t.TempDir(), "lender.git")
	runGit(t, c.f.root, "init", "-q", "--bare", lender)
	runGit(t, c.f.root, "push", "-q", lender, c.base+":refs/heads/base")
	cache := filepath.Join(t.TempDir(), "cache.git")
	runGit(t, c.f.root, "init", "-q", "--bare", cache)
	t.Setenv(localClosureMemoAlternatesVariable, filepath.Join(lender, "objects"))
	git, log := newFetchingGitx(cache)
	defer git.CloseObjectReader()
	defer git.CloseLocalRemotes()
	fetch := func(branch, tip string) error {
		t.Helper()
		runGit(t, c.f.root, "push", "-q", "-f", c.f.bare, tip+":refs/heads/"+branch)
		return git.FetchRefs(t.Context(), c.f.bare, []string{branch})
	}
	require.NoError(t, fetch("dispat-c", c.first))
	require.NoError(t, git.DeleteLocalTransportRefs(t.Context(), []string{"dispat-c"}))
	runGit(t, lender, "update-ref", "-d", "refs/heads/base")
	runGit(t, lender, "gc", "-q", "--prune=now")

	err := fetch("dispat-e", c.second)
	requireWholeOrRefused(t, cache, TransportRefPrefix+"dispat-e", err)
	assert.Equal(t, 1, countLogLines(log.String(), "debug", localClosureMemoBorrowingMessage), log.String())
	assert.Equal(t, 1, countLogLines(log.String(), "trace", localClosureMemoBorrowingMessage), log.String())
}

// TestLocalRemoteWriteKeepsTheMemoWhenOnlyThisProcessBorrows: the mailbox's
// git processes do not receive this process's
// GIT_ALTERNATE_OBJECT_DIRECTORIES, so the mailbox borrows nothing, keeps
// the memo, and a write on a remembered commit writes its own three objects
// into a whole history.
func TestLocalRemoteWriteKeepsTheMemoWhenOnlyThisProcessBorrows(t *testing.T) {
	c := newMessageChain(t)
	lender := filepath.Join(t.TempDir(), "lender.git")
	runGit(t, c.f.root, "init", "-q", "--bare", lender)
	t.Setenv(localClosureMemoAlternatesVariable, filepath.Join(lender, "objects"))
	require.NoError(t, c.git.PushCreate(t.Context(), c.f.bare, c.first, "dispat-a"))
	c.drop(t, "dispat-a")

	c.log.Reset()
	err := c.git.PushCreate(t.Context(), c.f.bare, c.second, "dispat-c")
	requireWholeOrRefused(t, c.f.bare, "refs/heads/dispat-c", err)
	assert.Equal(t, 3, strings.Count(c.log.String(), looseObjectWrittenMessage), c.log.String())
	assert.NotContains(t, c.log.String(), localClosureMemoBorrowingMessage)
}

// TestLocalObjectCopyRemembersNothingIntoABorrowingStore: a copy whose
// destination came to borrow objects while it ran adds nothing to the memo.
func TestLocalObjectCopyRemembersNothingIntoABorrowingStore(t *testing.T) {
	commit := map[string]*copiedObject{"c1": {object: transportObject{kind: transportCommitObjectTypeName, oid: "c1"}}}
	for _, isBorrowing := range []bool{false, true} {
		objects := t.TempDir()
		if isBorrowing {
			require.NoError(t, os.MkdirAll(filepath.Join(objects, "info"), 0o755))
			require.NoError(t, os.WriteFile(filepath.Join(objects, "info", "alternates"), []byte(t.TempDir()+"\n"), 0o644))
		}
		memo := &localClosureMemo{}
		copier := localObjectCopy{destination: &LocalGitx{Dir: t.TempDir()}, closures: memo, objectFolder: objects}
		copier.rememberCopied(commit, 0)
		assert.Equal(t, !isBorrowing, memo.isWhole("c1"), "borrowing %v", isBorrowing)
	}
}

// countLogLines is how many lines of a JSON log are at level and say message.
func countLogLines(log, level, message string) int {
	count := 0
	for line := range strings.Lines(log) {
		if strings.Contains(line, `"level":"`+level+`"`) && strings.Contains(line, message) {
			count++
		}
	}
	return count
}

// TestLocalRemoteCopyKeepsTheClosuresWhileThePacksStay: with the store's
// packs the same between two copies, the second stops at the first one's
// commit and writes only its own commit, root tree and blob; a pack added in
// between, as a push of many objects adds one, empties the memo, and the
// second copy writes the whole history again.
func TestLocalRemoteCopyKeepsTheClosuresWhileThePacksStay(t *testing.T) {
	const ownObjectsCount = 3
	for _, isPackAdded := range []bool{false, true} {
		t.Run(fmt.Sprintf("write, pack added %v", isPackAdded), func(t *testing.T) {
			f := newWriteFixture(t)
			f.seed(t, map[string]string{"refs/heads/base": f.third})
			runGit(t, f.bare, "repack", "-adq")
			git, log := newLoggedGitx(f.root)
			defer git.CloseLocalRemotes()
			require.NoError(t, git.PushCreate(t.Context(), f.bare, commitMemoFile(t, f.root, "first.txt"), "dispat-a"))
			runGit(t, f.bare, "update-ref", "-d", "refs/heads/dispat-a")
			runGit(t, f.bare, "update-ref", "-d", "refs/heads/base")
			if isPackAdded {
				addPack(t, f.bare, "an added pack\n")
			}

			log.Reset()
			err := git.PushCreate(t.Context(), f.bare, commitMemoFile(t, f.root, "second.txt"), "dispat-b")
			requireWholeOrRefused(t, f.bare, "refs/heads/dispat-b", err)
			if isPackAdded {
				assert.Contains(t, log.String(), localClosureMemoForgottenMessage)
				return
			}
			log.requireNoTransport(t)
			assert.Equal(t, ownObjectsCount, strings.Count(log.String(), looseObjectWrittenMessage), log.String())
			assert.NotContains(t, log.String(), localClosureMemoForgottenMessage)
		})
	}
	t.Run("fetch", func(t *testing.T) {
		f := newFetchFixture(t)
		checkout := filepath.Join(t.TempDir(), "cache.git")
		runGit(t, f.root, "init", "-q", "--bare", checkout)
		git, log := newFetchingGitx(checkout)
		defer git.CloseObjectReader()
		defer git.CloseLocalRemotes()
		fetch := func(branch, tip string) error {
			t.Helper()
			runGit(t, f.root, "push", "-q", "-f", f.bare, tip+":refs/heads/"+branch)
			return git.FetchRefs(t.Context(), f.bare, []string{branch})
		}
		require.NoError(t, fetch("dispat-c", commitMemoFile(t, f.root, "first.txt")))
		require.NoError(t, git.DeleteLocalTransportRefs(t.Context(), []string{"dispat-c"}))

		log.Reset()
		require.NoError(t, fetch("dispat-d", commitMemoFile(t, f.root, "second.txt")))
		log.requireNoTransport(t)
		assert.Equal(t, ownObjectsCount, strings.Count(log.String(), looseObjectWrittenMessage), log.String())
		requireWholeOrRefused(t, checkout, TransportRefPrefix+"dispat-d", nil)
	})
}

// TestLocalClosureMemoForgetsWhenThePacksChange: the memo is emptied, with
// one debug line, when its packs differ from the last check's in any way: a
// pack gone, a pack added, or a pack whose index is gone. A data file left
// without its index, which git does not read, is no pack. After a loss the
// memo keeps what is remembered again while nothing changes. A copy that
// began before it was emptied remembers nothing into it. The folder's time
// is set back after each change here, so that the packs alone decide.
func TestLocalClosureMemoForgetsWhenThePacksChange(t *testing.T) {
	folder := t.TempDir()
	write := func(names ...string) {
		t.Helper()
		for _, name := range names {
			require.NoError(t, os.WriteFile(filepath.Join(folder, name), nil, 0o444))
		}
	}
	remove := func(name string) {
		t.Helper()
		require.NoError(t, os.Remove(filepath.Join(folder, name)))
	}
	commit := map[string]*copiedObject{"c1": {object: transportObject{kind: transportCommitObjectTypeName, oid: "c1"}}}
	var lines strings.Builder
	log := zerolog.New(&lines).Level(zerolog.DebugLevel)
	memo := &localClosureMemo{}
	at := time.Date(2026, time.January, 2, 3, 4, 5, 6, time.UTC)
	check := func() uint64 {
		t.Helper()
		require.NoError(t, os.Chtimes(folder, at, at))
		generation, err := memo.checkPacks(folder, log)
		require.NoError(t, err)
		return generation
	}
	write("pack-a.pack", "pack-a.idx", "pack-b.pack", "pack-b.idx")

	started := check()
	memo.remember(commit, started)
	require.True(t, memo.isWhole("c1"))
	write("pack-c.pack", "tmp_pack_x")
	assert.Equal(t, started, check(), "a data file without its index, and a temporary file, are no pack")
	assert.True(t, memo.isWhole("c1"))

	remove("pack-a.idx")
	emptied := check()
	assert.NotEqual(t, started, emptied, "a pack whose index is gone is gone")
	assert.False(t, memo.isWhole("c1"), "the memo answered for a closure that may rest on a gone pack")
	assert.Equal(t, 1, countLogLines(lines.String(), "debug", localClosureMemoForgottenMessage), lines.String())
	assert.Contains(t, lines.String(), `"packFolder":"`+folder+`"`)

	memo.remember(commit, started)
	assert.False(t, memo.isWhole("c1"), "a copy that began before the memo was emptied remembered into it")
	memo.remember(commit, emptied)
	assert.Equal(t, emptied, check(), "the packs of the loss are the packs to compare with next")
	assert.True(t, memo.isWhole("c1"))

	// pack-b goes and pack-d comes: as many packs as before, under other names.
	remove("pack-b.idx")
	write("pack-d.pack", "pack-d.idx")
	replaced := check()
	assert.NotEqual(t, emptied, replaced)
	assert.False(t, memo.isWhole("c1"))
	memo.remember(commit, replaced)
	write("pack-e.pack", "pack-e.idx")
	assert.NotEqual(t, replaced, check(), "an added pack empties the memo")
	assert.False(t, memo.isWhole("c1"))

	missing := &localClosureMemo{}
	_, err := missing.checkPacks(filepath.Join(folder, "absent"), log)
	assert.NoError(t, err, "a store without a pack folder holds no pack")
}

// TestLocalClosureMemoForgetsWhenThePackFolderTimeMoves: with the same packs,
// a pack folder whose modification time differs from the last check's
// empties the memo, with one debug line, and the time of that check is the
// one to compare with next.
func TestLocalClosureMemoForgetsWhenThePackFolderTimeMoves(t *testing.T) {
	folder := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(folder, "pack-a.pack"), nil, 0o444))
	require.NoError(t, os.WriteFile(filepath.Join(folder, "pack-a.idx"), nil, 0o444))
	commit := map[string]*copiedObject{"c1": {object: transportObject{kind: transportCommitObjectTypeName, oid: "c1"}}}
	var lines strings.Builder
	log := zerolog.New(&lines).Level(zerolog.DebugLevel)
	memo := &localClosureMemo{}
	checkAt := func(at time.Time) uint64 {
		t.Helper()
		require.NoError(t, os.Chtimes(folder, at, at))
		generation, err := memo.checkPacks(folder, log)
		require.NoError(t, err)
		return generation
	}
	first := time.Date(2026, time.January, 2, 3, 4, 5, 6, time.UTC)

	started := checkAt(first)
	memo.remember(commit, started)
	require.Equal(t, started, checkAt(first))
	require.True(t, memo.isWhole("c1"))

	moved := checkAt(first.Add(time.Nanosecond))
	assert.NotEqual(t, started, moved, "a moved pack folder time empties the memo")
	assert.False(t, memo.isWhole("c1"))
	assert.Equal(t, 1, countLogLines(lines.String(), "debug", localClosureMemoForgottenMessage), lines.String())

	memo.remember(commit, moved)
	assert.Equal(t, moved, checkAt(first.Add(time.Nanosecond)), "the time of the last check is the time to compare with next")
	assert.True(t, memo.isWhole("c1"))
}

// TestLocalObjectCopyWithoutAPackListingKeepsNoMemo: a destination whose
// pack folder cannot be listed, and a writer that names no store, are copied
// without the memo: it is neither consulted nor added to. A listing that
// keeps failing says so at debug once and at trace after.
func TestLocalObjectCopyWithoutAPackListingKeepsNoMemo(t *testing.T) {
	objects := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(objects, "pack"), nil, 0o644))
	var lines strings.Builder
	destination := &LocalGitx{Dir: t.TempDir(), Log: zerolog.New(&lines).Level(zerolog.TraceLevel)}
	unlisted := newLooseObjectWriter(looseObjectWriterOptions{store: looseObjectStore{directory: objects}})
	memo := &localClosureMemo{}
	for range 2 {
		copier := localObjectCopy{destination: destination, closures: memo}
		copier.consultClosures(unlisted)
		assert.Nil(t, copier.closures)
		assert.Nil(t, copier.holdsLooseCommit)
	}
	assert.Equal(t, 1, countLogLines(lines.String(), "debug", localClosureMemoUnlistedMessage), lines.String())
	assert.Equal(t, 1, countLogLines(lines.String(), "trace", localClosureMemoUnlistedMessage), lines.String())

	copier := localObjectCopy{destination: destination, closures: &localClosureMemo{}}
	copier.consultClosures(declinedObjectWriter{})
	assert.Nil(t, copier.closures)
}
