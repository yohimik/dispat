// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/yohimik/kit/pkg/clock"

	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/kit/pkg/logger"
)

const (
	unstoredClaimDecisionErrorFormat = "execution: claim of task %q by node %q has no durable receipt after persistence error: " +
		"store %q refused the message of commit %s for %s: %v"
	unstoredClaimDecisionLogMessage = "the decision on a node's claim could not be stored; the run stops"
	unjudgedClaimDecisionLogMessage = "a node's claim whose decision was not stored stays unsettled; the node submits it again"
	refusedClaimDecisionLogMessage  = "the store refused the decision on a node's claim; " +
		"the node submits it again, and the run stops if the store still refuses it after the span"
	repeatedClaimDecisionLogMessage = "the store refused the decision on a node's claim again; " +
		"the run stops if it still refuses after the span"
	claimDecisionStoreLogField   = "store"
	claimDecisionObjectLogField  = "object"
	claimDecisionRefusedLogField = "refused_for"
	claimDecisionSpanLogField    = "span"
	// refusedClaimDecisionSpan is how long the store must go on refusing the
	// decision on one claim before the run stops. It is long enough that a
	// passing shortage, such as a disk full for a few seconds, ends on its own
	// while the node submits the claim again, and short against the bounded
	// wait of a decision the first node cannot store at all, 600 s by default.
	refusedClaimDecisionSpan = 30 * time.Second
	// refusedClaimDecisionMemory is how many nodes' refused claims the first
	// node remembers at once, far more nodes than a run has. A node holds one
	// unsettled claim per run, so the memory holds one claim per node. When
	// it is full, a node whose claim was last refused a span ago or more,
	// which no longer submits it, makes room; a claim whose node still
	// submits it is never left out.
	refusedClaimDecisionMemory = 1024
)

// refusedClaimDecisionSpanOverride shortens refusedClaimDecisionSpan in a
// build whose linker sets it (-X github.com/yohimik/dispat/services/dispat/internal/execution.refusedClaimDecisionSpanOverride=2s),
// so that an integration test reaches the stop in seconds. It can only
// shorten the span; a value that does not parse changes nothing.
var refusedClaimDecisionSpanOverride string

// refusedClaimDecisionSpanOf is the span to wait instead of span.
func refusedClaimDecisionSpanOf(span time.Duration) time.Duration {
	shorter, err := time.ParseDuration(refusedClaimDecisionSpanOverride)
	if err != nil || shorter <= 0 || shorter >= span {
		return span
	}
	return shorter
}

// refusedClaimDecisions are the node claims whose decision write the first
// node's store refused, one per node: the proposal and when its decision was
// first and last refused. It has a lock of its own.
type refusedClaimDecisions struct {
	mu     sync.Mutex
	clock  clock.Schedulerx
	span   time.Duration
	byNode map[string]refusedClaimDecision
}

// refusedClaimDecision is one node's claim whose decision was refused: its
// node submits the same proposal again.
type refusedClaimDecision struct {
	proposal    string
	firstRefuse time.Time
	lastRefuse  time.Time
}

// claimRefusal is what the memory knows of a refusal it has just noted.
type claimRefusal struct {
	// isFirst: the store had not refused this proposal before, or the
	// memory had no room for it.
	isFirst bool
	// refusedFor is how long the store has refused the proposal.
	refusedFor time.Duration
	// isLasting: the store has refused the proposal for the span or longer.
	isLasting bool
}

func (r *refusedClaimDecisions) init(scheduler clock.Schedulerx) {
	r.clock, r.span = scheduler, refusedClaimDecisionSpanOf(refusedClaimDecisionSpan)
	r.byNode = make(map[string]refusedClaimDecision)
}

// noteRefusal records a refused decision on node's proposal.
func (r *refusedClaimDecisions) noteRefusal(node, proposal string) claimRefusal {
	r.mu.Lock()
	defer r.mu.Unlock()
	var now time.Time
	if r.clock == nil {
		now = time.Now()
	} else {
		now = r.clock.Now()
	}
	entry, isKnown := r.byNode[node]
	if isKnown && entry.proposal == proposal {
		entry.lastRefuse = now
		r.byNode[node] = entry
		refusedFor := now.Sub(entry.firstRefuse)
		return claimRefusal{refusedFor: refusedFor, isLasting: refusedFor >= r.span}
	}
	if !isKnown && !r.isRoomLocked(now) {
		return claimRefusal{isFirst: true}
	}
	r.byNode[node] = refusedClaimDecision{proposal: proposal, firstRefuse: now, lastRefuse: now}
	return claimRefusal{isFirst: true}
}

// isRoomLocked reports whether the memory can take one more node, after it
// left out the node whose claim was refused last the longest ago, if that
// was a span ago or more.
func (r *refusedClaimDecisions) isRoomLocked(now time.Time) bool {
	if len(r.byNode) < refusedClaimDecisionMemory {
		return true
	}
	oldest := slices.MinFunc(slices.Collect(maps.Keys(r.byNode)), func(a, b string) int {
		return r.byNode[a].lastRefuse.Compare(r.byNode[b].lastRefuse)
	})
	if now.Sub(r.byNode[oldest].lastRefuse) < r.span {
		return false
	}
	delete(r.byNode, oldest)
	return true
}

// forget clears node's refused proposal once a receipt decides it.
func (r *refusedClaimDecisions) forget(node, proposal string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if entry, isKnown := r.byNode[node]; isKnown && entry.proposal == proposal {
		delete(r.byNode, node)
	}
}

// claimDecisionVerdict is what the first node knows of a claim whose
// decision write returned an error, once it has looked for the claim's
// receipt.
type claimDecisionVerdict int

const (
	// claimDecisionUnknown: the lookup failed, so the write may have landed.
	claimDecisionUnknown claimDecisionVerdict = iota
	// claimDecisionUnwritten: no receipt names the exact proposal, so no
	// decision was written.
	claimDecisionUnwritten
	// claimDecisionWritten: a receipt names the exact proposal after all.
	claimDecisionWritten
)

// unstoredClaimDecisionError is the stop of a run whose store refused the
// decision on a node's claim. It is the run's fault, so every later
// submission of any claim answers it too.
type unstoredClaimDecisionError struct {
	task  string
	node  string
	cause error
	// store, object and refusedFor are the store that refused, the commit
	// of the message it refused and how long it has refused the claim.
	store      string
	object     string
	refusedFor time.Duration
}

func (e *unstoredClaimDecisionError) Error() string {
	return fmt.Sprintf(unstoredClaimDecisionErrorFormat, e.task, e.node, e.store, e.object, e.refusedFor, e.cause)
}

func (e *unstoredClaimDecisionError) Unwrap() error { return e.cause }

// isUnstoredClaimDecisionStop reports whether err is the stop of a run whose
// store refused the decision on a node's claim.
func isUnstoredClaimDecisionStop(err error) bool {
	var stop *unstoredClaimDecisionError
	return errors.As(err, &stop)
}

// claimReceiptLookup answers the receipt of one exact proposal, as
// FirstNodeBroker.LookupReceipt does.
type claimReceiptLookup func(context.Context, ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error)

// judgeFailedClaimDecision is the first node's verdict on a claim whose
// decision write failed: the receipt lookup decides it, and only a lookup
// that answers without finding the proposal's receipt proves that nothing
// was decided.
func judgeFailedClaimDecision(ctx context.Context, lookup claimReceiptLookup,
	query ChoreographyReceiptQuery) (claimDecisionVerdict, ChoreographyReceipt, error) {
	receipt, isFound, err := lookup(ctx, query)
	switch {
	case err != nil:
		return claimDecisionUnknown, ChoreographyReceipt{}, err
	case !isFound:
		return claimDecisionUnwritten, ChoreographyReceipt{}, nil
	default:
		return claimDecisionWritten, receipt, nil
	}
}

// refuseClaimLocked writes the refusal that decides a claim, and judges a
// write that fails as stopOnUnstoredClaimDecisionLocked does.
func (b *FirstNodeBroker) refuseClaimLocked(ctx context.Context, p ChoreographyClaimProposal,
	reason string) (ChoreographyReceipt, error) {
	receipt, err := b.persistClaimRefusal(ctx, p, reason)
	if err != nil {
		return receipt, b.stopOnUnstoredClaimDecisionLocked(ctx, p, err)
	}
	return receipt, nil
}

func (b *FirstNodeBroker) persistClaimRefusal(ctx context.Context, p ChoreographyClaimProposal,
	reason string) (ChoreographyReceipt, error) {
	var receipt ChoreographyReceipt
	var isStored bool
	var err error
	if persist, ok := b.persist.(interface {
		persistRefusalDecision(context.Context, ChoreographyClaimProposal, string) (ChoreographyReceipt, bool, error)
	}); ok {
		receipt, isStored, err = persist.persistRefusalDecision(ctx, p, reason)
	} else {
		receipt, err = b.persist.PersistRefusal(ctx, p, reason)
		isStored = err == nil && receipt.Refused
	}
	kind := decisionWaitKindClaim
	if p.Continuation {
		kind = decisionWaitKindContinuation
	}
	key := decisionWaitKey{task: p.Task, kind: kind}
	if isStored {
		b.settleDecisionWait(key, receipt)
	}
	return receipt, err
}

// stopOnUnstoredClaimDecisionLocked judges a failed decision write on a
// node's claim the way acceptFirstLocalClaim judges one on the first node's
// own claim. Only a write that this process's own object store refused is
// judged (gitx.IsObjectStoreRefusal): nothing of it reached the mailbox. The
// write is content-addressed and safe to repeat, so a refusal decides nothing
// until it lasts: the claim stays unsettled and its node submits it again on
// its next poll. When the store still refuses the decision on that same
// proposal refusedClaimDecisionSpan after it first refused it, and the
// receipt lookup proves that nothing was decided, the run ends, as it does
// for the first node's own claim. A node that stops submitting the claim
// before then is left to the bound on a decision the first node cannot
// store. The fault fails every task wait and refuses every later claim
// before it writes anything, so the node's next submission of the same
// proposal is never accepted.
//
// Every other failure leaves the claim unsettled for its node to submit
// again, as a disconnected first node stalls new claims rather than ending
// the run: a remote read or push that failed or whose outcome is unknown, a
// transaction still pending for another proposal, a request that ended, and
// a lookup that cannot answer.
func (b *FirstNodeBroker) stopOnUnstoredClaimDecisionLocked(ctx context.Context,
	p ChoreographyClaimProposal, writeErr error) error {
	if !b.isClaimDecisionJudged(ctx, p, writeErr) {
		return writeErr
	}
	refusal := b.noteClaimDecisionRefusalLocked(p, writeErr)
	if !refusal.isLasting {
		return writeErr
	}
	return b.stopOnUnwrittenClaimDecisionLocked(ctx, p, writeErr, refusal)
}

// stopOnUnstoredFatalStopLocked judges the stop a fatal input binding of a
// node's claim writes before its refusal: when the store refuses that stop,
// the claim cannot be decided either, and the run ends as
// stopOnUnstoredClaimDecisionLocked ends it. Only the stop's own error is
// judged; the binding's cause may be a refused write of the prepared input,
// which alone decides nothing.
func (b *FirstNodeBroker) stopOnUnstoredFatalStopLocked(ctx context.Context, p ChoreographyClaimProposal,
	fatal, stopErr error) error {
	joined := errors.Join(fatal, stopErr)
	if !b.isClaimDecisionJudged(ctx, p, stopErr) {
		return joined
	}
	refusal := b.noteClaimDecisionRefusalLocked(p, stopErr)
	if !refusal.isLasting {
		return joined
	}
	return b.stopOnUnwrittenClaimDecisionLocked(ctx, p, joined, refusal)
}

// stopOnUnwrittenClaimDecisionLocked ends the run when the receipt lookup
// proves that no decision on p was written, and answers writeErr otherwise.
// A receipt found for p clears its refusals.
func (b *FirstNodeBroker) stopOnUnwrittenClaimDecisionLocked(ctx context.Context,
	p ChoreographyClaimProposal, writeErr error, refusal claimRefusal) error {
	query, err := FormatClaimReceiptQuery(p)
	if err != nil {
		return writeErr
	}
	verdict, _, lookupErr := judgeFailedClaimDecision(ctx, b.LookupReceipt, query)
	if verdict == claimDecisionWritten {
		b.refusedDecisions.forget(p.Node, p.ProposalID)
	}
	if verdict != claimDecisionUnwritten {
		if outputLog := executionLogger(b.log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(unjudgedClaimDecisionLogMessage,
				logger.Err(errors.Join(writeErr, lookupErr)),
				logger.Str(ChoreographyTaskLogField, p.Task),
				logger.Str(ChoreographyWorkerLogField, p.Node))
		}
		return writeErr
	}
	store, object := describeObjectStoreRefusal(writeErr)
	b.fault = &unstoredClaimDecisionError{task: p.Task, node: p.Node, cause: writeErr,
		store: store, object: object, refusedFor: refusal.refusedFor}
	b.wakeBudgetWaiters()
	if outputLog := executionLogger(b.log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
		outputLog.Error(unstoredClaimDecisionLogMessage,
			logger.Err(writeErr),
			logger.Str(ChoreographyTaskLogField, p.Task),
			logger.Str(ChoreographyWorkerLogField, p.Node),
			logger.Str(claimDecisionStoreLogField, store),
			logger.Str(claimDecisionObjectLogField, object),
			logger.Duration(claimDecisionRefusedLogField, refusal.refusedFor))
	}
	return b.fault
}

// noteClaimDecisionRefusalLocked records that the store refused the decision
// on p with refusal. The first refusal of a proposal is warned of, a repeat
// noted at debug.
func (b *FirstNodeBroker) noteClaimDecisionRefusalLocked(p ChoreographyClaimProposal, refusal error) claimRefusal {
	noted := b.refusedDecisions.noteRefusal(p.Node, p.ProposalID)
	level, message := logger.LevelDebug, repeatedClaimDecisionLogMessage
	if noted.isFirst {
		level, message = logger.LevelWarn, refusedClaimDecisionLogMessage
	}
	if outputLog := executionLogger(b.log, level); outputLog.IsEnabled(level) {
		store, object := describeObjectStoreRefusal(refusal)
		outputLog.Log(level, message,
			logger.Err(refusal), logger.Str(ChoreographyTaskLogField, p.Task), logger.Str(ChoreographyWorkerLogField, p.Node),
			logger.Str(claimDecisionStoreLogField, store), logger.Str(claimDecisionObjectLogField, object),
			logger.Duration(claimDecisionRefusedLogField, noted.refusedFor), logger.Duration(claimDecisionSpanLogField, b.refusedDecisions.span))
	}
	return noted
}

// forgetRefusedClaimDecision clears p's refusals once its decision is
// stored.
func (b *FirstNodeBroker) forgetRefusedClaimDecision(p ChoreographyClaimProposal) {
	b.refusedDecisions.forget(p.Node, p.ProposalID)
}

// describeObjectStoreRefusal is the store that refused a write in err and the
// commit of the message it was to store; the object that failed is named in
// err itself.
func describeObjectStoreRefusal(err error) (store, object string) {
	var refusal *gitx.ObjectStoreRefusalError
	if !errors.As(err, &refusal) {
		return store, object
	}
	return refusal.Store, refusal.Object
}

// isClaimDecisionJudged reports whether a failed decision write on p is one
// stopOnUnstoredClaimDecisionLocked judges: a node's claim, while the run has
// no fault and the request is live, whose write this process's own object
// store refused.
func (b *FirstNodeBroker) isClaimDecisionJudged(ctx context.Context, p ChoreographyClaimProposal, writeErr error) bool {
	return b.fault == nil && p.Node != b.firstNode && ctx.Err() == nil && gitx.IsObjectStoreRefusal(writeErr)
}
