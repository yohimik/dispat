// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import "sync"

const (
	worktreeAdmissionWorktreeCommand = "worktree"
	worktreeAdmissionAddSubcommand   = "add"
	worktreeAdmissionFetchCommand    = "fetch"
)

// worktreeAdmission orders the worktrees this process adds against the
// fetches it makes.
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
// The order is process-wide rather than per repository, because a
// repository's identity is its common git folder and a LocalGitx knows only
// the folder it runs in; a worktree add takes milliseconds, which is all a
// fetch into another repository waits.
type worktreeAdmission struct {
	mu sync.RWMutex
}

// worktreeAdmissions is the one order every LocalGitx of this process keeps.
var worktreeAdmissions worktreeAdmission

// enter waits until one git invocation may start and answers how to leave
// again once it has ended. An invocation that is neither a worktree add nor a
// fetch never waits.
func (a *worktreeAdmission) enter(args []string) (leave func()) {
	switch {
	case isWorktreeAdd(args):
		a.mu.Lock()
		return a.mu.Unlock
	case isFetch(args):
		a.mu.RLock()
		return a.mu.RUnlock
	}
	return func() {}
}

// isWorktreeAdd answers whether an invocation adds a worktree.
func isWorktreeAdd(args []string) bool {
	return len(args) > 1 && args[0] == worktreeAdmissionWorktreeCommand && args[1] == worktreeAdmissionAddSubcommand
}

// isFetch answers whether an invocation fetches into the repository.
func isFetch(args []string) bool {
	return len(args) > 0 && args[0] == worktreeAdmissionFetchCommand
}
