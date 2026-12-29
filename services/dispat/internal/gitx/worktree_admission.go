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
	"github.com/yohimik/dispat/services/dispat/internal/fsx"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	worktreeAdmissionWorktreeCommand  = "worktree"
	worktreeAdmissionAddSubcommand    = "add"
	worktreeAdmissionPruneSubcommand  = "prune"
	worktreeAdmissionRemoveSubcommand = "remove"
	// worktreeAdmissionGarbageCommand is a node's idle compaction of its
	// cache, which lists the worktrees as a fetch does.
	worktreeAdmissionGarbageCommand = "gc"
	// worktreeAdmissionLockFileName is the file in a repository's common git
	// folder whose advisory lock orders the processes that use it.
	worktreeAdmissionLockFileName = "dispat-worktree-admission.lock"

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
	// worktreeAdmissionOrdersAll is what the lock file orders against other
	// processes.
	worktreeAdmissionOrdersAll  = "worktree adds, prunes, removals and gc against fetches and each other"
	worktreeAdmissionWaitedText = "the git invocation waited for its turn in the repository: a worktree add, " +
		"prune, removal or gc waits for every other git invocation that takes a turn, and a fetch waits for " +
		"a worktree add, prune, removal or gc"
	worktreeAdmissionUnlockFailedText = "the lock file of the repository's worktree order could not be given " +
		"back cleanly"
	worktreeAdmissionStoppedText = "the git invocation stopped waiting for its turn in the repository"
	// worktreeAdmissionRefusedFormat is the answer of a removal whose wait for
	// its turn reached the bound.
	worktreeAdmissionRefusedFormat = "not run: the worktree removal waited %s for its turn in the repository: %w"
	worktreeAdmissionTurnLogKey    = "turn"
	worktreeAdmissionCommandLogKey = "command"
	worktreeAdmissionWaitLogKey    = "waited"
	worktreeAdmissionRepoLogKey    = "repository"
	worktreeAdmissionTurnProcess   = "process"
	worktreeAdmissionTurnFile      = "lock file"

	// worktreeAdmissionCommandSeparator joins a command and its subcommand in
	// the name a wait is logged under.
	worktreeAdmissionCommandSeparator = " "
)

// worktreeAdmissionKind is what one git invocation is to the admission.
type worktreeAdmissionKind int

const (
	worktreeAdmissionNone worktreeAdmissionKind = iota
	// worktreeAdmissionShared is a fetch's: beside other fetches.
	worktreeAdmissionShared
	// worktreeAdmissionRemoval is a worktree removal's: alone, as an add's,
	// but for a bounded time only.
	worktreeAdmissionRemoval
	// worktreeAdmissionExclusive is a worktree add's or prune's, or a
	// garbage collection's: alone.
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
// runs beside an add whose record is still being written. So does a garbage
// collection, a node's compaction of its idle cache: it walks every
// worktree's HEAD as a fetch does, and a removal fails it the same way.
//
// A removal takes the turn alone as well. `git worktree remove` deletes the
// worktree's record and then the repository's worktrees folder once it is
// empty. Every command that lists the worktrees reads each record's
// `commondir` and resolves the path through the record, and dies when the
// record or the folder went away in between ("Invalid path
// '.git/worktrees'", "Invalid path '.git/worktrees/<name>'", "failed to read
// .../commondir"). A fetch lists them in its connectivity check, so a reply
// fetched while the checkout of the task that had just finished on the first
// node was removed was lost and the run interrupted; a removal beside another
// one fails the same way; and an add that had just made the worktrees folder
// fails to make its own record in it. A node removes the checkout of the task
// it finished while it adds the checkout of the next one, and removes the
// checkouts of tasks that finish together at once. A removal waits for its
// turn for worktreeAdmissionRemovalWaitBound at most, since it is often made
// on a context nothing cancels; one that did not get it is not run and fails.
// Only a removal after a slot was returned lets other work pass until
// its close window. A replacement checkout, a retry of the same attempt,
// and a preview all wait for cleanup, so their removals keep their place
// from the start.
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
// same, shared by a fetch and exclusive for a worktree add, prune or removal.
// It is taken only after the in-process turn, so a process never holds the
// file lock exclusively while one of its own fetches waits for it. The file
// lock gives no preference to the order of arrival, as the in-process turn
// does: it is asked for every few milliseconds, so a worktree add or removal
// in one process waits for as long as fetches in others keep a shared lock on
// the file without a moment's break.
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

// RemovalOrder states whether a caller still needs its removal to finish.
type RemovalOrder uint8

const (
	// RemovalInOrder waits behind earlier work and holds later arrivals.
	RemovalInOrder RemovalOrder = iota
	// RemovalBeforeRetry clears a failed checkout before materialization.
	RemovalBeforeRetry
	// RemovalOfDiscard clears an earlier claim before the same attempt.
	RemovalOfDiscard
	// RemovalOfHistory runs before preview returns.
	RemovalOfHistory
	// RemovalAfterSlot may yield until the close window of its bound.
	RemovalAfterSlot
)

type removalOrderKey struct{}

// WithRemovalOrder carries a worktree removal's order through the common
// Git runner. Only cleanup after a slot release may opt into giving way.
func WithRemovalOrder(ctx context.Context, order RemovalOrder) context.Context {
	return context.WithValue(ctx, removalOrderKey{}, order)
}

// worktreeAdmissionRemovalWaitBound bounds how long a worktree removal waits
// for its turn: a removal is often made on a context that is never cancelled
// (a task checkout's cleanup), and a removal that could not have its turn is
// reported as not removed, which the cleanup that follows it handles, rather
// than run beside what it must not. A variable so a test can shorten it.
var worktreeAdmissionRemovalWaitBound = time.Minute

// worktreeAdmissionRemovalCloseWindow is the final part of a background
// removal's wait. Until then other invocations may pass it. Each closing
// removal can delay a fetch by one window. Behind a fetch that outlasts
// the bound, overlapping windows can keep fetches and adds waiting until
// that fetch ends. The old order did so from the first removal.
// Tests shorten the window together with the bound.
var worktreeAdmissionRemovalCloseWindow = 5 * time.Second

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
	waitCtx, started := ctx, time.Now()
	var passUntil time.Time
	if kind == worktreeAdmissionRemoval {
		var stop context.CancelFunc
		waitCtx, stop = context.WithTimeout(ctx, worktreeAdmissionRemovalWaitBound)
		defer stop()
		if ctx.Value(removalOrderKey{}) == RemovalAfterSlot {
			passUntil = started.Add(worktreeAdmissionRemovalWaitBound - worktreeAdmissionRemovalCloseWindow)
		}
	}
	common, isResolved := a.resolveCommonDir(dir)
	request := worktreeAdmissionRequest{turn: a.repository(common), file: worktreeAdmissionFileTurn{common: common,
		kind: kind, command: formatWorktreeAdmissionCommand(args)}, started: started}
	var retry removalLockRetry
	defer retry.close()
	for isFileRetried := false; ; isFileRetried = true {
		isWaited, err := request.turn.enter(waitCtx, kind, passUntil)
		if err != nil {
			request.traceStopped(log, err, worktreeAdmissionTurnProcess)
			return func() {}, refusedAdmission(ctx, kind, err)
		}
		if isWaited && !isFileRetried {
			request.traceWaited(log, worktreeAdmissionTurnProcess)
		}
		leaveTurn := func() { request.turn.leave(kind) }
		if !isResolved {
			return leaveTurn, nil
		}
		if !time.Now().Before(passUntil) {
			retry.close()
			leaveFile, err := a.lockFile(waitCtx, request.file, log)
			if err != nil {
				leaveTurn()
				return func() {}, refusedAdmission(ctx, kind, err)
			}
			return joinWorktreeAdmissionLeaves(leaveFile, leaveTurn), nil
		}
		// A removal that may still be passed takes the lock file only where
		// no other process holds it, and otherwise gives its turn back while
		// it waits, so this process's fetches go on beside the other's.
		if leaveFile, isTaken := a.tryLockFile(&retry, request.file, log); isTaken {
			if isFileRetried {
				request.traceWaited(log, worktreeAdmissionTurnFile)
			}
			return joinWorktreeAdmissionLeaves(leaveFile, leaveTurn), nil
		}
		leaveTurn()
		if err := awaitWorktreeAdmissionRetry(waitCtx); err != nil {
			request.traceStopped(log, err, worktreeAdmissionTurnFile)
			return func() {}, refusedAdmission(ctx, kind, err)
		}
	}
}

// worktreeAdmissionRequest is one invocation asking for its turn: the
// repository's in-process turn, its lock file and when it started asking.
type worktreeAdmissionRequest struct {
	turn    *admissionTurn
	file    worktreeAdmissionFileTurn
	started time.Time
}

// traceWaited says at trace level that the invocation waited for turn, and
// how long.
func (r worktreeAdmissionRequest) traceWaited(log zerolog.Logger, turn string) {
	if log := gitLogger(log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
		log.Trace(worktreeAdmissionWaitedText,
			logger.Str(worktreeAdmissionRepoLogKey, r.file.common),
			logger.Str(worktreeAdmissionTurnLogKey, turn),
			logger.Str(worktreeAdmissionCommandLogKey, r.file.command),
			logger.Duration(worktreeAdmissionWaitLogKey, time.Since(r.started)),
		)
	}
}

// traceStopped says at trace level that the invocation stopped waiting for
// turn, and why.
func (r worktreeAdmissionRequest) traceStopped(log zerolog.Logger, err error, turn string) {
	if log := gitLogger(log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
		log.Trace(worktreeAdmissionStoppedText,
			logger.Err(err),
			logger.Str(worktreeAdmissionRepoLogKey, r.file.common),
			logger.Str(worktreeAdmissionTurnLogKey, turn),
			logger.Str(worktreeAdmissionCommandLogKey, r.file.command),
			logger.Duration(worktreeAdmissionWaitLogKey, time.Since(r.started)),
		)
	}
}

// joinWorktreeAdmissionLeaves gives the lock file back, then the turn.
func joinWorktreeAdmissionLeaves(leaveFile, leaveTurn func()) func() {
	return func() {
		leaveFile()
		leaveTurn()
	}
}

// awaitWorktreeAdmissionRetry waits for the next attempt at another
// process's lock file, or answers why ctx ended first.
func awaitWorktreeAdmissionRetry(ctx context.Context) error {
	retry := time.NewTimer(worktreeAdmissionLockRetryDelay)
	defer retry.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-retry.C:
		return nil
	}
}

// refusedAdmission answers why an invocation of kind was not admitted: a
// removal whose own wait reached its bound, while ctx goes on, says so.
func refusedAdmission(ctx context.Context, kind worktreeAdmissionKind, err error) error {
	if kind == worktreeAdmissionRemoval && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf(worktreeAdmissionRefusedFormat, worktreeAdmissionRemovalWaitBound, err)
	}
	return err
}

// worktreeAdmissionFileTurn is one invocation's turn on the lock file of a
// repository's common folder.
type worktreeAdmissionFileTurn struct {
	common  string
	kind    worktreeAdmissionKind
	command string
}

// lockFile takes the lock file of a repository's common folder as an
// invocation of turn.kind takes it, shared for a fetch and exclusive for
// anything else, and answers how to give it back. A file that cannot be
// locked keeps the in-process order alone; a wait that ctx ended answers why.
func (a *worktreeAdmission) lockFile(ctx context.Context, turn worktreeAdmissionFileTurn,
	log zerolog.Logger) (func(), error) {
	locked := time.Now()
	path := filepath.Join(turn.common, worktreeAdmissionLockFileName)
	file, isWaited, err := lockWorktreeAdmissionFile(ctx, path, turn.kind != worktreeAdmissionShared)
	if err != nil {
		if ctx.Err() != nil {
			if log := gitLogger(log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
				log.Trace(worktreeAdmissionStoppedText,
					logger.Err(ctx.Err()),
					logger.Str(worktreeAdmissionRepoLogKey, turn.common),
					logger.Str(worktreeAdmissionTurnLogKey, worktreeAdmissionTurnFile),
					logger.Str(worktreeAdmissionCommandLogKey, turn.command),
					logger.Duration(worktreeAdmissionWaitLogKey, time.Since(locked)),
				)
			}
			return func() {}, ctx.Err()
		}
		a.warnUnlocked(path, turn, err, log)
		return func() {}, nil
	}
	if isWaited {
		if log := gitLogger(log, logger.LevelTrace); log.IsEnabled(logger.LevelTrace) {
			log.Trace(worktreeAdmissionWaitedText,
				logger.Str(worktreeAdmissionRepoLogKey, turn.common),
				logger.Str(worktreeAdmissionTurnLogKey, worktreeAdmissionTurnFile),
				logger.Str(worktreeAdmissionCommandLogKey, turn.command),
				logger.Duration(worktreeAdmissionWaitLogKey, time.Since(locked)),
			)
		}
	}
	return releaseWorktreeAdmissionFile(file, turn, log), nil
}

// warnUnlocked says, once per file, that the lock file at path could not be
// locked and what that leaves unordered.
func (a *worktreeAdmission) warnUnlocked(path string, turn worktreeAdmissionFileTurn, err error, log zerolog.Logger) {
	if _, isSaid := a.unlocked.LoadOrStore(path, true); !isSaid {
		if log := gitLogger(log, logger.LevelWarn); log.IsEnabled(logger.LevelWarn) {
			log.Warn(worktreeAdmissionUnlockedText,
				logger.Err(err),
				logger.Str(worktreeAdmissionRepoLogKey, turn.common),
				logger.Str(worktreeAdmissionFileLogKey, worktreeAdmissionLockFileName),
				logger.Str(worktreeAdmissionOrdersLogKey, worktreeAdmissionOrdersAll),
			)
		}
	}
}

// releaseWorktreeAdmissionFile answers how to give a taken lock file back.
func releaseWorktreeAdmissionFile(file *os.File, turn worktreeAdmissionFileTurn, log zerolog.Logger) func() {
	return func() {
		if err := unlockWorktreeAdmissionFile(file); err != nil {
			// The lock is dropped with the handle, or with the process at the
			// latest, so a failed unlock costs another process a wait at most.
			if log := gitLogger(log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
				log.Debug(worktreeAdmissionUnlockFailedText,
					logger.Err(err),
					logger.Str(worktreeAdmissionRepoLogKey, turn.common),
				)
			}
		}
	}
}

// A passable removal owns one open handle while it retries. It holds no
// lock between tries. A successful try transfers the handle to the leave
// function. Cancellation or entering the close window closes it here.
type removalLockRetry struct {
	file *os.File
}

func (r *removalLockRetry) close() {
	if r.file != nil {
		_ = r.file.Close()
		r.file = nil
	}
}

func (r *removalLockRetry) try(path string) (bool, error) {
	if r.file == nil {
		file, err := fsx.OpenLockFile(path, worktreeAdmissionLockFileMode)
		if err != nil {
			return false, err
		}
		r.file = file
	}
	return tryLockWorktreeAdmissionFile(r.file, true)
}

// tryLockFile returns false only while another holder is in the way.
// As for lockFile, an unsupported lock leaves the process order alone.
func (a *worktreeAdmission) tryLockFile(retry *removalLockRetry, turn worktreeAdmissionFileTurn, log zerolog.Logger) (func(), bool) {
	path := filepath.Join(turn.common, worktreeAdmissionLockFileName)
	isTaken, err := retry.try(path)
	if err != nil {
		a.warnUnlocked(path, turn, err, log)
		return func() {}, true
	}
	if !isTaken {
		return nil, false
	}
	file := retry.file
	retry.file = nil
	return releaseWorktreeAdmissionFile(file, turn, log), true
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
// it, and a worktree add, prune or removal takes it alone. Waiters are
// admitted in the order they arrived: one enters once nothing running keeps
// it out and no earlier waiter that it may not run beside is still waiting,
// so it only ever passes waiters it may run beside, and a removal that may
// still be passed (worktreeAdmissionRemovalCloseWindow), which gives way to
// every other waiter.
// A waiter therefore waits for what was running or waiting when it arrived,
// and for nothing that arrives after it, except a removal, which waits for
// what arrives before its close window: adds, removals and fetches each get
// their turn however busy the others keep the repository.
// A waiter leaves when its context ends. A change of the turn wakes only the
// waiters that may enter after it, so a waiter is woken about once for its
// entry rather than at every entry and leave.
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
// and isReady set, once it may enter; it looks again then. isPassable marks
// a removal whose close window has not opened: every other waiter passes it.
type admissionWaiter struct {
	kind       worktreeAdmissionKind
	ready      chan struct{}
	isReady    bool
	isPassable bool
}

func newAdmissionTurn() *admissionTurn {
	return &admissionTurn{}
}

// enter takes the turn as an invocation of kind takes it, and answers
// whether it had to wait for it. A removal may be passed by fetches until
// passUntil, and keeps its place behind it.
func (t *admissionTurn) enter(ctx context.Context, kind worktreeAdmissionKind,
	passUntil time.Time) (isWaited bool, err error) {
	waiter := &admissionWaiter{kind: kind, ready: make(chan struct{})}
	var closing <-chan time.Time
	if kind == worktreeAdmissionRemoval {
		if pass := time.Until(passUntil); pass > 0 {
			window := time.NewTimer(pass)
			defer window.Stop()
			waiter.isPassable, closing = true, window.C
		}
	}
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
		case <-closing:
			// Fetches that arrive from now on wait behind the removal; the
			// ones that passed it run out first.
			closing = nil
			t.mu.Lock()
			waiter.isPassable = false
			t.mu.Unlock()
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
// it out, and every waiter that arrived before it may run beside it or is a
// removal that may still be passed; such a removal enters only where no other
// invocation waits.
func (t *admissionTurn) mayEnterLocked(waiter *admissionWaiter) bool {
	switch waiter.kind {
	case worktreeAdmissionExclusive, worktreeAdmissionRemoval:
		if t.isAdding || t.isRemoving || t.fetches > 0 {
			return false
		}
	default:
		if t.isAdding || t.isRemoving {
			return false
		}
	}
	if waiter.isPassable {
		// It gives way to every other invocation that waits for the turn.
		for _, other := range t.waiting {
			if other != waiter && !other.isPassable {
				return false
			}
		}
		return true
	}
	for _, earlier := range t.waiting {
		if earlier == waiter {
			return true
		}
		if earlier.isPassable {
			continue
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
// may run beside each other: fetches beside fetches, and nothing beside a
// worktree add, prune or removal.
func worktreeAdmissionKindsShare(one, other worktreeAdmissionKind) bool {
	return one == worktreeAdmissionShared && other == worktreeAdmissionShared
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
// worktree add or prune, or a garbage collection, alone, a worktree removal
// alone for a bounded time, a fetch beside other fetches, anything else not
// at all.
func resolveWorktreeAdmissionKind(args []string) worktreeAdmissionKind {
	switch {
	case len(args) > 1 && args[0] == worktreeAdmissionWorktreeCommand &&
		(args[1] == worktreeAdmissionAddSubcommand || args[1] == worktreeAdmissionPruneSubcommand),
		len(args) > 0 && args[0] == worktreeAdmissionGarbageCommand:
		return worktreeAdmissionExclusive
	case len(args) > 1 && args[0] == worktreeAdmissionWorktreeCommand && args[1] == worktreeAdmissionRemoveSubcommand:
		return worktreeAdmissionRemoval
	case len(args) > 0 && args[0] == gitFetchCommandName:
		return worktreeAdmissionShared
	}
	return worktreeAdmissionNone
}

// formatWorktreeAdmissionCommand names the git command of an invocation that
// takes a turn, as its wait is logged: `fetch`, or `worktree` and its
// subcommand.
func formatWorktreeAdmissionCommand(args []string) string {
	if len(args) > 1 && args[0] == worktreeAdmissionWorktreeCommand {
		return args[0] + worktreeAdmissionCommandSeparator + args[1]
	}
	return args[0]
}
