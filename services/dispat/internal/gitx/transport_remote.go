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
)

// remoteRefsx is one remote's mailbox operations, with the remote fixed. The
// LocalGitx methods validate their arguments and hand them here, so both
// strategies answer one contract (see transport.go) from the same input.
type remoteRefsx interface {
	listHeads(ctx context.Context, pattern string) ([]RemoteHead, error)
	// listHeadsExact lists the full refs asked for the way `ls-remote` does,
	// which can include refs that merely end in one of them.
	listHeadsExact(ctx context.Context, refs []string) ([]RemoteHead, error)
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

// localRemoteRegistry keeps, per remote, what this handle judged it to be.
// The LocalGitx it belongs to owns it.
type localRemoteRegistry struct {
	mu sync.Mutex
	// remotes holds a local repository, or nil for a remote judged to be
	// reached through the transport.
	remotes map[string]*localRepositoryRemote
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
	if local, isJudged := c.localRemotes.remotes[remote]; isJudged {
		return selectRemoteStrategy(local, transport)
	}
	local := judgeLocalRemote(ctx, c, remote)
	if c.localRemotes.remotes == nil {
		c.localRemotes.remotes = make(map[string]*localRepositoryRemote)
	}
	c.localRemotes.remotes[remote] = local
	return selectRemoteStrategy(local, transport)
}

func selectRemoteStrategy(local *localRepositoryRemote, transport gitTransportRemote) remoteRefsx {
	if local == nil {
		return transport
	}
	return local
}
