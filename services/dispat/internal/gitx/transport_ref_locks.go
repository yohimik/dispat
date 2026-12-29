// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// The ref locks a fetch leaves behind.
//
// git takes `<ref>.lock` beside each ref it updates and removes it when the
// update ends, normally also when it is ended by SIGTERM. A fetch ended while
// it holds the lock of a ref can still leave that lock: always when it is
// killed (SIGKILL, and every end on Windows, where a process is terminated
// rather than signalled), and now and then when it is terminated. git then
// refuses that ref ("cannot lock ref ... File exists"), every later fetch of
// it fails the same way, and nothing removes the file.
//
// A fetch this process ended therefore removes the locks it left: only those
// of the refs it was asked to update, only regular files, and only ones made
// no earlier than refLockClockTolerance before it started. The transport refs
// of one repository have one writer at a time in this process (the execution
// mailbox serializes them), and no two processes fetch one coordination
// branch into one repository, so a lock of those refs made while the ended
// fetch ran is that fetch's own.
//
// A lock some other ended process left, a node killed mid-fetch above all, is
// removed by the node that owns the store, once the lock is old enough that no
// running git can still hold it (RemoveAbandonedRefLocks).
//
// Every lock path is built from a name that validRefName accepts, which
// refuses every "..", so no joined name climbs out of the transport
// namespace; the names it lets through that git would refuse ("-x", "./x")
// stay inside it too. The folder a lock is in is then resolved, symbolic
// links and all, and has to lie inside the namespace, so no link in the
// store makes either rule remove a file anywhere else. Both rules know the
// files backend only: a reftable repository has no lock per ref, and
// InitBareStore makes a new node cache a files one.

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/yohimik/kit/pkg/logger"
)

const (
	// refLockSuffix is what git appends to a ref's file to lock it.
	refLockSuffix = ".lock"
	// packedRefsLockName is the lock of a repository's packed-refs file,
	// which every ref deletion and every packing of refs takes.
	packedRefsLockName = "packed-refs.lock"
	// packedRefsRefName names the packed-refs lock among the ref names a
	// removal answers.
	packedRefsRefName = "packed-refs"
	// packedRefsRewriteName is the file git writes the new packed-refs into
	// while it holds the packed-refs lock, and creates only if it is not
	// there: a rewrite killed midway leaves it, and every later rewrite fails
	// on it until it is removed.
	packedRefsRewriteName = "packed-refs.new"
	// refLockClockTolerance widens "made after the fetch started" for file
	// systems that keep modification times to the second, where a lock made
	// just after the start can carry a time just before it.
	refLockClockTolerance = time.Second
	// refLockCleanupTimeout bounds the one git call that finds the
	// repository's ref folder once the fetch's own context has ended.
	refLockCleanupTimeout = 10 * time.Second

	refLockEndedRemovedMessage      = "a fetch this process ended left the lock of a transport ref; the lock was removed"
	refLockEndedKeptMessage         = "a fetch this process ended found an older lock of a transport ref and left it"
	refLockEndedUnresolvedMessage   = "a fetch this process ended could not look for the ref locks it may have left"
	refLockEndedRemoveFailedMessage = "a fetch this process ended left the lock of a transport ref, which could " +
		"not be removed"
	refLockAbandonedRemovedMessage = "a ref lock an ended process left in a node's cache was removed"
	refLockRefusedFormat           = "gitx: coordination branch %q has no lock git could have made: %w"
	refLockOutsideFormat           = "gitx: coordination branch %q: its lock folder %s lies outside %s"
	refLockResolveFailedFormat     = "gitx: resolving the ref folder of %s: %w"
	refLockRemoveFailedFormat      = "gitx: removing the abandoned ref lock %s: %w"
	refLockListFailedFormat        = "gitx: listing the ref locks of %s: %w"
	refLockRefField                = "ref"
	refLockPathField               = "lock"
	refLockMadeField               = "made"
)

// joinRefLockPath is the lock file git makes to update ref in the
// repository whose refs are in dir.
func joinRefLockPath(dir, ref string) string {
	return filepath.Join(dir, filepath.FromSlash(ref)) + refLockSuffix
}

// transportRefLock is one transport ref's lock file.
type transportRefLock struct {
	ref  string
	path string
}

// resolveTransportRefLocks answers the lock files of branches' transport
// refs in the repository whose refs are in dir. A name validRefName refuses,
// or one whose lock folder resolves outside the transport namespace, refuses
// the whole list, so a caller removes nothing when any name is wrong. A lock
// whose folder is not there is no lock and is left out.
func resolveTransportRefLocks(dir string, branches []string) ([]transportRefLock, error) {
	refs := make([]string, 0, len(branches))
	for _, branch := range branches {
		ref := TransportRefPrefix + branch
		if err := validRefName(ref); err != nil {
			return nil, fmt.Errorf(refLockRefusedFormat, branch, err)
		}
		refs = append(refs, ref)
	}
	root, err := filepath.EvalSymlinks(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf(refLockResolveFailedFormat, dir, err)
	}
	namespace := filepath.Join(root, filepath.FromSlash(TransportRefPrefix))
	locks := make([]transportRefLock, 0, len(refs))
	for i, ref := range refs {
		lock := joinRefLockPath(root, ref)
		isPresent, isInNamespace := isFolderInside(namespace, filepath.Dir(lock))
		if !isPresent {
			continue
		}
		if !isInNamespace {
			return nil, fmt.Errorf(refLockOutsideFormat, branches[i], filepath.Dir(lock), namespace)
		}
		locks = append(locks, transportRefLock{ref: ref, path: lock})
	}
	return locks, nil
}

// isFolderInside resolves folder, symbolic links and all, and reports
// whether it is there and whether it is namespace or lies inside it.
// namespace is taken as given: a namespace that is itself a link resolves
// elsewhere, and nothing found through it is inside.
func isFolderInside(namespace, folder string) (isPresent, isInside bool) {
	resolved, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return false, false
	}
	rel, err := filepath.Rel(namespace, resolved)
	return true, err == nil && filepath.IsLocal(rel)
}

// findRegularFileTime answers when the regular file at path was last
// modified, and false for anything else: a missing file, a folder, a
// symbolic link.
func findRegularFileTime(path string) (time.Time, bool) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return time.Time{}, false
	}
	return info.ModTime(), true
}

// removeEndedFetchLocks removes the locks of the transport refs of branches
// that a fetch started at started and ended before it finished left behind.
func (c *LocalGitx) removeEndedFetchLocks(ctx context.Context, branches []string, started time.Time) {
	cleanupCtx, stop := detachedCleanup(ctx, refLockCleanupTimeout)
	defer stop()
	// The refs of a linked worktree are its main repository's.
	commonDir, err := c.mutationCommonDir(cleanupCtx)
	if err != nil {
		if log := gitLogger(c.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(refLockEndedUnresolvedMessage,
				logger.Err(err),
				logger.Str(refTransactionDirField, c.Dir),
			)
		}
		return
	}
	locks, err := resolveTransportRefLocks(commonDir, branches)
	if err != nil {
		if log := gitLogger(c.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(refLockEndedUnresolvedMessage,
				logger.Err(err),
				logger.Str(refTransactionDirField, commonDir),
			)
		}
		return
	}
	notBefore := started.Add(-refLockClockTolerance)
	for _, lock := range locks {
		made, ok := findRegularFileTime(lock.path)
		if !ok {
			continue
		}
		if made.Before(notBefore) {
			if log := gitLogger(c.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
				log.Debug(refLockEndedKeptMessage,
					logger.Str(refLockRefField, lock.ref),
					logger.Time(refLockMadeField, made),
				)
			}
			continue
		}
		if err := os.Remove(lock.path); err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				if log := gitLogger(c.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
					log.Debug(refLockEndedRemoveFailedMessage,
						logger.Err(err),
						logger.Str(refLockRefField, lock.ref),
						logger.Str(refLockPathField, lock.path),
					)
				}
			}
			continue
		}
		if log := gitLogger(c.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(refLockEndedRemovedMessage,
				logger.Str(refLockRefField, lock.ref),
				logger.Str(refLockPathField, lock.path),
			)
		}
	}
}

// RefLockSweep is what RemoveAbandonedRefLocks did.
type RefLockSweep struct {
	// Removed names the refs whose lock was removed: "packed-refs" for the
	// packed-refs lock, "packed-refs.new" for what a killed rewrite of the
	// packed refs left.
	Removed []string
	// LastKept is when the youngest file left because it was too young was
	// made, zero when none was.
	LastKept time.Time
}

// RemoveAbandonedRefLocks removes the ref locks of this handle's bare object
// store that were made before madeBefore. With branches named, only the locks
// of their transport refs are looked at; without, every lock of the transport
// namespace, the packed-refs lock and an unfinished packed-refs rewrite are.
// The rewrite goes only while no young packed-refs lock is there, as a live
// git owns it then. A name validRefName refuses refuses the call and removes
// nothing. Only regular files are removed.
//
// It is for the node that owns the store: only that node may say that no
// running git still holds a lock it did not make, and only of a lock older
// than any git holds one. Nothing is started unless a lock is there, so a
// caller may ask after every failed fetch.
func (c *LocalGitx) RemoveAbandonedRefLocks(ctx context.Context, branches []string,
	madeBefore time.Time) (RefLockSweep, error) {
	locks, err := c.listRefLocks(branches)
	if err != nil || len(locks) == 0 {
		return RefLockSweep{}, err
	}
	var sweep RefLockSweep
	var abandoned []transportRefLock
	isPackedRefsHeld := false
	var rewrite *transportRefLock
	for _, lock := range locks {
		made, ok := findRegularFileTime(lock.path)
		switch {
		case !ok:
		case lock.ref == packedRefsRewriteName && made.Before(madeBefore):
			rewrite = &lock
		case made.Before(madeBefore):
			abandoned = append(abandoned, lock)
		default:
			isPackedRefsHeld = isPackedRefsHeld || lock.ref == packedRefsRefName
			if made.After(sweep.LastKept) {
				sweep.LastKept = made
			}
		}
	}
	// The rewrite is removed before the lock, so no git takes the lock and
	// finds the rewrite still there.
	if rewrite != nil && !isPackedRefsHeld {
		abandoned = append([]transportRefLock{*rewrite}, abandoned...)
	}
	if len(abandoned) == 0 {
		return sweep, nil
	}
	if err := c.requireBareStore(ctx, "removing abandoned ref locks"); err != nil {
		return sweep, err
	}
	var errs []error
	for _, lock := range abandoned {
		if err := os.Remove(lock.path); err != nil {
			if !errors.Is(err, fs.ErrNotExist) {
				errs = append(errs, fmt.Errorf(refLockRemoveFailedFormat, lock.path, err))
			}
			continue
		}
		if log := gitLogger(c.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(refLockAbandonedRemovedMessage,
				logger.Str(refLockRefField, lock.ref),
				logger.Str(refLockPathField, lock.path),
			)
		}
		sweep.Removed = append(sweep.Removed, lock.ref)
	}
	return sweep, errors.Join(errs...)
}

// listRefLocks answers the candidate files RemoveAbandonedRefLocks looks at:
// the locks of branches' transport refs, or, with no branch named, every
// lock file whose folder resolves inside the transport namespace, the
// packed-refs lock and the packed-refs rewrite.
func (c *LocalGitx) listRefLocks(branches []string) ([]transportRefLock, error) {
	if len(branches) > 0 {
		return resolveTransportRefLocks(c.Dir, branches)
	}
	root, err := filepath.EvalSymlinks(c.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf(refLockResolveFailedFormat, c.Dir, err)
	}
	locks := []transportRefLock{
		{ref: packedRefsRefName, path: filepath.Join(root, packedRefsLockName)},
		{ref: packedRefsRewriteName, path: filepath.Join(root, packedRefsRewriteName)},
	}
	namespace := filepath.Join(root, filepath.FromSlash(TransportRefPrefix))
	err = filepath.WalkDir(namespace, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, refLockSuffix) {
			return nil
		}
		// A link above the namespace (refs itself) is followed by the walk.
		if _, isInNamespace := isFolderInside(namespace, filepath.Dir(path)); !isInNamespace {
			return nil
		}
		rel, err := filepath.Rel(root, strings.TrimSuffix(path, refLockSuffix))
		if err != nil {
			return nil
		}
		// Only a lock git could have made for a ref it accepts is a ref lock.
		if ref := filepath.ToSlash(rel); validRefName(ref) == nil {
			locks = append(locks, transportRefLock{ref: ref, path: path})
		}
		return nil
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf(refLockListFailedFormat, namespace, err)
	}
	return locks, nil
}
