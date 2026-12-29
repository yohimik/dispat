// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// The files one task runs on, and how they stop existing afterwards.
//
// A node materializes the exact object ids its assignment named, each as a
// detached worktree of the cache the objects were fetched into. Detached
// because nothing here is a branch: the state is one commit somebody prepared,
// and a node that checked out a branch would be checking out whatever that
// branch holds now.
//
// The layout is the workspace's own: every repository sits at the path the
// orchestrator said it sits at, relative to one checkout root, so that a
// composed workspace's relative paths mean on the node what they mean at home.
// The root repository is materialized first, because every other path is
// inside it.

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"sync"

	"github.com/rs/zerolog"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	checkoutNotRemovedMessage = "a task checkout was not removed"
	// checkoutRecordsNotPrunedMessage is every worktree removed and only the
	// prune of the records failed: the folders are gone, the records stay.
	checkoutRecordsNotPrunedMessage = "the worktree records of removed task checkouts were not pruned"
	// checkoutPruneFailedMessage says that the prune before a checkout's
	// worktrees are added failed; an add at a folder git still records then
	// fails too.
	checkoutPruneFailedMessage = "the worktree records could not be pruned before the checkout was made"
)

// Checkout is the set of worktrees one task runs in, and the record of what
// has to be taken away again.
type Checkout struct {
	git  *gitx.LocalGitx
	root string
	log  zerolog.Logger
	// added are the folders worktrees were actually created at, newest first,
	// so that removal takes a nested checkout away before the one it sits in.
	added []string
	// prune, when set, is shared by every checkout of one process. A checkout
	// without one prunes after every removal. owned is the folder the
	// process's task folders sit in.
	prune *worktreePrune
	owned string
}

// worktreePrune says whether the worktree records of one process's cache are
// known to be forgotten. A successful `worktree remove` leaves no record, so
// a record outlives its folder only when an earlier process was interrupted
// or when a removal failed and the task folder was then deleted around it:
// the cache is pruned at the first checkout or removal of a process and again
// at the first one after a removal that failed.
type worktreePrune struct {
	mu        sync.Mutex
	isCurrent bool
}

// run prunes the cache unless it is known to hold no stale record. The
// records of folders under owned that an interrupted add left locked are
// forgotten too.
func (p *worktreePrune) run(ctx context.Context, plumbing *gitx.Plumbing, owned string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.isCurrent {
		return
	}
	plumbing.WorktreePruneOwned(ctx, owned)
	p.isCurrent = plumbing.Err() == nil
}

// expire records that a removal failed: its record may outlive the folder.
// It is called once that folder is deleted, so a prune that starts in
// between, and still sees the folder, cannot mark the records current.
func (p *worktreePrune) expire() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.isCurrent = false
}

// NewCheckout opens an empty checkout rooted at one folder.
//
// The folder must not exist yet: git creates the root worktree's folder
// itself, and a folder somebody else made is a folder whose contents nothing
// in this run accounts for.
func NewCheckout(git *gitx.LocalGitx, root string, log zerolog.Logger) *Checkout {
	return &Checkout{git: git, root: root, log: log}
}

// Materialize creates one detached worktree per repository, in the order given.
//
// A checkout with a shared prune prunes first unless the records are known to
// be current: a task folder deleted around a worktree whose removal failed, or
// by the start of a node after an earlier process, leaves a record whose
// folder is gone, and git refuses to add a worktree again at a folder it
// still records. A prune that fails is said and the add goes on.
func (c *Checkout) Materialize(ctx context.Context, repositories []AssignmentRepository) error {
	if c.prune != nil {
		plumbing := gitx.NewPlumbing(c.git)
		c.prune.run(ctx, plumbing, c.owned)
		if err := plumbing.Err(); err != nil {
			if outputLog := executionLogger(c.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
				outputLog.Debug(checkoutPruneFailedMessage,
					logger.Err(err))
			}
		}
	}
	for _, repository := range repositories {
		dir := c.Dir(repository.Path)
		if err := os.MkdirAll(filepath.Dir(dir), 0o755); err != nil {
			return fmt.Errorf("execution: preparing the checkout folder of %s: %w", repository.Name, err)
		}
		plumbing := gitx.NewPlumbing(c.git)
		plumbing.WorktreeAdd(ctx, dir, repository.Snapshot)
		if err := plumbing.Err(); err != nil {
			return fmt.Errorf("execution: materializing %s at %s: %w", repository.Name, repository.Snapshot, err)
		}
		c.added = append([]string{dir}, c.added...)
		if outputLog := executionLogger(c.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug("worktree added",
				logger.Str("repository", repository.Name),
				logger.Str("commit", repository.Snapshot),
				logger.Str("path", repository.Path))
		}
	}
	return nil
}

// Dir is where one repository-relative path sits inside this checkout. The
// path is the workspace's own spelling, with "." and the empty string both
// naming the root.
func (c *Checkout) Dir(parts ...string) string {
	dir := c.root
	for _, part := range parts {
		if part == "" || part == "." {
			continue
		}
		dir = filepath.Join(dir, filepath.FromSlash(part))
	}
	return dir
}

// Remove takes every worktree away again and forgets the administrative
// records left behind.
//
// Forced, because the folders being removed are folders a build wrote into,
// and pruned, because a worktree whose folder is gone is a record the cache
// would otherwise keep for ever. A successful `worktree remove` leaves no
// record, and a failed one skips the prune, so records are left only by an
// interrupted earlier process or by a failed removal whose folder was then
// deleted: the first removal of a process, and the first one after a failure,
// forget them (see worktreePrune). A
// failure is reported and never fatal: the task's result is what the run is
// about, and a folder that could not be removed is disk rather than
// correctness.
//
// It answers why a worktree was not removed, nil when every one was. A
// shared prune is expired by the caller after a failure, once it deleted the
// folder (see expire).
func (c *Checkout) Remove(ctx context.Context) error {
	plumbing := gitx.NewPlumbing(c.git)
	for _, dir := range c.added {
		plumbing.WorktreeRemove(ctx, dir)
	}
	if err := plumbing.Err(); err != nil {
		if outputLog := executionLogger(c.log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn(checkoutNotRemovedMessage,
				logger.Err(err),
				logger.Str("code", CodeTransportRetained),
				logger.Str("category", CategoryTransportCleanup))
		}
		return err
	}
	if c.prune == nil {
		plumbing.WorktreePrune(ctx)
	} else {
		c.prune.run(ctx, plumbing, c.owned)
	}
	if err := plumbing.Err(); err != nil {
		if outputLog := executionLogger(c.log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn(checkoutRecordsNotPrunedMessage,
				logger.Err(err),
				logger.Str("code", CodeTransportRetained),
				logger.Str("category", CategoryTransportCleanup))
		}
		return err
	}
	if outputLog := executionLogger(c.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug("worktrees removed",
			logger.Int("worktrees", len(c.added)))
	}
	return nil
}

// CountStrayWrites is how many tracked files the task changed in one
// repository's checkout.
//
// It is a count rather than a list because the point is that they exist: a
// build that writes into files nobody declared has written somewhere the run
// will not carry, and the number is what makes that visible without putting a
// build's private paths in somebody's log. Untracked files are not counted:
// build products are untracked by definition, and what this asks about is the
// source the task was given. Neither are the declared output roots, whose
// files this run carries on purpose once they are captured.
func (c *Checkout) CountStrayWrites(ctx context.Context, path string, declared []string) int {
	changed, err := (&gitx.LocalGitx{Dir: c.Dir(path), Log: c.log}).CountChangedPaths(ctx, declared)
	if err != nil {
		if outputLog := executionLogger(c.log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn("the task checkout could not be inspected for stray writes",
				logger.Err(err))
		}
		return 0
	}
	return changed
}

// formatTaskFolder names the folder one attempt owns from its exact run and
// task identities. Hashing each identity separately keeps the path bounded
// and stops two distinct package names from collapsing onto one checkout.
// The answer is deterministic so cleanup can find the same attempt's folder.
func formatTaskFolder(run, task string, attempt int) string {
	return "task-" + formatIdentityHash(run) + "-" + formatIdentityHash(task) + "-" + strconv.Itoa(attempt)
}
