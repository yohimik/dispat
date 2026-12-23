// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

// How one coordination remote is reached.
//
// Git draws the line this follows: `git clone /path` takes local shortcuts and
// `git clone file:///path` speaks the Git transport. A mailbox endpoint that
// is an absolute path to a bare repository this process can open is read and
// written in that repository directly (local_remote.go); every other remote,
// a file:// URL included, goes through the Git transport exactly as before.
// The choice is made once per remote and handle, and logged once; a local
// remote still hands an operation to the transport when the repository is set
// up so that the transport would have treated it differently.

import (
	"context"
	"sync"
	"time"
)

// remoteRefsx is one remote's mailbox operations, with the remote fixed. The
// LocalGitx methods validate their arguments and hand them here, so both
// strategies answer one contract (see transport.go) from the same input.
type remoteRefsx interface {
	listHeads(ctx context.Context, pattern string) ([]RemoteHead, error)
	// listHeadsExact lists the full refs asked for the way `ls-remote` does,
	// which can include refs that merely end in one of them.
	listHeadsExact(ctx context.Context, refs []string) ([]RemoteHead, error)
	pushAtomic(ctx context.Context, updates []leasedRefUpdate) error
	pushLeased(ctx context.Context, update leasedRefUpdate) error
	// deleteLeased closes the leased refs, refs[i] being the full ref of
	// leases[i], and answers an outcome for each.
	deleteLeased(ctx context.Context, leases []BranchLease, refs []string) ([]BranchOutcome, error)
	// fetchRefs sets this checkout's transport ref of each branch, refs[i]
	// being the full ref of branches[i], to the remote's object.
	fetchRefs(ctx context.Context, branches, refs []string) error
}

// gitTransportRemote reaches a remote through the Git transport.
type gitTransportRemote struct {
	git    *LocalGitx
	remote string
}

func (t gitTransportRemote) listHeads(ctx context.Context, pattern string) ([]RemoteHead, error) {
	return t.git.listRemoteHeadsOverTransport(ctx, t.remote, pattern)
}

func (t gitTransportRemote) listHeadsExact(ctx context.Context, refs []string) ([]RemoteHead, error) {
	return t.git.listRemoteHeadsExactOverTransport(ctx, t.remote, refs)
}

func (t gitTransportRemote) pushAtomic(ctx context.Context, updates []leasedRefUpdate) error {
	return t.git.pushAtomicOverTransport(ctx, t.remote, updates)
}

func (t gitTransportRemote) pushLeased(ctx context.Context, update leasedRefUpdate) error {
	return t.git.pushLeasedOverTransport(ctx, t.remote, update)
}

func (t gitTransportRemote) deleteLeased(ctx context.Context, leases []BranchLease, refs []string) ([]BranchOutcome, error) {
	return t.git.deleteLeasedOverTransport(ctx, t.remote, leases, refs), nil
}

func (t gitTransportRemote) fetchRefs(ctx context.Context, branches, refs []string) error {
	return t.git.fetchRefsOverTransport(ctx, t.remote, branches, refs)
}

// localRemoteRegistry keeps, per remote, what this handle judged it to be.
// The LocalGitx it belongs to owns it.
type localRemoteRegistry struct {
	mu sync.Mutex
	// remotes holds, per remote, a local repository or nil for a remote
	// judged to be reached through the transport, and until when.
	remotes map[string]localRemoteJudgement
}

// resolveRemote answers the strategy for remote. A remote that is no
// absolute path is never judged: nothing about it could be local.
func (c *LocalGitx) resolveRemote(ctx context.Context, remote string) remoteRefsx {
	transport := gitTransportRemote{git: c, remote: remote}
	if !isLocalRemotePath(remote) {
		return transport
	}
	c.localRemotes.mu.Lock()
	defer c.localRemotes.mu.Unlock()
	judged, isJudged := c.localRemotes.remotes[remote]
	if isJudged && (judged.expires.IsZero() || time.Now().Before(judged.expires)) {
		return selectRemoteStrategy(judged.local, transport)
	}
	judgement, isKept := judgeLocalRemote(ctx, c, remote)
	if isKept {
		if c.localRemotes.remotes == nil {
			c.localRemotes.remotes = make(map[string]localRemoteJudgement)
		}
		c.localRemotes.remotes[remote] = judgement
	}
	return selectRemoteStrategy(judgement.local, transport)
}

func selectRemoteStrategy(local *localRepositoryRemote, transport gitTransportRemote) remoteRefsx {
	if local == nil {
		return transport
	}
	return local
}

// CloseLocalRemotes ends the helper processes of every local remote this
// handle opened. The next operation on one starts them again. The owner of a
// long-lived handle calls it when it is done with the handle; the helpers
// also end on their own after a short idle time.
func (c *LocalGitx) CloseLocalRemotes() {
	c.localRemotes.mu.Lock()
	remotes := make([]*localRepositoryRemote, 0, len(c.localRemotes.remotes))
	for _, judged := range c.localRemotes.remotes {
		if judged.local != nil {
			remotes = append(remotes, judged.local)
		}
	}
	c.localRemotes.mu.Unlock()
	for _, local := range remotes {
		local.close()
	}
}
