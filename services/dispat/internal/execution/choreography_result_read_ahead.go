// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// Reading a Result ahead of its decision. The first node decides one Result
// at a time under the broker mutex, and most of that time is spent on objects
// that no decision can change: unpacking the Result's pack and reading its
// signed document, its claim, its assignment and its output tree. When two
// nodes finish together, the second Result waited for all of it.
//
// A Result this run awaits is therefore unpacked and read while the request
// waits for its turn and for the receipt lookup. Nothing is decided here, and
// every check of the Result runs in its turn as before, on the same objects.
// The turn waits for the unpacking alone; what was read by then is answered
// from memory, and the rest it reads itself.
//
// Before anything is written, the proposal is compared with this node's own
// ledger index and the received bytes with the length and digest it signed.
// That is a look at the state before the turn: whether this node still owns the
// run is asked only in the turn, and a proposal overtaken in between, by a
// cancellation for one, leaves a pack no ref names. A Result refused after it
// was unpacked always left the same (§28.4 admits a Result to canonical state
// only by the ledger transaction).

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/yohimik/kit/pkg/logger"
	"io"
	"os"
	"runtime/debug"
	"sync"
	"time"
)

const (
	// choreographyReadAheadMaximumCount bounds the Results read ahead at one
	// time, over all requests of a first node. Each costs a git process and
	// disk for a pack another machine chose, so the bound holds whatever the
	// members send. It is two because the measured hand-offs have two nodes
	// finishing together; a larger pool is unmeasured.
	choreographyReadAheadMaximumCount = 2
	// choreographyReadAheadWarmBound bounds the reads ahead of a Result's
	// verification once its turn has stopped them: a read in flight then
	// finishes instead of being cut inside the shared reader, which would
	// end that reader's process and make the turn start another, and a read
	// that is still blocked at the bound is ended as before.
	choreographyReadAheadWarmBound = 2 * time.Second
	// choreographyReadAheadDocumentMaximumBytes is the largest document read
	// ahead: a larger one is not kept in memory, so its turn would read it
	// again.
	choreographyReadAheadDocumentMaximumBytes = mailboxDocumentCacheMaximumBytes / mailboxCacheAllocationFactor

	choreographyReadAheadPayloadStart  = 0
	choreographyReadAheadStackLogField = "stack"
	choreographyReadAheadPanicFormat   = "internal error: %v"
	choreographyReadAheadPanicMessage  = "reading a Result ahead stopped by an internal error; its turn reads it"
	choreographyReadAheadStackMessage  = "internal error stack"
	choreographyReadAheadFailedMessage = "a Result could not be unpacked ahead of its turn; its turn unpacks it"
)

// choreographyResultReadingAheadx is a persistence that can read a Result
// before its turn.
type choreographyResultReadingAheadx interface {
	// claimResultReadAhead reports whether the ledger awaits this Result and
	// nobody reads one of its pickup ahead yet. The caller then does, until it
	// calls releaseResultReadAhead.
	claimResultReadAhead(ChoreographyResultProposal) bool
	releaseResultReadAhead(ChoreographyResultProposal)
	// unpackResultAhead reports whether it unpacked the Result's exact pack.
	// It writes nothing for bytes that are not the ones the proposal signed.
	unpackResultAhead(context.Context, ChoreographyResultProposal, *os.File) (bool, error)
	// warmResultReads makes the reads the Result's verification makes.
	warmResultReads(context.Context, ChoreographyResultProposal)
}

// choreographyResultReadAhead is one Result being read ahead. The request that
// started it owns it and waits for it on every path.
type choreographyResultReadAhead struct {
	persist  choreographyResultReadingAheadx
	proposal ChoreographyResultProposal
	payload  *os.File
	// stop ends the reading; endUnpacking tells the turn that the unpacking is
	// over, whatever became of it.
	stop         context.CancelFunc
	endUnpacking func()
	// unpacked and done are closed when the unpacking and when everything
	// ended. isUnpacked is written before the first, isClaimed before both.
	unpacked, done        chan struct{}
	isClaimed, isUnpacked bool
}

type choreographyResultReadAheadKey struct{}

// startResultReadAhead begins reading p's pack and answers the context its
// acceptance runs on. The returned function stops the reading and waits for
// it; the payload may be closed only afterwards. A Result already being read
// ahead under ctx is not read again, and one that arrives while
// choreographyReadAheadMaximumCount others are being read is left to its turn.
func (b *FirstNodeBroker) startResultReadAhead(ctx context.Context, p ChoreographyResultProposal,
	payload *os.File) (context.Context, func()) {
	persist, canRead := b.persist.(choreographyResultReadingAheadx)
	if !canRead || payload == nil || findResultReadAhead(ctx, p) != nil {
		return ctx, func() {}
	}
	select {
	case b.readAheadTokens <- struct{}{}:
	default:
		return ctx, func() {}
	}
	reading, stop := context.WithCancel(ctx)
	ahead := &choreographyResultReadAhead{persist: persist, proposal: p, payload: payload, stop: stop,
		unpacked: make(chan struct{}), done: make(chan struct{})}
	ahead.endUnpacking = sync.OnceFunc(func() { close(ahead.unpacked) })
	go b.readResultAhead(reading, ahead)
	return context.WithValue(ctx, choreographyResultReadAheadKey{}, ahead), ahead.end
}

func (b *FirstNodeBroker) readResultAhead(ctx context.Context, ahead *choreographyResultReadAhead) {
	defer close(ahead.done)
	defer func() { <-b.readAheadTokens }()
	defer ahead.endUnpacking()
	// What is read here was written by another machine. A panic over it leaves
	// the Result to its turn, whose request contains it.
	defer func() {
		if recovered := recover(); recovered != nil {
			if outputLog := executionLogger(b.log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
				outputLog.Error(choreographyReadAheadPanicMessage,
					logger.Err(fmt.Errorf(choreographyReadAheadPanicFormat, recovered)),
					logger.Str(ChoreographyTaskLogField, ahead.proposal.Task))
			}
			if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
				outputLog.Debug(choreographyReadAheadStackMessage,
					logger.Str(choreographyReadAheadStackLogField, string(debug.Stack())))
			}
		}
	}()
	ahead.isClaimed = ahead.persist.claimResultReadAhead(ahead.proposal)
	if !ahead.isClaimed {
		return
	}
	isUnpacked, err := ahead.persist.unpackResultAhead(ctx, ahead.proposal, ahead.payload)
	if err != nil {
		if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(choreographyReadAheadFailedMessage,
				logger.Err(err),
				logger.Str(ChoreographyTaskLogField, ahead.proposal.Task))
		}
	}
	ahead.isUnpacked = isUnpacked
	ahead.endUnpacking()
	if isUnpacked {
		ahead.persist.warmResultReads(ctx, ahead.proposal)
	}
}

// end stops the reading and waits for it. The Result stays claimed until its
// request ends, so a second request for it does not unpack it again while the
// first waits for its turn.
func (a *choreographyResultReadAhead) end() {
	a.stop()
	<-a.done
	if a.isClaimed {
		a.persist.releaseResultReadAhead(a.proposal)
	}
}

func findResultReadAhead(ctx context.Context, p ChoreographyResultProposal) *choreographyResultReadAhead {
	ahead, _ := ctx.Value(choreographyResultReadAheadKey{}).(*choreographyResultReadAhead)
	if ahead == nil || ahead.proposal.ResultDigest != p.ResultDigest ||
		ahead.proposal.PayloadSHA256 != p.PayloadSHA256 {
		return nil
	}
	return ahead
}

// importResultPack unpacks the Result's pack unless the read ahead unpacked
// the same bytes. A read ahead that failed decides nothing: it ran beside
// other work, and its turn tries once itself. The turn does not wait for the
// reads after the unpacking, and ends them, because it makes them next.
func (g *GitChoreographyPersist) importResultPack(ctx context.Context, p ChoreographyResultProposal, payload io.Reader) error {
	if ahead := findResultReadAhead(ctx, p); ahead != nil {
		<-ahead.unpacked
		ahead.stop()
		if ahead.isUnpacked {
			return nil
		}
	}
	return g.opts.Mailbox.plumbing.ImportCommitPack(ctx, p.ResultDigest, payload, g.opts.MaxPackBytes)
}

// choreographyResultReadAheadIdentity is what at most one Result is read ahead
// for at a time.
type choreographyResultReadAheadIdentity struct{ task, pickupID string }

func (g *GitChoreographyPersist) claimResultReadAhead(p ChoreographyResultProposal) bool {
	if p.validate(g.opts.MaxPackBytes) != nil {
		return false
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	identity := choreographyResultReadAheadIdentity{task: p.Task, pickupID: p.PickupID}
	if g.readingAhead[identity] || !g.isResultAwaitedLocked(p) {
		return false
	}
	if g.readingAhead == nil {
		g.readingAhead = make(map[choreographyResultReadAheadIdentity]bool)
	}
	g.readingAhead[identity] = true
	return true
}

func (g *GitChoreographyPersist) releaseResultReadAhead(p ChoreographyResultProposal) {
	g.mu.Lock()
	defer g.mu.Unlock()
	delete(g.readingAhead, choreographyResultReadAheadIdentity{task: p.Task, pickupID: p.PickupID})
}

// isResultAwaitedLocked reports whether the last event of the proposal's
// pickup is the acceptance of the very claim it answers, with the inputs and
// on the branch it names.
func (g *GitChoreographyPersist) isResultAwaitedLocked(p ChoreographyResultProposal) bool {
	if p.PickupID == choreographyGitAbsentState || p.ChoreographyRunBinding != g.opts.Binding ||
		p.Branch != g.tasks[p.Task].Branch {
		return false
	}
	positions := g.taskEvents[p.Task]
	for index := len(positions) - 1; index >= 0; index-- {
		event := g.events[positions[index]]
		if event.PickupID != p.PickupID {
			continue
		}
		return event.Kind == ChoreographyClaimAccepted && event.TaskOID == p.ClaimOID &&
			event.Node == p.Node && event.Attempt == p.Attempt && event.InputsDigest == p.InputsDigest
	}
	return false
}

func (g *GitChoreographyPersist) unpackResultAhead(ctx context.Context, p ChoreographyResultProposal,
	payload *os.File) (bool, error) {
	if !isSignedPayload(ctx, p, payload) {
		return false, nil
	}
	err := g.opts.Mailbox.plumbing.ImportCommitPack(ctx, p.ResultDigest, openPayload(p, payload), g.opts.MaxPackBytes)
	return err == nil, err
}

// isSignedPayload holds the spooled bytes to the length and digest the
// proposal signed, reading beside the file's own offset. The turn hashes them
// again: neither side writes objects on another's word for the bytes.
func isSignedPayload(ctx context.Context, p ChoreographyResultProposal, payload *os.File) bool {
	info, err := payload.Stat()
	if err != nil || info.Size() != p.PayloadBytes {
		return false
	}
	digest := sha256.New()
	if _, err := io.Copy(digest, &contextReader{ctx: ctx, from: openPayload(p, payload)}); err != nil {
		return false
	}
	return hex.EncodeToString(digest.Sum(nil)) == p.PayloadSHA256
}

func openPayload(p ChoreographyResultProposal, payload *os.File) io.Reader {
	return io.NewSectionReader(payload, choreographyReadAheadPayloadStart, p.PayloadBytes)
}

// warmResultReads decides nothing: a Result that fails here fails the same
// check in its turn.
//
// A stop ends it between its reads, never inside one: the reads run on a
// context of their own, bounded by choreographyReadAheadWarmBound.
func (g *GitChoreographyPersist) warmResultReads(ctx context.Context, p ChoreographyResultProposal) {
	reads, done := context.WithTimeout(context.WithoutCancel(ctx), choreographyReadAheadWarmBound)
	defer done()
	m := g.opts.Mailbox
	maximumBytes := min(g.opts.MaxPackBytes, choreographyReadAheadDocumentMaximumBytes)
	carried, err := m.readTree(reads, p.ResultDigest)
	if err != nil || carried.kind != MessageResult || ctx.Err() != nil {
		return
	}
	document, err := m.Read(reads, ChainTip{Kind: carried.kind, document: carried.document,
		signature: carried.signature}, maximumBytes)
	if err != nil || ctx.Err() != nil {
		return
	}
	var result Result
	if strictJSON(document, &result) != nil {
		return
	}
	_ = m.VerifyChoreographyResultFromClaim(reads, ChoreographyResultClaimProof{
		Proposal: p, Result: result, Store: m.plumbing, MaxDocumentBytes: maximumBytes})
}
