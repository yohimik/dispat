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
	"sync/atomic"
	"time"

	"github.com/yohimik/kit/pkg/logger"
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
	// The remotes named otherwise than by a path are never judged, so they
	// wait for no judgement of a path: their transport is logged once.
	// lastURL is a digest of the one met last, so a repeat costs a hash and
	// no lock. reportedURLs are the ones logged, by their redacted form, so
	// no credential is kept and a rotated token is the same remote; the set
	// is bounded and forgotten when full.
	lastURL      atomic.Uint64
	urlMu        sync.Mutex
	reportedURLs map[string]bool
}

// localRemoteReportedURLsCount bounds the URLs a handle remembers as logged.
const localRemoteReportedURLsCount = 64

// FNV-1a, 64 bits, written out so the digest of a URL allocates nothing.
const (
	localRemoteDigestOffset = 14695981039346656037
	localRemoteDigestPrime  = 1099511628211
)

func digestRemote(remote string) uint64 {
	digest := uint64(localRemoteDigestOffset)
	for i := 0; i < len(remote); i++ {
		digest ^= uint64(remote[i])
		digest *= localRemoteDigestPrime
	}
	return digest
}

// reportURL logs once that a remote named by a URL is reached through the
// transport.
func (c *LocalGitx) reportURL(remote string) {
	digest := digestRemote(remote)
	if c.localRemotes.lastURL.Load() == digest {
		return
	}
	redacted := RedactEndpoint(remote)
	r := &c.localRemotes
	r.urlMu.Lock()
	isReported := r.reportedURLs[redacted]
	if !isReported {
		if r.reportedURLs == nil || len(r.reportedURLs) >= localRemoteReportedURLsCount {
			r.reportedURLs = make(map[string]bool)
		}
		r.reportedURLs[redacted] = true
	}
	r.urlMu.Unlock()
	r.lastURL.Store(digest)
	if !isReported {
		if log := gitLogger(c.Log, logger.LevelDebug); log.IsEnabled(logger.LevelDebug) {
			log.Debug(localRemoteJudgedTransportMessage,
				logger.Str(localRemoteRemoteField, redacted),
				logger.Str(localRemoteReasonField, localRemoteNotPathReason),
			)
		}
	}
}

// IsRemoteReadInPlace reports whether this handle reads and writes remote in
// place, as a local repository, rather than through the git transport. It
// judges remote when it was not judged yet.
func (c *LocalGitx) IsRemoteReadInPlace(ctx context.Context, remote string) bool {
	_, isLocal := c.resolveRemote(ctx, remote).(*localRepositoryRemote)
	return isLocal
}

// PrepareRemoteWrites reads ahead what the first write of this checkout into
// remote reads before it writes anything: how this checkout's objects are
// written, whether remote is a repository read and written in place, and for
// one that is, what its write gate checks and how its objects are written.
// Each answer is kept exactly as that write keeps it, and expires as it does,
// so the write asks git none of it again while the answer is young. It writes
// nothing anywhere and reaches no other machine: a remote that is not a path
// is not judged at all. It answers nothing, because the write asks again for
// whatever could not be read here and fails there as it always did.
func (c *LocalGitx) PrepareRemoteWrites(ctx context.Context, remote string) {
	// The descriptions are read whether or not the handle shares an object
	// reader yet: whoever opens the mailbox later makes it share one, and
	// the description does not depend on it.
	_, _ = c.looseObjects.resolve(ctx, c)
	local, isLocal := c.judgeRemote(ctx, remote, isLocalRemoteJudgedAhead).(*localRepositoryRemote)
	if !isLocal {
		return
	}
	local.findWriteRefusal(ctx, true)
	_, _ = local.repository.looseObjects.resolve(ctx, local.repository)
}

// resolveRemote answers the strategy for remote. A remote that is no
// absolute path needs no judgement: it takes no lock, and its debug line
// says once per handle that it is reached through the transport.
func (c *LocalGitx) resolveRemote(ctx context.Context, remote string) remoteRefsx {
	return c.judgeRemote(ctx, remote, !isLocalRemoteJudgedAhead)
}

// judgeRemote is resolveRemote for a write that reaches remote now, or with
// isAhead for one that will: a path that is no repository is then neither
// kept nor warned about, so the write that reaches it judges it again and
// says why, as it did when nothing was judged ahead.
func (c *LocalGitx) judgeRemote(ctx context.Context, remote string, isAhead bool) remoteRefsx {
	transport := gitTransportRemote{git: c, remote: remote}
	if !isLocalRemotePath(remote) {
		c.reportURL(remote)
		return transport
	}
	c.localRemotes.mu.Lock()
	defer c.localRemotes.mu.Unlock()
	judged, isJudged := c.localRemotes.remotes[remote]
	if isJudged && (judged.expires.IsZero() || time.Now().Before(judged.expires)) {
		return selectRemoteStrategy(judged.local, transport)
	}
	judgement, isKept := judgeLocalRemote(ctx, c, remote, localRemoteJudging{previousReason: judged.reason, isAhead: isAhead})
	if judgement.local != nil {
		// A copy into this remote reads what this handle wrote last.
		c.recentObjects.enable()
	}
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
