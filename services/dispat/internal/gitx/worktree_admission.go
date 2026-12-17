// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const (
	worktreeAdmissionWorktreeCommand = "worktree"
	worktreeAdmissionAddSubcommand   = "add"
	worktreeAdmissionFetchCommand    = "fetch"
	// worktreeAdmissionLockFileName is the file in a repository's common git
	// folder whose advisory lock orders the processes that use it.
	worktreeAdmissionLockFileName = "dispat-worktree-admission.lock"
	worktreeAdmissionLockFileMode = 0o600
	worktreeAdmissionGitEntry     = ".git"
	worktreeAdmissionGitDirPrefix = "gitdir:"
	worktreeAdmissionCommonDir    = "commondir"
	worktreeAdmissionHeadFile     = "HEAD"
	worktreeAdmissionObjectsDir   = "objects"
	worktreeAdmissionUnlockedText = "worktree adds and fetches of this repository are ordered within this " +
		"process only: its admission lock file could not be locked"
)

// worktreeAdmissionKind is what one git invocation is to the admission.
type worktreeAdmissionKind int

const (
	worktreeAdmissionNone worktreeAdmissionKind = iota
	worktreeAdmissionShared
	worktreeAdmissionExclusive
)

// worktreeAdmission orders the worktrees added to a repository against the
// fetches into it.
//
// `git worktree add` writes the new worktree's HEAD as the null object id and
// only then points it at the commit, and every command that walks the refs of
// all worktrees reads that HEAD while it is there. A fetch is such a command:
// its connectivity check walks `--all`, which takes in every other worktree's
// HEAD, and it fails with "bad object worktrees/<name>/HEAD". A run adds
// worktrees to the very repository its mailbox fetches into, a frame isolated
// on the orchestrator to the repository being released and a task checkout to
// a node's cache, so without this a reply fetched at that moment was lost and
// the run interrupted.
//
// A worktree is therefore added while no fetch runs, and fetches still run
// beside each other. Removing or pruning a worktree needs no turn: a HEAD
// that is already gone is skipped by the walk rather than read as an object.
//
// The order holds across processes as well, because another process can use
// the same repository at the same moment: `dispat preview` adds a history
// worktree to the checkout a distributed run fetches its replies into, and a
// second command started in a busy checkout fetches before it learns that the
// checkout is taken. Within this process a read-write lock per repository
// orders the invocations; across processes an advisory lock on a file in the
// repository's common git folder does, shared by a fetch and exclusive for a
// worktree add, and taken only after the in-process turn, so a process never
// holds the file lock exclusively while one of its own fetches waits for it.
// The kernel drops an advisory lock with the process that held it, so a
// process that died holding one leaves no stale lock, only the empty file. A
// folder whose filesystem gives no advisory lock, or a repository whose common
// folder cannot be found, keeps the in-process order alone.
type worktreeAdmission struct {
	mu           sync.Mutex
	repositories map[string]*sync.RWMutex
	commons      sync.Map
	// unlocked are the repositories whose lock file could not be locked,
	// remembered so that this is said once per repository.
	unlocked sync.Map
}

// worktreeAdmissions is the one order every LocalGitx of this process keeps.
var worktreeAdmissions = &worktreeAdmission{repositories: make(map[string]*sync.RWMutex)}

// enter waits until one git invocation in dir may start and answers how to
// leave again once it has ended. An invocation that is neither a worktree add
// nor a fetch never waits, and costs nothing.
func (a *worktreeAdmission) enter(ctx context.Context, dir string, args []string, warn func(error)) (leave func()) {
	kind := resolveWorktreeAdmissionKind(args)
	if kind == worktreeAdmissionNone {
		return func() {}
	}
	common, isResolved := a.resolveCommonDir(dir)
	turn := a.repository(common)
	if kind == worktreeAdmissionExclusive {
		turn.Lock()
	} else {
		turn.RLock()
	}
	leaveTurn := turn.RUnlock
	if kind == worktreeAdmissionExclusive {
		leaveTurn = turn.Unlock
	}
	if !isResolved {
		return leaveTurn
	}
	file, err := lockWorktreeAdmissionFile(ctx, filepath.Join(common, worktreeAdmissionLockFileName),
		kind == worktreeAdmissionExclusive)
	if err != nil {
		if _, isSaid := a.unlocked.LoadOrStore(common, true); !isSaid && warn != nil && ctx.Err() == nil {
			warn(err)
		}
		return leaveTurn
	}
	return func() {
		unlockWorktreeAdmissionFile(file)
		leaveTurn()
	}
}

// repository answers the in-process turn of one repository, made on first use.
func (a *worktreeAdmission) repository(common string) *sync.RWMutex {
	a.mu.Lock()
	defer a.mu.Unlock()
	turn, isKnown := a.repositories[common]
	if !isKnown {
		turn = &sync.RWMutex{}
		a.repositories[common] = turn
	}
	return turn
}

// resolveCommonDir answers the common git folder of the repository dir is the
// root of, read from the folder itself rather than asked of git: an
// invocation that is about to fork git should not fork another one first. A
// worktree's `.git` file names its private folder, whose `commondir` names
// the shared one; a bare repository is its own. Anything else answers the
// folder itself and false, which keeps the order within this process.
func (a *worktreeAdmission) resolveCommonDir(dir string) (string, bool) {
	folder, err := filepath.Abs(dir)
	if err != nil {
		folder = filepath.Clean(dir)
	}
	if known, isKnown := a.commons.Load(folder); isKnown {
		return known.(string), true
	}
	common, isResolved := readCommonDir(folder)
	if !isResolved {
		return folder, false
	}
	if canonical, err := filepath.EvalSymlinks(common); err == nil {
		common = canonical
	}
	a.commons.Store(folder, common)
	return common, true
}

// readCommonDir reads the common git folder of the repository rooted at
// folder.
func readCommonDir(folder string) (string, bool) {
	gitDir, isFound := readGitDir(folder)
	if !isFound {
		return "", false
	}
	pointer, err := os.ReadFile(filepath.Join(gitDir, worktreeAdmissionCommonDir))
	if err != nil {
		return gitDir, true
	}
	common := strings.TrimSpace(string(pointer))
	if !filepath.IsAbs(common) {
		common = filepath.Join(gitDir, common)
	}
	return filepath.Clean(common), true
}

// readGitDir reads the private git folder of the repository rooted at folder:
// its `.git` folder, the folder its `.git` file points at, or the folder
// itself where it is a bare repository.
func readGitDir(folder string) (string, bool) {
	entry := filepath.Join(folder, worktreeAdmissionGitEntry)
	info, err := os.Stat(entry)
	switch {
	case err == nil && info.IsDir():
		return entry, true
	case err == nil:
		content, err := os.ReadFile(entry)
		if err != nil {
			return "", false
		}
		line := strings.TrimSpace(string(content))
		if !strings.HasPrefix(line, worktreeAdmissionGitDirPrefix) {
			return "", false
		}
		gitDir := strings.TrimSpace(strings.TrimPrefix(line, worktreeAdmissionGitDirPrefix))
		if !filepath.IsAbs(gitDir) {
			gitDir = filepath.Join(folder, gitDir)
		}
		return filepath.Clean(gitDir), true
	}
	if isBareRepository(folder) {
		return folder, true
	}
	return "", false
}

// isBareRepository reports whether folder holds a repository's own files.
func isBareRepository(folder string) bool {
	head, headErr := os.Stat(filepath.Join(folder, worktreeAdmissionHeadFile))
	objects, objectsErr := os.Stat(filepath.Join(folder, worktreeAdmissionObjectsDir))
	return headErr == nil && !head.IsDir() && objectsErr == nil && objects.IsDir()
}

// resolveWorktreeAdmissionKind answers how an invocation takes its turn: a
// worktree add alone, a fetch beside other fetches, anything else not at all.
func resolveWorktreeAdmissionKind(args []string) worktreeAdmissionKind {
	switch {
	case len(args) > 1 && args[0] == worktreeAdmissionWorktreeCommand && args[1] == worktreeAdmissionAddSubcommand:
		return worktreeAdmissionExclusive
	case len(args) > 0 && args[0] == worktreeAdmissionFetchCommand:
		return worktreeAdmissionShared
	}
	return worktreeAdmissionNone
}
