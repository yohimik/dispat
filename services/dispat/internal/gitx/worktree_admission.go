// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/rs/zerolog"
)

const (
	worktreeAdmissionWorktreeCommand  = "worktree"
	worktreeAdmissionAddSubcommand    = "add"
	worktreeAdmissionPruneSubcommand  = "prune"
	worktreeAdmissionRemoveSubcommand = "remove"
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
	worktreeAdmissionWaitedText = "the git invocation waited for its turn in the repository: a worktree add " +
		"waits for the fetches into it, and a fetch for a worktree add"
	worktreeAdmissionUnlockFailedText = "the lock file of the repository's worktree order could not be given " +
		"back cleanly"
	worktreeAdmissionStoppedText = "the git invocation stopped waiting for its turn in the repository"
	worktreeAdmissionTurnLogKey  = "turn"
	worktreeAdmissionWaitLogKey  = "waited"
	worktreeAdmissionRepoLogKey  = "repository"
	worktreeAdmissionTurnProcess = "process"
	worktreeAdmissionTurnFile    = "lock file"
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
// beside each other. A prune takes the turn a worktree add takes, so it never
// runs beside an add whose record is still being written. A removal takes the
// turn a fetch takes, which a fetch needs no more than before (a HEAD that is
// already gone is skipped by the walk rather than read as an object) but an
// add does: `git worktree remove` deletes the repository's worktrees folder
// once it is empty, and an add that had just made that folder then fails to
// make its own record in it. A node removes the checkout of the task it
// finished while it adds the checkout of the next one.
//
// The order holds across processes as well, because another process can use
// the same repository at the same moment: `dispat preview` adds a history
// worktree to the checkout a distributed run fetches its replies into, and a
// second command started in a busy checkout fetches before it learns that the
// checkout is taken. Within this process a turn per repository orders the
// invocations, keyed by the repository's common git folder, so a worktree add
// waits for the fetches into its own repository and for nothing else, however
// slow a fetch into another repository is; a waiting add goes before the
// fetches that arrive after it, and a waiter leaves when its context ends.
// Across processes an advisory lock on a file in that common folder does the
// same, shared by a fetch or a removal and exclusive for a worktree add or a
// prune, and taken only after the in-process turn, so a process never holds the file lock
// exclusively while one of its own fetches waits for it. The file lock
// gives no preference to a waiting worktree add, as the in-process turn
// does: it is asked for every few milliseconds, so a worktree add in one
// process waits for as long as fetches in others keep a shared lock on the
// file without a moment's break. The kernel drops an
// advisory lock with the process that held it, so a process that died
// holding one leaves no stale lock, only the empty file. A folder whose
// filesystem gives no advisory lock, or a repository whose common folder
// cannot be found, keeps the in-process order alone. An invocation that had to
// wait says so at trace level, with how long.
type worktreeAdmission struct {
	mu           sync.Mutex
	repositories map[string]*admissionTurn
	commons      sync.Map
	// unlocked are the repositories whose lock file could not be locked,
	// remembered so that this is said once per repository.
	unlocked sync.Map
}

// worktreeAdmissions is the one order every LocalGitx of this process keeps.
var worktreeAdmissions = &worktreeAdmission{repositories: make(map[string]*admissionTurn)}

// enter waits until one git invocation in dir may start and answers how to
// leave again once it has ended. An invocation that is not a worktree add,
// prune or removal nor a fetch never waits, and costs nothing. One whose context ends while it
// waits stops waiting and runs into its own cancellation.
func (a *worktreeAdmission) enter(ctx context.Context, dir string, args []string, log zerolog.Logger) (leave func()) {
	kind := resolveWorktreeAdmissionKind(args)
	if kind == worktreeAdmissionNone {
		return func() {}
	}
	isExclusive := kind == worktreeAdmissionExclusive
	common, isResolved := a.resolveCommonDir(dir)
	turn := a.repository(common)
	started := time.Now()
	isWaited, err := turn.enter(ctx, isExclusive)
	if err != nil {
		log.Trace().Err(err).Str(worktreeAdmissionRepoLogKey, common).Dur(worktreeAdmissionWaitLogKey,
			time.Since(started)).Msg(worktreeAdmissionStoppedText)
		return func() {}
	}
	if isWaited {
		log.Trace().Str(worktreeAdmissionRepoLogKey, common).Str(worktreeAdmissionTurnLogKey, worktreeAdmissionTurnProcess).
			Dur(worktreeAdmissionWaitLogKey, time.Since(started)).Msg(worktreeAdmissionWaitedText)
	}
	leaveTurn := func() { turn.leave(isExclusive) }
	if !isResolved {
		return leaveTurn
	}
	locked := time.Now()
	file, isWaited, err := lockWorktreeAdmissionFile(ctx, filepath.Join(common, worktreeAdmissionLockFileName),
		isExclusive)
	if err != nil {
		if _, isSaid := a.unlocked.LoadOrStore(common, true); !isSaid && ctx.Err() == nil {
			log.Debug().Err(err).Str(worktreeAdmissionRepoLogKey, common).Msg(worktreeAdmissionUnlockedText)
		}
		return leaveTurn
	}
	if isWaited {
		log.Trace().Str(worktreeAdmissionRepoLogKey, common).Str(worktreeAdmissionTurnLogKey, worktreeAdmissionTurnFile).
			Dur(worktreeAdmissionWaitLogKey, time.Since(locked)).Msg(worktreeAdmissionWaitedText)
	}
	return func() {
		if err := unlockWorktreeAdmissionFile(file); err != nil {
			// The lock is dropped with the handle, or with the process at the
			// latest, so a failed unlock costs another process a wait at most.
			log.Debug().Err(err).Str(worktreeAdmissionRepoLogKey, common).Msg(worktreeAdmissionUnlockFailedText)
		}
		leaveTurn()
	}
}

// repository answers the in-process turn of one repository, made on first use.
func (a *worktreeAdmission) repository(common string) *admissionTurn {
	a.mu.Lock()
	defer a.mu.Unlock()
	turn, isKnown := a.repositories[common]
	if !isKnown {
		turn = newAdmissionTurn()
		a.repositories[common] = turn
	}
	return turn
}

// admissionTurn is one repository's turn within this process: fetches share
// it, a worktree add takes it alone, a waiting add goes before the fetches
// that arrive after it, and a waiter leaves when its context ends.
type admissionTurn struct {
	mu          sync.Mutex
	fetches     int
	isAdding    bool
	waitingAdds int
	changed     chan struct{}
}

func newAdmissionTurn() *admissionTurn {
	return &admissionTurn{changed: make(chan struct{})}
}

// enter takes the turn, exclusively for a worktree add, and answers whether
// it had to wait for it.
func (t *admissionTurn) enter(ctx context.Context, isExclusive bool) (isWaited bool, err error) {
	t.mu.Lock()
	if isExclusive {
		t.waitingAdds++
	}
	for {
		if isExclusive && !t.isAdding && t.fetches == 0 {
			t.waitingAdds--
			t.isAdding = true
			t.mu.Unlock()
			return isWaited, nil
		}
		if !isExclusive && !t.isAdding && t.waitingAdds == 0 {
			t.fetches++
			t.mu.Unlock()
			return isWaited, nil
		}
		changed := t.changed
		t.mu.Unlock()
		isWaited = true
		select {
		case <-changed:
		case <-ctx.Done():
			t.mu.Lock()
			if isExclusive {
				t.waitingAdds--
				t.announceLocked()
			}
			t.mu.Unlock()
			return isWaited, ctx.Err()
		}
		t.mu.Lock()
	}
}

// leave gives the turn back.
func (t *admissionTurn) leave(isExclusive bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if isExclusive {
		t.isAdding = false
	} else {
		t.fetches--
	}
	t.announceLocked()
}

// announceLocked wakes every waiter to look at the turn again.
func (t *admissionTurn) announceLocked() {
	close(t.changed)
	t.changed = make(chan struct{})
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
// worktree add or prune alone, a fetch or a worktree removal beside other
// fetches and removals, anything else not at all.
func resolveWorktreeAdmissionKind(args []string) worktreeAdmissionKind {
	switch {
	case len(args) > 1 && args[0] == worktreeAdmissionWorktreeCommand &&
		(args[1] == worktreeAdmissionAddSubcommand || args[1] == worktreeAdmissionPruneSubcommand):
		return worktreeAdmissionExclusive
	case len(args) > 0 && args[0] == gitFetchCommandName,
		len(args) > 1 && args[0] == worktreeAdmissionWorktreeCommand && args[1] == worktreeAdmissionRemoveSubcommand:
		return worktreeAdmissionShared
	}
	return worktreeAdmissionNone
}
