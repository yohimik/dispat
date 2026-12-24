// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"errors"
	"fmt"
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
	// folder whose advisory lock orders the processes that use it, and
	// worktreeAdmissionRemovalLockFileName the one whose exclusive lock
	// orders their worktree removals among themselves.
	worktreeAdmissionLockFileName        = "dispat-worktree-admission.lock"
	worktreeAdmissionRemovalLockFileName = "dispat-worktree-removal.lock"

	worktreeAdmissionLockFileMode = 0o600
	worktreeAdmissionGitEntry     = ".git"
	worktreeAdmissionGitDirPrefix = "gitdir:"
	worktreeAdmissionCommonDir    = "commondir"
	worktreeAdmissionHeadFile     = "HEAD"
	worktreeAdmissionObjectsDir   = "objects"
	worktreeAdmissionUnlockedText = "a lock file of the repository's worktree order could not be locked: what " +
		"it orders against other processes is ordered within this process only"
	worktreeAdmissionFileLogKey   = "file"
	worktreeAdmissionOrdersLogKey = "orders"
	// What each lock file orders against other processes.
	worktreeAdmissionOrdersAll      = "worktree adds, prunes and removals against fetches and each other"
	worktreeAdmissionOrdersRemovals = "worktree removals among themselves"
	worktreeAdmissionWaitedText     = "the git invocation waited for its turn in the repository: a worktree add " +
		"or prune waits for the fetches and removals in it, a removal for an add, prune or other removal, and a " +
		"fetch for an add or prune"
	worktreeAdmissionUnlockFailedText = "the lock file of the repository's worktree order could not be given " +
		"back cleanly"
	worktreeAdmissionStoppedText = "the git invocation stopped waiting for its turn in the repository"
	// worktreeAdmissionRefusedFormat is the answer of a removal whose wait for
	// its turn reached the bound.
	worktreeAdmissionRefusedFormat = "not run: the worktree removal waited %s for its turn in the repository: %w"
	worktreeAdmissionTurnLogKey    = "turn"
	worktreeAdmissionWaitLogKey    = "waited"
	worktreeAdmissionRepoLogKey    = "repository"
	worktreeAdmissionTurnProcess   = "process"
	worktreeAdmissionTurnFile      = "lock file"
)

// worktreeAdmissionKind is what one git invocation is to the admission.
type worktreeAdmissionKind int

const (
	worktreeAdmissionNone worktreeAdmissionKind = iota
	// worktreeAdmissionShared is a fetch's: beside fetches and removals.
	worktreeAdmissionShared
	// worktreeAdmissionRemoval is a worktree removal's: beside fetches, alone
	// among adds, prunes and other removals.
	worktreeAdmissionRemoval
	// worktreeAdmissionExclusive is a worktree add's or prune's: alone.
	worktreeAdmissionExclusive
)

// worktreeAdmission orders the worktree adds, prunes and removals of a
// repository against the fetches into it and against each other.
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
// runs beside an add whose record is still being written.
//
// A removal runs beside fetches, which a removal never disturbed (a HEAD that
// is already gone is skipped by the walk rather than read as an object), but
// never beside an add, a prune or another removal. `git worktree remove`
// deletes the repository's worktrees folder once it is empty, and an add that
// had just made that folder then fails to make its own record in it; and it
// reads the record of every worktree, so a removal beside another one that is
// deleting its record fails ("Invalid path '.git/worktrees/<name>'", "failed
// to read .../commondir"). A node removes the checkout of the task it finished
// while it adds the checkout of the next one, and removes the checkouts of
// tasks that finish together at once. A removal waits for its turn for
// worktreeAdmissionRemovalWaitBound at most, since it is often made on a
// context nothing cancels; one that did not get it is not run and fails. That
// includes the removals of `dispat preview`'s history worktrees and of a
// frame's local isolation, which wait the same way.
//
// The order holds across processes as well, because another process can use
// the same repository at the same moment: `dispat preview` adds a history
// worktree to the checkout a distributed run fetches its replies into, and a
// second command started in a busy checkout fetches before it learns that the
// checkout is taken. Within this process a turn per repository orders the
// invocations, keyed by the repository's common git folder, so a worktree add
// waits for the fetches into its own repository and for nothing else, however
// slow a fetch into another repository is; waiters enter in the order they
// arrived, each passing only earlier ones it may run beside, so a node whose
// adds follow each other without a break still removes the checkouts of the
// tasks it finished, and a waiter leaves when its context ends.
// Across processes an advisory lock on a file in that common folder does the
// same, shared by a fetch or a removal and exclusive for a worktree add or a
// prune, and a removal first takes a second file's lock exclusively, which
// orders removals among themselves. Both are taken only after the in-process
// turn, so a process never holds the file lock exclusively while one of its
// own fetches waits for it. The file lock gives no preference to the order
// of arrival, as the in-process turn does: it is asked for every few
// milliseconds, so a worktree add in one process waits for as long as
// fetches in others keep a shared lock on the file without a moment's break.
// The kernel drops an advisory lock with the process that held it, so a
// process that died holding one leaves no stale lock, only the empty file. A
// folder whose filesystem gives no advisory lock, or a repository whose
// common folder cannot be found, keeps the in-process order alone. An
// invocation that had to wait says so at trace level, with how long.
type worktreeAdmission struct {
	mu           sync.Mutex
	repositories map[string]*admissionTurn
	commons      sync.Map
	// unlocked are the lock files that could not be locked, remembered so
	// that this is said once per file.
	unlocked sync.Map
}

// worktreeAdmissionRemovalWaitBound bounds how long a worktree removal waits
// for its turn: a removal is often made on a context that is never cancelled
// (a task checkout's cleanup), and a removal that could not have its turn is
// reported as not removed, which the cleanup that follows it handles, rather
// than run beside what it must not. A variable so a test can shorten it.
var worktreeAdmissionRemovalWaitBound = time.Minute

// worktreeAdmissions is the one order every LocalGitx of this process keeps.
var worktreeAdmissions = &worktreeAdmission{repositories: make(map[string]*admissionTurn)}

// admit waits until one git invocation in dir may start and answers how to
// leave again once it has ended. An invocation that is not a worktree add,
// prune or removal nor a fetch never waits, and costs nothing. One whose
// context ends while it waits, or a removal whose wait reached its bound,
// stops waiting and answers why: it must not run.
func (a *worktreeAdmission) admit(ctx context.Context, dir string, args []string,
	log zerolog.Logger) (leave func(), err error) {
	kind := resolveWorktreeAdmissionKind(args)
	if kind == worktreeAdmissionNone {
		return func() {}, nil
	}
	waitCtx := ctx
	if kind == worktreeAdmissionRemoval {
		var stop context.CancelFunc
		waitCtx, stop = context.WithTimeout(ctx, worktreeAdmissionRemovalWaitBound)
		defer stop()
	}
	common, isResolved := a.resolveCommonDir(dir)
	turn := a.repository(common)
	started := time.Now()
	isWaited, err := turn.enter(waitCtx, kind)
	if err != nil {
		log.Trace().Err(err).Str(worktreeAdmissionRepoLogKey, common).Dur(worktreeAdmissionWaitLogKey,
			time.Since(started)).Msg(worktreeAdmissionStoppedText)
		return func() {}, refusedAdmission(ctx, kind, err)
	}
	if isWaited {
		log.Trace().Str(worktreeAdmissionRepoLogKey, common).Str(worktreeAdmissionTurnLogKey, worktreeAdmissionTurnProcess).
			Dur(worktreeAdmissionWaitLogKey, time.Since(started)).Msg(worktreeAdmissionWaitedText)
	}
	leaveTurn := func() { turn.leave(kind) }
	if !isResolved {
		return leaveTurn, nil
	}
	leaveFile, err := a.lockFiles(waitCtx, common, kind, log)
	if err != nil {
		leaveTurn()
		return func() {}, refusedAdmission(ctx, kind, err)
	}
	return func() {
		leaveFile()
		leaveTurn()
	}, nil
}

// refusedAdmission answers why an invocation of kind was not admitted: a
// removal whose own wait reached its bound, while ctx goes on, says so.
func refusedAdmission(ctx context.Context, kind worktreeAdmissionKind, err error) error {
	if kind == worktreeAdmissionRemoval && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf(worktreeAdmissionRefusedFormat, worktreeAdmissionRemovalWaitBound, err)
	}
	return err
}

// lockFiles takes the lock files of a repository's common folder an
// invocation of kind takes, and answers how to give them back. A removal
// takes the removal file before the admission file, so that while it waits
// for another process's removal it holds nothing that keeps other processes'
// adds out; only removals take the removal file, so the order of the two is
// the same for every invocation. A file that cannot be locked keeps the
// in-process order alone for what it orders, and the other file is still
// taken; a wait that ctx ended answers why.
func (a *worktreeAdmission) lockFiles(ctx context.Context, common string, kind worktreeAdmissionKind,
	log zerolog.Logger) (func(), error) {
	type lock struct {
		name        string
		orders      string
		isExclusive bool
	}
	admission := lock{worktreeAdmissionLockFileName, worktreeAdmissionOrdersAll, kind == worktreeAdmissionExclusive}
	locks := []lock{admission}
	if kind == worktreeAdmissionRemoval {
		locks = []lock{{worktreeAdmissionRemovalLockFileName, worktreeAdmissionOrdersRemovals, true}, admission}
	}
	var files []*os.File
	unlock := func() {
		for index := len(files) - 1; index >= 0; index-- {
			if err := unlockWorktreeAdmissionFile(files[index]); err != nil {
				// The lock is dropped with the handle, or with the process at
				// the latest, so a failed unlock costs another process a wait
				// at most.
				log.Debug().Err(err).Str(worktreeAdmissionRepoLogKey, common).Msg(worktreeAdmissionUnlockFailedText)
			}
		}
	}
	for _, each := range locks {
		locked := time.Now()
		path := filepath.Join(common, each.name)
		file, isWaited, err := lockWorktreeAdmissionFile(ctx, path, each.isExclusive)
		if err != nil {
			if ctx.Err() != nil {
				log.Trace().Err(ctx.Err()).Str(worktreeAdmissionRepoLogKey, common).
					Str(worktreeAdmissionTurnLogKey, worktreeAdmissionTurnFile).Str(worktreeAdmissionFileLogKey, each.name).
					Dur(worktreeAdmissionWaitLogKey, time.Since(locked)).Msg(worktreeAdmissionStoppedText)
				unlock()
				return func() {}, ctx.Err()
			}
			if _, isSaid := a.unlocked.LoadOrStore(path, true); !isSaid {
				log.Warn().Err(err).Str(worktreeAdmissionRepoLogKey, common).Str(worktreeAdmissionFileLogKey, each.name).
					Str(worktreeAdmissionOrdersLogKey, each.orders).Msg(worktreeAdmissionUnlockedText)
			}
			continue
		}
		files = append(files, file)
		if isWaited {
			log.Trace().Str(worktreeAdmissionRepoLogKey, common).Str(worktreeAdmissionTurnLogKey, worktreeAdmissionTurnFile).
				Str(worktreeAdmissionFileLogKey, each.name).Dur(worktreeAdmissionWaitLogKey, time.Since(locked)).
				Msg(worktreeAdmissionWaitedText)
		}
	}
	return unlock, nil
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
// it, a removal shares it with fetches alone, and a worktree add or prune
// takes it alone. Waiters are admitted in the order they arrived: one enters
// once nothing running keeps it out and no earlier waiter that it may not run
// beside is still waiting, so it only ever passes waiters it may run beside.
// A waiter therefore waits for what was running or waiting when it arrived,
// and for nothing that arrives after it: adds, removals and fetches each get
// their turn however busy the others keep the repository. A waiter leaves
// when its context ends. A change of the turn wakes only the waiters that may
// enter after it, so a waiter is woken about once for its entry rather than
// at every entry and leave.
type admissionTurn struct {
	mu         sync.Mutex
	fetches    int
	isRemoving bool
	isAdding   bool
	// waiting are the invocations waiting for the turn, in the order they
	// arrived.
	waiting []*admissionWaiter
}

// admissionWaiter is one invocation waiting for its turn. ready is closed,
// and isReady set, once it may enter; it looks again then.
type admissionWaiter struct {
	kind    worktreeAdmissionKind
	ready   chan struct{}
	isReady bool
}

func newAdmissionTurn() *admissionTurn {
	return &admissionTurn{}
}

// enter takes the turn as an invocation of kind takes it, and answers
// whether it had to wait for it.
func (t *admissionTurn) enter(ctx context.Context, kind worktreeAdmissionKind) (isWaited bool, err error) {
	waiter := &admissionWaiter{kind: kind, ready: make(chan struct{})}
	t.mu.Lock()
	t.waiting = append(t.waiting, waiter)
	for {
		if t.mayEnterLocked(waiter) {
			t.dropLocked(waiter)
			switch kind {
			case worktreeAdmissionExclusive:
				t.isAdding = true
			case worktreeAdmissionRemoval:
				t.isRemoving = true
			default:
				t.fetches++
			}
			if len(t.waiting) > 0 {
				// A waiter behind this one that may run beside it can enter now.
				t.announceLocked()
			}
			t.mu.Unlock()
			return isWaited, nil
		}
		if waiter.isReady {
			// Woken, but something entered first that keeps it out.
			waiter.ready, waiter.isReady = make(chan struct{}), false
		}
		ready := waiter.ready
		t.mu.Unlock()
		isWaited = true
		select {
		case <-ready:
		case <-ctx.Done():
			t.mu.Lock()
			t.dropLocked(waiter)
			t.announceLocked()
			t.mu.Unlock()
			return isWaited, ctx.Err()
		}
		t.mu.Lock()
	}
}

// mayEnterLocked reports whether waiter may enter now: nothing running keeps
// it out, and every waiter that arrived before it may run beside it.
func (t *admissionTurn) mayEnterLocked(waiter *admissionWaiter) bool {
	switch waiter.kind {
	case worktreeAdmissionExclusive:
		if t.isAdding || t.isRemoving || t.fetches > 0 {
			return false
		}
	case worktreeAdmissionRemoval:
		if t.isAdding || t.isRemoving {
			return false
		}
	default:
		if t.isAdding {
			return false
		}
	}
	for _, earlier := range t.waiting {
		if earlier == waiter {
			return true
		}
		if !worktreeAdmissionKindsShare(earlier.kind, waiter.kind) {
			return false
		}
	}
	return true
}

// dropLocked takes waiter out of the waiting.
func (t *admissionTurn) dropLocked(waiter *admissionWaiter) {
	for index, each := range t.waiting {
		if each == waiter {
			t.waiting = append(t.waiting[:index], t.waiting[index+1:]...)
			return
		}
	}
}

// worktreeAdmissionKindsShare reports whether invocations of the two kinds
// may run beside each other: fetches beside fetches and removals, nothing
// beside an add or prune, and no two removals.
func worktreeAdmissionKindsShare(one, other worktreeAdmissionKind) bool {
	if one == worktreeAdmissionExclusive || other == worktreeAdmissionExclusive {
		return false
	}
	return one != worktreeAdmissionRemoval || other != worktreeAdmissionRemoval
}

// leave gives the turn back.
func (t *admissionTurn) leave(kind worktreeAdmissionKind) {
	t.mu.Lock()
	defer t.mu.Unlock()
	switch kind {
	case worktreeAdmissionExclusive:
		t.isAdding = false
	case worktreeAdmissionRemoval:
		t.isRemoving = false
	default:
		t.fetches--
	}
	t.announceLocked()
}

// announceLocked wakes the waiters that may enter now, each once.
func (t *admissionTurn) announceLocked() {
	for _, each := range t.waiting {
		if !each.isReady && t.mayEnterLocked(each) {
			close(each.ready)
			each.isReady = true
		}
	}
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
// worktree add or prune alone, a fetch beside other fetches and removals, a
// worktree removal beside fetches alone, anything else not at all.
func resolveWorktreeAdmissionKind(args []string) worktreeAdmissionKind {
	switch {
	case len(args) > 1 && args[0] == worktreeAdmissionWorktreeCommand &&
		(args[1] == worktreeAdmissionAddSubcommand || args[1] == worktreeAdmissionPruneSubcommand):
		return worktreeAdmissionExclusive
	case len(args) > 1 && args[0] == worktreeAdmissionWorktreeCommand && args[1] == worktreeAdmissionRemoveSubcommand:
		return worktreeAdmissionRemoval
	case len(args) > 0 && args[0] == gitFetchCommandName:
		return worktreeAdmissionShared
	}
	return worktreeAdmissionNone
}
