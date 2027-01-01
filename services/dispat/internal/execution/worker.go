// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// A node serving the work addressed to it.
//
// One goroutine owns everything that is decided here: the poll, the memo of
// what each branch was last seen at, the record of what has already been
// answered, and the object store the messages are read from. That is the
// whole concurrency design of this file, and it is deliberate: the state a
// serving node keeps is small and entirely about what it has already done, so
// the cheapest way to keep two answers from disagreeing is for one goroutine
// to give both.
//
// A claimed task is the one thing that leaves that goroutine. It runs under a
// WaitGroup, holds one of this node's capacity slots until it has reported,
// and shares the mailbox rather than owning one, which is why the mailbox
// guards its own memo and never holds it across a transfer. What it does with the frame it was given is in
// task.go.
//
// A kind this build does not execute is left exactly where the orchestrator
// put it: a branch this node does not claim stays queued for a node that can
// do the work, which is what lets an older node and a newer orchestrator share
// a mailbox without either of them losing anything.

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rs/zerolog"

	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/gitx"
	"github.com/yohimik/dispat/services/dispat/internal/release"
	"github.com/yohimik/dispat/services/dispat/internal/script"
	"github.com/yohimik/kit/pkg/logger"
)

// mailboxx is the read-only Git view a serving node needs: see what moved,
// inspect a tip and fetch exact carried inputs. Replies use the authenticated
// first-node return channel, never a peer Git push.
//
// Declared at the consumer, so that a fake in a test answers the four
// operations a worker actually makes rather than the whole protocol, and so
// that the loop below can be read without knowing how a branch is fetched.
type mailboxx interface {
	Observe(ctx context.Context, pattern string, isWanted func(string) bool) ([]gitx.RemoteHead, error)
	ObserveManyExact(ctx context.Context, branches []string) ([]gitx.RemoteHead, error)
	Inspect(ctx context.Context, head gitx.RemoteHead) (ChainTip, error)
	Read(ctx context.Context, tip ChainTip, maxBytes int64) ([]byte, error)
	Reread(ctx context.Context, branch string) (gitx.RemoteHead, error)
	RereadTip(ctx context.Context, branch string) (gitx.RemoteHead, error)
	Fetch(ctx context.Context, branches []string) error
	Reconsider(branch string)
	Forget()
}

type slotMailboxx interface {
	InspectChain(context.Context, gitx.RemoteHead) ([]ChainTip, error)
	VerifyAssignmentCarriers(context.Context, string, int64) (*Assignment, error)
	OpenCarriedAssignment(context.Context, string, int64) (*VerifiedCarriers, error)
}

// The poll rhythm. A node with nothing to do costs one ls-remote every five
// seconds; a node that just answered something looks again almost at once,
// because work arrives in bursts and the next branch of a run is usually
// already there.
const (
	minimumPollInterval = 250 * time.Millisecond
	maximumPollInterval = 5 * time.Second
)

// The reasons a worker stops, as the stopped line reports them.
const (
	// StopSignal is an operator or an orchestrating system asking the process
	// to end.
	StopSignal = "signal"
	// StopIdle is --idle-timeout elapsing with nothing claimed and nothing in
	// flight, which is how a node started for one release ends by itself.
	StopIdle = "idle"
	// StopDisowned is another process's id found in this node's worker.lock
	// before a claim: the folder is no longer this process's to serve from.
	StopDisowned = "disowned"
)

// Worker is one serving node: which node it is, what it can take on, and the
// mailbox it reads its work from.
type Worker struct {
	pollWakeOnce sync.Once
	// worktreePrune forgets the worktree records an earlier process or a
	// failed removal left behind (see Checkout.Remove).
	worktreePrune worktreePrune
	// checkoutCode remembers whether a checkout of the cache could run
	// configured code; checkoutDeclined is the reason last logged.
	checkoutCode     gitx.CheckoutCodeJudge
	checkoutDeclined checkoutDeclinedReason
	pollWake         chan struct{}
	// feedWake carries the wakes of held event requests: the feed of a run
	// moved, which the node reads without listing its mailbox.
	feedWake chan struct{}
	// continuationRequests carries a finished task's request for its
	// continuation to the poll goroutine, which owns the compiled runs.
	continuationRequests chan *workerContinuationRequest
	// isListingDue asks the next wake for a mailbox listing: a signed event
	// named something only the mailbox shows.
	isListingDue atomic.Bool
	// Node is this node's name, compared byte for byte with what an
	// assignment says it is addressed to.
	Node string
	// Endpoint is the mailbox address, carried only so that the started line
	// can name it, redacted.
	Endpoint string
	// StateDir is the folder this process owns, named in the started line so
	// that an operator can find the cache and the answered-work record.
	StateDir string
	// Report is this node's description of itself, assembled once at startup
	// and answered to every probe.
	Report NodeReport
	// IdleTimeout ends the process after this long with nothing to do. Zero
	// serves until the process is signalled, which is what a long-running
	// node does.
	IdleTimeout time.Duration
	// TransferTimeout bounds the streamed result pack sent to the first node,
	// the configured `transfer.timeout`. A result carrying no output uses the
	// shorter taskReportTimeout. It also bounds each Git input poll,
	// which fetches a task's inputs (see observeMailbox).
	TransferTimeout time.Duration
	// Mailbox is the endpoint this node serves.
	Mailbox mailboxx
	// ReturnSigner authenticates the direct result channel announced in the
	// signed per-run probe. The app passes the same secret as the mailbox.
	ReturnSigner *Signer
	// JoinIdentityKey proves a preauthorized late join's pinned node key.
	JoinIdentityKey ed25519.PrivateKey
	// NodeSlots is the stable physical-node capacity authority shared with
	// first-node work and other serving processes for this logical node.
	NodeSlots *NodeSlotAuthority
	// Cache is the object store the task checkouts are materialized from: the
	// same store the mailbox fetches into, because a worktree can only be made
	// of objects the repository holds.
	Cache *gitx.LocalGitx
	// Seen is the record of the work this node has already answered.
	Seen *SeenSet
	// VerifyOwner reports another process's claim on this node's state folder,
	// and is asked before every assignment is claimed. Nil asks nothing.
	VerifyOwner func() error
	// PrepareStore opens the object store behind the mailbox, and is called
	// again after any failure: the store is a cache, so recovering from a
	// deleted or broken one is the same operation as creating it.
	PrepareStore func(ctx context.Context) error
	// Log is the run logger.
	Log zerolog.Logger

	// isStorePrepared is false until the store has been opened, and becomes
	// false again after any failure, which is what makes the cache
	// dispensable rather than a prerequisite.
	isStorePrepared bool
	// objectFoldersCtx is the context Serve makes the node's loose object
	// folders under, and objectFolders the folder making started when the
	// node's first task command starts, or by an idle compaction before that.
	// objectFoldersMu guards both: a task goroutine starts the making, the
	// poll goroutine remakes, waits for and ends it.
	objectFoldersMu  sync.Mutex
	objectFoldersCtx context.Context
	objectFolders    <-chan struct{}
	// servingCtx ends once the poll loop has returned, whatever ended it: the
	// watch of failedReturns stops then, so Serve's wait for its tasks never
	// outlasts its polling.
	servingCtx context.Context
	// failedReturns watches the leases of tasks whose Result could not be
	// reported until their finality is signed or the poll loop returns.
	failedReturns failedReturnWatch
	// recoveredLeases are the peer leases Serve's start-up recovery left
	// held; the poll goroutine hands them to failedReturns once the cache is
	// cleared.
	recoveredLeases []NodeSlotLease
	// isCacheCleared becomes true once the transport refs an earlier process
	// left in the cache have been dropped, which happens once, before the
	// first poll.
	isCacheCleared bool
	// lastMaintained is when the poll goroutine last compacted the cache, the
	// only goroutine that reads or writes it.
	lastMaintained time.Time
	// slots is this node's capacity, one entry per task it may run at once.
	// It is filled lazily by the poll goroutine, which is the only one that
	// takes a slot; the task goroutines give theirs back.
	slots chan struct{}
	// running is the tasks in flight, so that a node asked to stop stops when
	// they have reported rather than while they are running.
	running sync.WaitGroup
	// discarding are the checkouts ahead being discarded aside, by folder,
	// each with the channel that closes once it is removed.
	discarding sync.Map
	// activity guards the two fields below it: when this node last had
	// something to do, and how much of it is still going on. Both are written
	// by the poll goroutine and by every task goroutine as it ends, which is
	// why they are behind a mutex rather than on the loop's own stack.
	activity   sync.Mutex
	lastActive time.Time
	inFlight   int
	// claims are the tasks in flight by coordination branch, so that a
	// withdrawal arriving on the poll can reach the work it is about. One
	// owner for the map, and one mutex for the small amount of progress each
	// entry carries across that boundary.
	claims  sync.Mutex
	claimed map[workerClaimIdentity]*claimedTask
	// A signed probe fixes one return channel per run. Task goroutines read
	// this map after the poll goroutine has answered preflight.
	returnMu       sync.RWMutex
	returnChannels map[string]*workerReturnChannel
	// refusal is what stopped this node when neither a signal nor idleness
	// did: the refusal VerifyOwner answered. Only the poll goroutine writes
	// it, and Err reads it once Serve has returned.
	refusal       error
	taskReturnMu  sync.Mutex
	taskReturnErr error
	// An unanswered return claim retains its local slot and exact proposal.
	// A missing receipt at one read cannot prove that an in-flight claim will
	// not be accepted later by the first node.
	pendingReturn map[string]*pendingReturnClaim
	parkedReturn  map[string]*parkedReturnRun
	// unservedMailbox quiets the failed polls that keep their cause.
	unservedMailbox unservedMailboxLog
	// The poll sees fixed slot refs, not every inert task ref. Keep an exact
	// verified offer's slot only while a proposal is pending or parked, so a
	// signed wake can make that unchanged slot visible again.
	slotForTask  map[string]string
	compiledRuns map[string]*workerCompiledRun
	// probedRuns are the runs whose probe this node answered and whose notice
	// it has not read yet, by run, with the time of the answer. Only the poll
	// goroutine reads or changes the map.
	probedRuns map[string]time.Time
	// interpretedRunsAhead are the runs whose plan this node started deriving
	// when it answered their probe, by run, with the time it started. Only the
	// poll goroutine reads or changes the map.
	interpretedRunsAhead map[string]time.Time
	// heldCapacityWarnings rate-limits the held node capacity warning, per
	// held lease; a lease no longer held is forgotten on the next pass that
	// looks, so the entries never outnumber the leases held at once.
	heldCapacityWarnings repeatedWarnings
	// feedWaits are the held event requests in flight, by run. Only the
	// poll goroutine reads or changes the map.
	feedWaits map[string]*workerFeedWait
	// compiledUnavailable retains an exact drain proposal when this admitted
	// node cannot read the complete signed graph before any task claim.
	compiledUnavailable map[string]*workerCompiledUnavailable
	// mismatchedRuns are runs whose signed graph this node's own plan does
	// not reproduce, or that admitted this node's name as another member;
	// their notices are not opened again.
	mismatchedRuns map[string]compiledMismatchedRun
	// leavingRuns are the runs of mismatchedRuns that admitted this node's
	// name as another member, which this node leaves as that member. Only
	// the poll goroutine reads or changes the map.
	leavingRuns map[string]*workerCompiledLeave
	// Set by the app only when it can independently reconstruct pinned plans.
	// A verified bootstrap mode, never local config, selects this callback.
	PrepareInterpretedRun PrepareInterpretedRun
	// InterpretedPlansAhead, when set, starts deriving an interpreted run's
	// plan as soon as this node has answered the run's probe, from the
	// bootstrap it verified there; PrepareInterpretedRun takes the result.
	InterpretedPlansAhead InterpretedPlansAheadx
}

// InterpretedPlansAheadx derives interpreted runs' plans while the node waits
// for their notices. Start derives the plan of the run the options'
// bootstrap names; Discard removes a derivation no join took; Stop removes
// every one of them once each has ended.
type InterpretedPlansAheadx interface {
	Start(context.Context, InterpretedRunOptions)
	Discard(run string)
	Stop()
}

type workerReturnChannel struct {
	binding      ChoreographyRunBinding
	endpoint     string
	certSHA256   string
	bootstrapOID string
	bootstrap    *RunBootstrap
	client       workerReturnx
	// isEventWaitUnsupported records a first node that answered 404 to a held
	// event request, so the node polls its feed for the rest of the run.
	isEventWaitUnsupported atomic.Bool
}

// workerReturnx is the signed first-node return path consumed by a serving node.
type workerReturnx interface {
	SubmitProbe(context.Context, ChoreographyProbeReply) (ChoreographyReceipt, error)
	SubmitClaim(context.Context, ChoreographyClaimProposal) (ChoreographyReceipt, error)
	SubmitResult(context.Context, ChoreographyResultProposal, io.ReadSeeker) (ChoreographyReceipt, error)
	SubmitAck(context.Context, ChoreographyAckProposal) (ChoreographyReceipt, error)
	LookupReceipt(context.Context, ChoreographyReceiptQuery) (ChoreographyReceipt, bool, error)
	PollEvents(context.Context, ChoreographyEventRequest) (ChoreographyEventPage, error)
	Close()
}

// Serve polls until the process is signalled or goes idle, and answers the
// reason it stopped.
//
// It answers a reason rather than an error because a serving node has no
// failure of its own to report: a poll that failed is reported and retried,
// since a mailbox briefly out of reach is the ordinary condition of a machine
// on a network, and a node that exited on it would have to be restarted by
// somebody.
func (w *Worker) Serve(ctx context.Context) string {
	w.slots = make(chan struct{}, max(w.Report.Capacity, workerRuntimeMinimumSlotCapacity))
	if mailbox, ok := w.Mailbox.(*GitMailbox); ok {
		mailbox.onVanished = w.forgetVanishedNotices
	}
	cleanTaskDirectory := w.NodeSlots == nil
	if w.NodeSlots != nil {
		recoverCtx, stopRecover := context.WithTimeout(ctx, w.resolvePollTimeout())
		w.warnRecoveredHandovers(recoverCtx)
		recoverErr := w.RecoverHeldNodeSlots(recoverCtx)
		if recoverErr != nil {
			if outputLog := executionLogger(w.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
				outputLog.Warn(workerRuntimeRecoverSlotsMessage,
					logger.Err(recoverErr))
			}
		}
		if held, err := w.NodeSlots.Held(recoverCtx); err != nil {
			if outputLog := executionLogger(w.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
				outputLog.Warn(workerRuntimeRecoverSlotsMessage,
					logger.Err(err))
			}
		} else {
			if recoverErr == nil {
				cleanTaskDirectory = len(held) == workerRuntimeNoActiveWork
				w.removeOrphanInterpretationCheckouts(held)
			}
			// What the recovery could not settle, or not read, is watched
			// while the node serves.
			w.recoveredLeases = peerRecoveryLeases(held)
		}
		stopRecover()
	}
	// A held lease can still own a live child or an unresolved external effect.
	// Preserve its checkout until every durable slot has settled; a failed
	// recovery/read proves no cleanup is safe either.
	if cleanTaskDirectory {
		w.clearTaskDir(filepath.Join(w.StateDir, taskWorkDir), w.Log)
	}
	access, isKnown := resolveMailboxAccess(ctx, w.Mailbox)
	if outputLog := executionLogger(w.Log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
		fields := []logger.Field{logger.Str("endpoint", gitx.RedactEndpoint(w.Endpoint)),
			logger.Int("concurrency", w.Report.Capacity), logger.Str("stateDir", w.StateDir)}
		if isKnown {
			fields = append(fields, logger.Str(workerMailboxAccessLogField, access))
		}
		outputLog.Info("worker started", fields...)
	}
	foldersCtx, stopFolders := context.WithCancel(ctx)
	w.setObjectFoldersCtx(foldersCtx)
	w.servingCtx = foldersCtx
	reason := w.poll(ctx)
	if w.InterpretedPlansAhead != nil {
		w.InterpretedPlansAhead.Stop()
	}
	stopFolders()
	w.waitObjectFolders()
	w.setObjectFoldersCtx(nil)
	w.servingCtx, w.recoveredLeases = nil, nil
	if len(w.compiledRuns) != workerRuntimeNoActiveWork {
		drainCtx, stopDrain := context.WithTimeout(context.WithoutCancel(ctx), taskReportTimeout)
		if err := w.refreshSealedCompiledRuns(drainCtx); err != nil {
			if outputLog := executionLogger(w.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
				outputLog.Warn(compiledRetirementRefreshMessage,
					logger.Err(err))
			}
		}
		if err := w.drainCompiledRuns(drainCtx); err != nil {
			w.refusal = err
			if outputLog := executionLogger(w.Log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
				outputLog.Error(workerRuntimeDrainErrorMessage,
					logger.Err(err))
			}
		}
		stopDrain()
	}
	w.discardPendingCheckouts(ctx)
	// A node that stopped claiming still owes a report for everything it took
	// on: the commands are already dead when the stop reached them, and the
	// run that dispatched them is waiting to hear so.
	w.running.Wait()
	if w.NodeSlots != nil {
		queryCtx, stopQuery := context.WithTimeout(context.WithoutCancel(ctx), taskReportTimeout)
		held, heldErr := w.NodeSlots.Held(queryCtx)
		stopQuery()
		if heldErr != nil {
			w.refusal = errors.Join(w.refusal, heldErr)
		} else {
			for _, run := range w.compiledRuns {
				if run.interpreted == nil {
					continue
				}
				occupied := false
				for _, lease := range held {
					if lease.Intent.Run == run.binding.Run {
						occupied = true
						break
					}
				}
				if !occupied {
					w.refusal = errors.Join(w.refusal, run.interpreted.Close())
					run.interpreted = nil
				}
			}
		}
	}
	w.closeReturnChannels()
	w.unservedMailbox.settle(w.Log)
	if outputLog := executionLogger(w.Log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
		outputLog.Info("worker stopped",
			logger.Str("reason", reason))
	}
	return reason
}

// Err is the refusal that stopped this node, and nil for a node that stopped
// because it was signalled or went idle. It is read once Serve has returned.
func (w *Worker) Err() error {
	w.taskReturnMu.Lock()
	defer w.taskReturnMu.Unlock()
	return errors.Join(w.refusal, w.taskReturnErr)
}

func (w *Worker) rememberTaskReturnFailure(err error) {
	w.taskReturnMu.Lock()
	defer w.taskReturnMu.Unlock()
	if w.taskReturnErr == nil {
		w.taskReturnErr = err
	}
}

// poll is the loop itself: one tick, then a wait whose length is what the
// tick found.
//
// Both timers are created once and stopped on every exit path. The idle one
// fires on schedule and is then asked whether the node is actually idle, which
// is what makes the word mean what it says. Three things are not idleness and
// each of them used to look like it: a node that has just started, a node with
// a task in flight, and a node whose task outlived the timeout and has only
// just ended. The clock therefore runs from the last moment this node had
// something to do (its own start, a claim, a task ending, a probe answered)
// rather than from whenever a timer was last reset, and a node with work in
// flight is never idle at all.
func (w *Worker) poll(ctx context.Context) string {
	wake := w.pollNotifications()
	interval := minimumPollInterval
	next := time.NewTimer(interval)
	defer next.Stop()
	// The clock starts here: a node that has just started has had nothing to
	// do for no time at all.
	w.markActive()
	idle := time.NewTimer(w.IdleTimeout)
	defer idle.Stop()
	idleC := idle.C
	if w.IdleTimeout == 0 {
		// A node with no idle timeout waits on a channel nothing ever sends
		// on, which is how the same select serves both shapes.
		idleC = nil
	}
	rhythm := newWorkerPollRhythm(time.Now())
	feedWake := w.feedNotifications()
	defer w.stopFeedWaits()
	change := newWorkerChangeWatch(w.Mailbox, w.Log)
	defer change.stop()
	for {
		w.isListingDue.Store(false)
		change.capture(ctx)
		isProgress := w.tick(ctx)
		change.settle(isProgress)
		w.reconcileFeedWaits(ctx)
		now := time.Now()
		interval = rhythm.resolveInterval(workerPollObservation{now: now, current: interval,
			isProgress: isProgress, isAwaitingWork: w.isAwaitingWork() && !w.isFeedWaitAnswering(),
			hasRuns: len(w.compiledRuns) != workerRuntimeNoActiveWork, probedAt: w.resolveProbedAt(now)})
		w.expireInterpretedRunsAhead(now)
		if w.refusal != nil {
			return StopDisowned
		}
		w.maintainIdleCache(ctx, time.Now())
		next.Reset(interval)
		var changeCheck <-chan time.Time
		if w.isAwaitingDiscovery(time.Now()) {
			changeCheck = change.arm(interval)
		}
		for isWaiting := !w.isListingDue.Load(); isWaiting; {
			select {
			case <-ctx.Done():
				return StopSignal
			case <-idleC:
				remaining := w.resolveIdleRemainder()
				if remaining <= 0 {
					return StopIdle
				}
				// Something happened after the timer was armed, so the node is
				// not idle yet and the wait continues for what is left of it.
				idle.Reset(remaining)
			case <-next.C:
				if outputLog := executionLogger(w.Log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
					outputLog.Trace("polling the mailbox",
						logger.Duration("interval", interval))
				}
				isWaiting = false
			case <-changeCheck:
				isWaiting = !change.isChanged(ctx)
				if isWaiting {
					changeCheck = change.rearm()
				}
			case <-wake:
				interval = minimumPollInterval
				isWaiting = false
			case request := <-w.continuationRequests:
				w.serveContinuationRequest(ctx, request)
			case <-feedWake:
				isWaiting = w.serveFeedWake(ctx, next)
				if w.refusal != nil {
					return StopDisowned
				}
			}
		}
	}
}

// serveFeedWake reads and applies the signed feeds after a held event
// request saw a new event, without listing the mailbox; the listing keeps the
// rhythm of the timer. It reports whether the loop should go on waiting: a
// full tick is due at once when an event named a mailbox branch of this node,
// or when the store has to be prepared first. A node that now awaits work
// without an answering held request polls at the shortest interval again.
func (w *Worker) serveFeedWake(ctx context.Context, next *time.Timer) bool {
	if !w.isStorePrepared {
		return false
	}
	w.tickFeed(ctx)
	w.reconcileFeedWaits(ctx)
	if w.isListingDue.Load() {
		return false
	}
	if w.isAwaitingWork() && !w.isFeedWaitAnswering() {
		next.Reset(minimumPollInterval)
	}
	return true
}

// markActive records that this node had something to do just now, which is
// what the idle clock counts from.
func (w *Worker) markActive() {
	w.activity.Lock()
	defer w.activity.Unlock()
	w.lastActive = time.Now()
}

// beginTask and endTask keep the count of the work in flight, and mark the
// moments a task starts and stops as activity.
//
// The end is marked as well as the start because a task that outlived the idle
// timeout leaves a node that has just finished something, not one that has
// been doing nothing: a node that stopped five seconds after a long build
// reported would be a node that cannot be given the next task of the same run.
func (w *Worker) beginTask() {
	w.activity.Lock()
	defer w.activity.Unlock()
	w.inFlight++
	w.lastActive = time.Now()
}

// endTask wakes nothing: the task's slot release has woken the poll already.
func (w *Worker) endTask() {
	w.activity.Lock()
	defer w.activity.Unlock()
	w.inFlight--
	w.lastActive = time.Now()
}

// resolveIdleRemainder is how much longer this node has to have nothing to do
// before it may stop, and zero or less for a node that may stop now.
//
// A node with a task in flight answers the whole timeout rather than zero: it
// is not idle, and the next answer will be computed from the moment that task
// ends.
func (w *Worker) resolveIdleRemainder() time.Duration {
	w.activity.Lock()
	defer w.activity.Unlock()
	if w.inFlight > workerRuntimeNoActiveWork || len(w.pendingReturn) > workerRuntimeNoActiveWork ||
		len(w.parkedReturn) > workerRuntimeNoActiveWork {
		return w.IdleTimeout
	}
	return w.IdleTimeout - time.Since(w.lastActive)
}

// The cache compaction rhythm. A node compacts its cache once per idle
// stretch: after a minute with nothing claimed and nothing in flight, which is
// twelve polls at the longest interval and long enough that the gaps between
// the tasks of a busy run do not reach it. The bound keeps a compaction that
// has run into a slow disk from holding up the poll for longer than that.
const (
	cacheMaintenanceIdle    = time.Minute
	cacheMaintenanceTimeout = 10 * time.Minute

	workerIdleCacheNotSweptMessage = "the idle node's cache was not swept for abandoned ref locks"
	// workerIdleCacheWaitedForFoldersMessage is the compaction waiting for
	// the making of loose object folders that was still running.
	workerIdleCacheWaitedForFoldersMessage = "the idle compaction waited for the loose object folders still being made"
	workerCacheNotClaimedMessage           = "the node's cache was not claimed"
	workerLeftoverRefsRetryMessage         = "the coordination refs an earlier process fetched are removed once more"
)

// maintainIdleCache compacts the cache when the node has been idle long
// enough, and at most once per idle stretch.
//
// Every message a node writes and every branch it fetches leaves objects in
// the cache that nothing reaches once the run closes its branches, and git's
// own maintenance is turned off there, because it would otherwise start inside
// a poll's fetch. So the node collects the garbage itself, on the poll
// goroutine and with no task in flight: nothing else writes the cache then,
// which is what makes deleting every unreachable object at once safe.
//
// The ref locks an ended process left are swept first, because a stale
// packed-refs.lock fails every compaction, and a compaction this bound ended
// can leave one. A compaction that fails anyway costs disk until one
// succeeds, which is worth a warning unless the node is stopping; the next
// idle stretch tries again.
func (w *Worker) maintainIdleCache(ctx context.Context, now time.Time) {
	if !w.isCacheMaintenanceDue(now) {
		return
	}
	w.lastMaintained = now
	bounded, done := context.WithTimeout(ctx, cacheMaintenanceTimeout)
	defer done()
	// Folders still being made would be pruned again as they are made.
	if w.waitObjectFolders() {
		if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(workerIdleCacheWaitedForFoldersMessage)
		}
	}
	if mailbox, ok := w.Mailbox.(*GitMailbox); ok {
		if _, err := mailbox.sweepAbandonedRefLocks(bounded); err != nil {
			if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
				outputLog.Debug(workerIdleCacheNotSweptMessage,
					logger.Err(err))
			}
		}
	}
	started := time.Now()
	if err := w.Cache.CollectGarbage(bounded); err != nil {
		w.warnUnlessStopping(ctx, err, "the idle node's cache was not compacted")
		return
	}
	if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug("the idle node's cache was compacted",
			logger.Duration("took", time.Since(started)))
	}
	w.remakeObjectFoldersAhead()
}

// remakeObjectFoldersAhead makes the node's loose object folders again after
// a compaction: pruning every unreachable object also removes each folder it
// leaves empty, which the next transactions would otherwise pay for creating.
// It starts only while Serve makes folders at all, and only once the making
// started before has ended, so two never run over the same stores. The
// compaction runs only while no task is in flight, so no first command can
// start a making between that wait and this one.
func (w *Worker) remakeObjectFoldersAhead() {
	w.waitObjectFolders()
	w.objectFoldersMu.Lock()
	defer w.objectFoldersMu.Unlock()
	if w.objectFoldersCtx == nil || w.objectFoldersCtx.Err() != nil {
		return
	}
	w.objectFolders = w.makeNodeObjectFoldersAhead(w.objectFoldersCtx, objectFoldersByCompaction)
}

// makeObjectFoldersAtFirstCommand starts making the node's loose object
// folders when its first task command starts, unless they are being made or
// were made already while Serve runs. Making them at start-up would take the
// processor from the run's own start, up to its first build. The writes
// before most folders are needed, the node's pickup and claim, are a few
// objects that make their own folders, as any write does, and so does a
// Result written before they are all made.
func (w *Worker) makeObjectFoldersAtFirstCommand() {
	w.objectFoldersMu.Lock()
	defer w.objectFoldersMu.Unlock()
	if w.objectFolders != nil || w.objectFoldersCtx == nil || w.objectFoldersCtx.Err() != nil {
		return
	}
	w.objectFolders = w.makeNodeObjectFoldersAhead(w.objectFoldersCtx, objectFoldersByFirstCommand)
}

// setObjectFoldersCtx sets the context folders are made under while Serve
// runs, and forgets the making of the Serve before.
func (w *Worker) setObjectFoldersCtx(ctx context.Context) {
	w.objectFoldersMu.Lock()
	defer w.objectFoldersMu.Unlock()
	w.objectFoldersCtx, w.objectFolders = ctx, nil
}

// waitObjectFolders waits for the folder making started last, if any, to
// end, and reports whether it was still running.
func (w *Worker) waitObjectFolders() bool {
	w.objectFoldersMu.Lock()
	making := w.objectFolders
	w.objectFoldersMu.Unlock()
	if making == nil {
		return false
	}
	select {
	case <-making:
		return false
	default:
	}
	<-making
	return true
}

// isCacheMaintenanceDue reports whether the cache is open, no task is in
// flight, something happened since the last compaction, and nothing has
// happened for cacheMaintenanceIdle.
func (w *Worker) isCacheMaintenanceDue(now time.Time) bool {
	if w.Cache == nil || !w.isStorePrepared {
		return false
	}
	w.activity.Lock()
	defer w.activity.Unlock()
	return w.inFlight == 0 && w.lastActive.After(w.lastMaintained) &&
		now.Sub(w.lastActive) >= cacheMaintenanceIdle
}

// resolvePollInterval is the back-off: straight back to the shortest wait
// after anything was answered, and doubling up to the longest otherwise.
func resolvePollInterval(current time.Duration, isProgress bool) time.Duration {
	if isProgress {
		return minimumPollInterval
	}
	return min(current*2, maximumPollInterval)
}

// tick is one poll of the mailbox, and reports whether anything was answered.
//
// A failure is logged and swallowed here on purpose: the store is marked
// unprepared, so the next tick rebuilds it and forgets what the memo
// remembered, and a node whose cache was deleted or whose git failed once
// carries on serving instead of exiting.
func (w *Worker) tick(ctx context.Context) bool {
	settled := w.settlePendingReturnClaims(ctx)
	settled = w.pollParkedReturnClaims(ctx) || settled
	isProgress, err := w.inspectMailbox(ctx)
	isProgress = isProgress || settled
	if isProgress {
		// Anything answered is this node having had something to do, which is
		// what the idle clock counts from. A probe reaches this and nothing
		// else, since a claimed task marks its own start and end.
		w.markActive()
	}
	if err == nil {
		w.unservedMailbox.settle(w.Log)
		return isProgress
	}
	if ctx.Err() != nil {
		// The process is stopping; the failed call is the cancellation
		// reaching git, not a fault of the node.
		return isProgress
	}
	if errors.Is(err, errPollExpired) {
		// Nothing is wrong with the store: the memo still says what was last
		// read, so the next poll asks for the same branches again.
		if outputLog := executionLogger(w.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn("the poll of the mailbox ran out of time; the next poll tries again",
				logger.Err(err))
		}
		return isProgress
	}
	w.isStorePrepared = false
	w.unservedMailbox.fail(w.Log, err, time.Now())
	return isProgress
}

// tickFeed is the part of a tick a held event request's wake needs: return
// claims still being settled, and every run's signed feed with the selection
// it allows. Its failures are reported as a tick's are.
func (w *Worker) tickFeed(ctx context.Context) {
	settled := w.settlePendingReturnClaims(ctx)
	settled = w.pollParkedReturnClaims(ctx) || settled
	isProgress, err := w.pollCompiledRuns(ctx)
	if isProgress || settled {
		w.markActive()
	}
	if err == nil {
		w.unservedMailbox.settle(w.Log)
		return
	}
	if ctx.Err() != nil {
		return
	}
	w.isStorePrepared = false
	w.unservedMailbox.fail(w.Log, err, time.Now())
}

// prepareStores opens the store behind the mailbox. Its loose object folders
// are made later, when the node's first task command starts.
func (w *Worker) prepareStores(ctx context.Context) error {
	if err := w.PrepareStore(ctx); err != nil {
		return err
	}
	// The memo describes objects the previous store held, and a rebuilt
	// store holds none of them.
	w.Mailbox.Forget()
	w.isStorePrepared = true
	return nil
}

// inspectMailbox opens the store when it has to, polls once, and handles
// every branch whose tip moved.
func (w *Worker) inspectMailbox(ctx context.Context) (bool, error) {
	if !w.isStorePrepared {
		if err := w.prepareStores(ctx); err != nil {
			return false, err
		}
		if !w.isCacheCleared {
			w.isCacheCleared = true
			w.clearLeftoverRefs(ctx)
		}
		w.watchRecoveredLeases()
	}
	heads, observationErr := w.observeMailbox(ctx)
	var mailboxErrs []error
	isPartial := observationErr != nil
	if isPartial {
		if len(heads) == 0 || ctx.Err() != nil {
			return false, observationErr
		}
		mailboxErrs = append(mailboxErrs, observationErr)
		// A later fetch can fail after the probe objects are here. A full
		// inventory is needed to act on tasks, but a probe can be answered
		// independently. Keep the unhandled heads visible to the next poll.
		probes := heads[:0]
		for _, head := range heads {
			if ResolveBranchKindHint(head.Name) == KindProbe {
				probes = append(probes, head)
			} else {
				w.Mailbox.Reconsider(head.Name)
			}
		}
		heads = probes
	}
	isProgress := false
	for _, head := range heads {
		var answered bool
		var err error
		isSlot := strings.HasPrefix(head.Name, FormatSlotPrefix(w.Node))
		if isSlot {
			answered, err = w.handleSlot(ctx, head)
		} else {
			answered, err = w.handleObservedHead(ctx, head, isPartial)
		}
		isProgress = isProgress || answered
		if err != nil && (isSlot || isUnansweredProbe(err)) && ctx.Err() == nil {
			// One run's notice or probe that cannot be served must not keep
			// this node from the notices and probes of other runs; its error
			// is still reported.
			mailboxErrs = append(mailboxErrs, err)
			continue
		}
		if err != nil {
			return isProgress, errors.Join(append(mailboxErrs, err)...)
		}
		if w.refusal != nil {
			// The rest of the mailbox belongs to the process that owns the
			// state folder now.
			return isProgress, observationErr
		}
	}
	if isPartial {
		return isProgress, errors.Join(mailboxErrs...)
	}
	compiledProgress, compiledErr := w.pollCompiledRuns(ctx)
	isProgress = isProgress || compiledProgress
	return isProgress, errors.Join(append(mailboxErrs, compiledErr)...)
}

// errPollExpired is a poll that reached its own deadline before the mailbox
// answered.
var errPollExpired = errors.New("execution: the poll of the mailbox ran out of time")

// observeMailbox is one poll of this node's branches under a deadline of its
// own.
//
// The poll runs on the goroutine that claims work, so a listing or a fetch
// that hangs on a dead connection would otherwise stop the node for as long as
// the process lives. The bound is the configured transfer window rather than
// something tied to the poll interval, because a poll fetches whatever moved
// on this node's branches, and that includes a task's inputs: an input state
// that carries a repository's whole source, and the output sets a build
// consumes. The transfer window is what the operator allowed for moving
// exactly those, and a shorter bound would cut a large first fetch at the same
// point on every poll, since git keeps nothing of a fetch it did not finish.
// No byte budget is applied here: git's fetch has no ceiling on what it
// receives, and the ceilings on what a task consumes are enforced when its
// inputs are read.
func (w *Worker) observeMailbox(ctx context.Context) ([]gitx.RemoteHead, error) {
	bound := w.resolvePollTimeout()
	bounded, done := context.WithTimeout(ctx, bound)
	defer done()
	probes, err := w.Mailbox.Observe(bounded, FormatBranchPattern(w.Node), func(branch string) bool {
		return ResolveBranchKindHint(branch) == KindProbe
	})
	heads := probes
	if err == nil {
		var slots []gitx.RemoteHead
		slots, err = w.Mailbox.Observe(bounded, FormatSlotPattern(w.Node), nil)
		heads = append(heads, slots...)
	}
	if err == nil {
		branches := w.activeTaskBranches()
		for start := 0; start < len(branches); start += gitx.MaxTransportBatch {
			end := min(start+gitx.MaxTransportBatch, len(branches))
			var active []gitx.RemoteHead
			active, err = w.Mailbox.ObserveManyExact(bounded, branches[start:end])
			heads = append(heads, active...)
			if err != nil {
				break
			}
		}
	}
	if err == nil || ctx.Err() != nil || bounded.Err() == nil {
		return heads, err
	}
	// A poll cut off between two fetches has already remembered the branches
	// it fetched as seen. They are handed to the next poll rather than
	// dropped, since nothing is going to move them again for this node.
	for _, head := range heads {
		w.Mailbox.Reconsider(head.Name)
	}
	return nil, fmt.Errorf("%w after %s: %w", errPollExpired, bound, err)
}

// activeTaskBranches keeps cancellation and uncertain claims visible after a
// slot notice stops moving. Running claims may finish while the poll is in
// flight; pending return proposals belong to this same poll goroutine.
func (w *Worker) activeTaskBranches() []string {
	w.claims.Lock()
	branches := make([]string, workerRuntimeNoActiveWork, len(w.claimed)+len(w.pendingReturn))
	for identity := range w.claimed {
		branches = append(branches, identity.Branch)
	}
	w.claims.Unlock()
	for branch := range w.pendingReturn {
		branches = append(branches, branch)
	}
	slices.Sort(branches)
	return slices.Compact(branches)
}

// reconsiderOfferedTask rearms the fixed slot that authenticated this task.
// A task ref alone is not part of the idle poll, so reconsidering only that
// ref would leave an unchanged signed offer invisible indefinitely.
func (w *Worker) reconsiderOfferedTask(branch string) {
	w.Mailbox.Reconsider(branch)
	if slot := w.slotForTask[branch]; slot != workerRuntimeNoIdentity {
		w.Mailbox.Reconsider(slot)
	}
}

// handleSlot follows one signed fixed-size index entry to its exact task
// branch. An inert entry cannot start work, and an assignment on a different
// branch or for another node cannot be substituted by moving a ref.
func (w *Worker) handleSlot(ctx context.Context, head gitx.RemoteHead) (bool, error) {
	carrier, ok := w.Mailbox.(slotMailboxx)
	if !ok {
		return false, fmt.Errorf("execution: this mailbox cannot verify dispatch carriers")
	}
	tip, err := w.Mailbox.Inspect(ctx, head)
	if err != nil {
		w.Mailbox.Reconsider(head.Name)
		return false, err
	}
	if tip.Kind != MessageSlot {
		return false, nil
	}
	document, err := w.Mailbox.Read(ctx, tip, w.Report.Limits.MaxManifestBytes)
	if err != nil {
		w.Mailbox.Reconsider(head.Name)
		return false, err
	}
	var notice SlotNotice
	if err := json.Unmarshal(document, &notice); err != nil {
		return false, err
	}
	if notice.GraphRootOID != workerRuntimeNoIdentity && notice.AssignmentOID == workerRuntimeNoIdentity {
		return w.handleCompiledNotice(ctx, head, notice)
	}
	if notice.AssignmentOID == workerRuntimeNoIdentity {
		return false, nil
	}
	if reason := CheckHeaderVersion(HeaderVersionCheck{Header: notice.Header,
		Binding: Binding{Node: w.Node, Branch: head.Name}, Now: time.Now(), Version: notice.Protocol}); reason != workerRuntimeNoIdentity ||
		notice.Kind != KindSlot || notice.Sequence == 0 || notice.TaskBranch == "" {
		return false, NewDiagnostic(CodeAuthority, CategoryAuthority,
			"a dispatch slot did not authenticate its task binding")
	}
	branches, err := w.Mailbox.Observe(ctx, "refs/heads/"+notice.TaskBranch, nil)
	if err != nil || len(branches) == 0 {
		// An exact task listing can disappear while this already observed slot
		// still points at it. Keep the slot visible for the next bounded poll.
		w.Mailbox.Reconsider(head.Name)
		return false, err
	}
	assignment, err := carrier.VerifyAssignmentCarriers(ctx, notice.AssignmentOID,
		w.Report.Limits.MaxManifestBytes)
	if err != nil {
		return false, err
	}
	if assignment.Protocol != notice.Protocol || assignment.Branch != notice.TaskBranch || assignment.Node != w.Node ||
		assignment.Run != notice.Run || assignment.Task != notice.Task ||
		assignment.Attempt != notice.Attempt || assignment.PlanDigest != notice.PlanDigest ||
		assignment.Generation != notice.Generation {
		return false, NewDiagnostic(CodeAuthority, CategoryAuthority,
			"a dispatch slot named a different assignment")
	}
	for _, branch := range branches {
		chain, err := carrier.InspectChain(ctx, branch)
		if err != nil {
			return false, err
		}
		found := branch.OID == notice.AssignmentOID
		for _, step := range chain {
			found = found || step.OID == notice.AssignmentOID
		}
		if !found {
			return false, NewDiagnostic(CodeAuthority, CategoryAuthority,
				"a dispatch slot's assignment is absent from its branch")
		}
		wasFull := cap(w.slots) > 0 && len(w.slots) == cap(w.slots)
		if w.slotForTask == nil {
			w.slotForTask = make(map[string]string)
		}
		w.slotForTask[branch.Name] = head.Name
		answered, err := w.handle(ctx, branch)
		if err != nil {
			// A validated offer whose local read, capacity epoch, or return
			// failed still names work. Both memo entries must move together.
			w.reconsiderOfferedTask(branch.Name)
		}
		if w.pendingReturn[branch.Name] == nil {
			run := w.parkedReturn[assignment.Run]
			if run == nil || run.entries[branch.Name] == nil {
				delete(w.slotForTask, branch.Name)
			}
		}
		run := w.parkedReturn[assignment.Run]
		parked := run != nil && run.entries[branch.Name] != nil
		if wasFull && !answered && err == nil && !parked && w.pendingReturn[branch.Name] == nil {
			// A queued task reconsidered only its task ref. The unchanged slot
			// would otherwise hide that ref forever after capacity returned.
			w.Mailbox.Reconsider(head.Name)
		}
		return answered, err
	}
	return false, nil
}

// resolvePollTimeout is the bound on one poll: the configured transfer window,
// and its default for a node assembled without one.
func (w *Worker) resolvePollTimeout() time.Duration {
	if w.TransferTimeout > 0 {
		return w.TransferTimeout
	}
	return time.Duration(public.DefaultExecutionTransferTimeout) * time.Second
}

// clearLeftoverRefs drops every coordination ref the cache holds, once, the
// first time the store is open.
//
// The refs a process fetched are the ones it removes again, and it knows them
// only while it runs: a node that was killed, or restarted after a crash,
// leaves refs nobody will ever remove, and each keeps a task's inputs or an
// output set reachable. The cache is dispensable and this process is its only
// user (worker.lock), and before the first poll nothing of this process's is
// in it, so the whole namespace goes. It happens here rather than when Serve
// starts because the store may not be open yet, and it happens only once
// because a store reopened later may already hold the inputs of a task in
// flight.
//
// The node claims the cache first, which removes the ref locks an ended
// process left there: one lock fails the whole removal, and keeps its ref
// from being fetched again for as long as the file stays. A lock too young to
// call abandoned is one a node restarted within abandonedRefLockAge of a kill
// can meet; the removal then waits for it to age, once and for at most
// abandonedRefLockAge, and is made again unless the node is stopping, also
// when the git that held the lock removed it itself meanwhile.
// A failure after that costs disk for as long as this process runs, which is
// worth a warning, unless the node is stopping.
func (w *Worker) clearLeftoverRefs(ctx context.Context) {
	if w.Cache == nil {
		return
	}
	mailbox, isGitMailbox := w.Mailbox.(*GitMailbox)
	var lastKept time.Time
	if isGitMailbox {
		var err error
		if lastKept, err = mailbox.claimStore(ctx); err != nil {
			if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
				outputLog.Debug(workerCacheNotClaimedMessage,
					logger.Err(err))
			}
		}
	}
	cleared, err := w.Cache.ClearTransportRefs(ctx)
	if err != nil && !lastKept.IsZero() && mailbox.awaitAbandonedRefLocks(ctx, lastKept) == nil {
		if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug(workerLeftoverRefsRetryMessage,
				logger.Err(err))
		}
		cleared, err = w.Cache.ClearTransportRefs(ctx)
	}
	if err != nil {
		w.warnUnlessStopping(ctx, err, "the coordination refs an earlier process fetched were not removed")
		return
	}
	if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug("the coordination refs an earlier process fetched were removed",
			logger.Int("refs", cleared))
	}
}

// warnUnlessStopping is the event a failure that costs the node disk until a
// later attempt succeeds is logged on: a warning, or a debug line once the
// node is stopping, when the failure is the stop's doing.
func (w *Worker) warnUnlessStopping(ctx context.Context, err error, message string) {
	level := logger.LevelWarn
	if ctx.Err() != nil {
		level = logger.LevelDebug
	}
	if outputLog := executionLogger(w.Log, level); outputLog.IsEnabled(level) {
		outputLog.Log(level, message, logger.Err(err))
	}
}

// handle decides what one moved branch is, and answers it when it is work
// this node may take.
//
// The order is the order of cost and of trust: the chain shape is free, the
// document is read under a ceiling and verified before it is parsed, and only
// then is anything it says believed. Every refusal is one warning naming the
// reason and never the contents, because a rejected message is exactly the
// input nobody has authenticated.
func (w *Worker) handle(ctx context.Context, head gitx.RemoteHead) (bool, error) {
	return w.handleObservedHead(ctx, head, false)
}

func (w *Worker) handleObservedHead(ctx context.Context, head gitx.RemoteHead, isProbeOnly bool) (bool, error) {
	if outputLog := executionLogger(w.Log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
		outputLog.Trace("coordination branch inspected",
			logger.Str("branch", head.Name),
			logger.Str("commit", head.OID))
	}
	if !IsBranchCarryingWork(head.Name) {
		// A prepared input state and a relayed result both appear in the
		// namespace addressed to this node, and neither is work: the first is a
		// repository tree and the second is another attempt's report. Reading
		// them would find no message of this protocol and report a branch this
		// run created as an assignment nobody could read, which is a warning an
		// operator cannot act on.
		if outputLog := executionLogger(w.Log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
			outputLog.Trace("transport branch skipped",
				logger.Str("branch", head.Name),
				logger.Str("commit", head.OID),
				logger.Str("kind", ResolveBranchKindHint(head.Name)))
		}
		return false, nil
	}
	tip, err := w.Mailbox.Inspect(ctx, head)
	if err != nil {
		// The branch's objects are here and this process could not make
		// anything of them, so the work on it is still work: the memo would
		// otherwise make one local failure mean "already dealt with" for a
		// tip that never moves again, and the run would wait out the task
		// deadline for an assignment sitting in the mailbox.
		w.Mailbox.Reconsider(head.Name)
		return false, err
	}
	if isProbeOnly && tip.Kind != MessageAssignment {
		w.Mailbox.Reconsider(head.Name)
		return false, nil
	}
	if tip.Kind == MessageCancel {
		// A withdrawal is the one message of another party this node acts on
		// outside a task's own wait: the work it names is running in a
		// goroutine of this process, and the poll is where the sentence
		// arrives.
		return w.observeWithdrawal(ctx, tip), nil
	}
	if ResolveWorkerAction(tip) != ActionClaim {
		w.reportIgnoredTip(tip)
		return false, nil
	}
	document, err := w.Mailbox.Read(ctx, tip, w.Report.Limits.MaxManifestBytes)
	if err != nil {
		return false, w.reportUnusable(tip, err)
	}
	var assignment Assignment
	if err := json.Unmarshal(document, &assignment); err != nil {
		w.reportRejection(tip, ReasonUnreadable)
		return false, nil
	}
	if isProbeOnly && assignment.Kind != KindProbe {
		w.Mailbox.Reconsider(head.Name)
		return false, nil
	}
	if reason := w.checkAssignment(assignment, tip); reason != "" {
		w.reportRejection(tip, reason)
		return false, nil
	}
	if (assignment.Kind == KindProbe || isFrameKind(assignment.Kind)) && !w.isStateOwned() {
		// Left exactly where the orchestrator put it, for the node that owns
		// the state folder now.
		return false, nil
	}
	if assignment.Kind == KindProbe {
		return true, w.answerProbe(ctx, tip, assignment)
	}
	// A preparation is a build frame and is executed as one: the kind says why
	// the run asked for it, not what the node does with it. A sweep task uses
	// the same machinery with nothing around its commands.
	if isFrameKind(assignment.Kind) {
		return w.takeTask(ctx, tip, assignment)
	}
	// The kinds that are not executed by this build belong to the gate that
	// executes them. Leaving the branch untouched is what keeps the work
	// queued for a node that can do it rather than consuming it here.
	if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug("assignment inspected",
			logger.Str("branch", tip.Branch),
			logger.Str("kind", assignment.Kind),
			logger.Str("run", assignment.Run),
			logger.Str("task", assignment.Task),
			logger.Int("attempt", assignment.Attempt))
	}
	return false, nil
}

// isStateOwned asks, before a claim, whether this process still owns its
// state folder, and records the refusal that stops the node when another
// process has written its id there. Claims are compare-and-swap pushes, so
// the two processes can never both claim one assignment; asking before every
// claim bounds how long they serve side by side to the claims already in
// flight.
func (w *Worker) isStateOwned() bool {
	if w.refusal != nil {
		return false
	}
	if w.VerifyOwner == nil {
		return true
	}
	err := w.VerifyOwner()
	if err == nil {
		return true
	}
	w.refusal = err
	if outputLog := executionLogger(w.Log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
		outputLog.Error("the worker state folder is claimed by another process; this node stops claiming work",
			logger.Err(err),
			logger.Str("code", CodeConfiguration),
			logger.Str("category", CategoryConfiguration))
	}
	return false
}

// isFrameKind reports whether an assignment of this kind is a frame this node
// runs: a build, a preparation, a configured stage or a sweep task.
func isFrameKind(kind string) bool {
	switch kind {
	case KindBuild, KindPrepare, KindStage, KindRun:
		return true
	default:
		return false
	}
}

// takeTask proposes one assignment to the first node and starts it only
// after an exact signed receipt. A full node leaves the assignment queued;
// an unanswered proposal keeps its slot and body until the first node settles
// it, so a transient response failure cannot start duplicate work.
func (w *Worker) takeTask(ctx context.Context, tip ChainTip, assignment Assignment) (bool, error) {
	if assignment.GraphRootOID != workerRuntimeNoIdentity {
		return workerRuntimeTaskNotClaimed, fmt.Errorf(workerRuntimeCompiledClaimPathError)
	}
	if w.pendingReturn[tip.Branch] != nil {
		return workerRuntimeTaskNotClaimed, nil
	}
	if run := w.parkedReturn[assignment.Run]; run != nil && run.entries[tip.Branch] != nil {
		return workerRuntimeTaskNotClaimed, nil
	}
	select {
	case w.slots <- struct{}{}:
	default:
		// Left exactly where the orchestrator put it, and forgotten by the
		// memo, so that the next poll offers it to this node again: nobody
		// else is going to move the branch on this node's behalf.
		w.Mailbox.Reconsider(tip.Branch)
		if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug("assignment left queued: this node is full",
				logger.Str("branch", tip.Branch),
				logger.Str("run", assignment.Run),
				logger.Str("task", assignment.Task))
		}
		return workerRuntimeTaskNotClaimed, nil
	}
	channel, err := w.returnChannelForTask(ctx, tip, assignment)
	if err != nil {
		<-w.slots
		return workerRuntimeTaskNotClaimed, fmt.Errorf(workerRuntimeReturnErrorFormat, err)
	}
	if w.ReturnSigner == nil {
		<-w.slots
		return workerRuntimeTaskNotClaimed, fmt.Errorf(workerRuntimeReturnSignerError)
	}
	claimCtx, stopClaim := context.WithTimeout(ctx, taskReportTimeout)
	defer stopClaim()
	page, err := channel.client.PollEvents(claimCtx, ChoreographyEventRequest{
		ChoreographyRunBinding: channel.binding, Node: w.Node, MaxEvents: workerRuntimeProbeEventPageSize})
	if err != nil {
		<-w.slots
		return workerRuntimeTaskNotClaimed, fmt.Errorf(workerRuntimeCapacityErrorFormat, err)
	}
	if page.Head.OID == workerRuntimeNoIdentity {
		<-w.slots
		return workerRuntimeTaskNotClaimed, fmt.Errorf(workerRuntimeEmptyCapacityError)
	}
	proposal := w.formatReturnClaim(returnClaimRequest{Binding: channel.binding,
		LedgerOID: page.Head.OID, Tip: tip, Assignment: assignment})
	if err := w.Seen.Persist(); err != nil {
		<-w.slots
		w.reconsiderOfferedTask(tip.Branch)
		return workerRuntimeTaskNotClaimed, err
	}
	lease, available, err := w.reserveNodeSlot(claimCtx, assignment, channel, proposal)
	if err != nil {
		<-w.slots
		return workerRuntimeTaskNotClaimed, err
	}
	if !available {
		<-w.slots
		w.reconsiderOfferedTask(tip.Branch)
		return workerRuntimeTaskNotClaimed, nil
	}
	receipt, settled, err := w.submitReturnClaim(claimCtx, channel, proposal)
	if settled {
		if receipt.Refused {
			settleCtx, done := context.WithTimeout(context.WithoutCancel(ctx), taskReportTimeout)
			defer done()
			if err := w.releaseNodeSlot(settleCtx, lease, receipt.FenceOID); err != nil {
				return workerRuntimeTaskNotClaimed, err
			}
			<-w.slots
			w.parkRefusedClaim(parkedClaimRequest{Channel: channel, Branch: tip.Branch,
				Assignment: assignment, Receipt: receipt})
			return workerRuntimeTaskNotClaimed, nil
		}
		var done bool
		var progress bool
		progress, done, err = w.startReturnedClaim(returnedClaimStart{
			LookupContext: claimCtx, TaskContext: ctx, Tip: tip,
			Assignment: assignment, ClaimOID: receipt.OID, Held: []NodeSlotLease{lease},
		})
		if done {
			return progress, err
		}
	}
	if w.pendingReturn == nil {
		w.pendingReturn = make(map[string]*pendingReturnClaim)
	}
	w.pendingReturn[tip.Branch] = &pendingReturnClaim{
		tip: tip, assignment: assignment, proposal: proposal, lease: lease,
	}
	if outputLog := executionLogger(w.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
		outputLog.Warn(workerRuntimeClaimUnsettledMessage,
			logger.Err(err),
			logger.Str(workerRuntimeBranchLogField, tip.Branch))
	}
	return workerRuntimeTaskNotClaimed, nil
}

// claimedTaskStart is a claim this node holds and is about to run, with its
// checkout when it was materialized while the claim was confirmed. A start
// that fails leaves that checkout to the caller.
type claimedTaskStart struct {
	Context    context.Context
	Tip        ChainTip
	Assignment Assignment
	Claimed    string
	Held       []NodeSlotLease
	Ahead      *checkoutAhead
	// DeadlineFrom, when set, is when the task's deadline starts instead of
	// its start: a claim held ahead counts it from its grant.
	DeadlineFrom time.Time
	// IsCommandRefused starts the attempt only to report it as failed
	// before its inputs, with no command.
	IsCommandRefused bool
	// ClaimsAhead is whether the task's run admits claims held ahead.
	ClaimsAhead bool
}

func (w *Worker) startClaimedTaskWith(start claimedTaskStart) (bool, error) {
	ctx, tip, assignment, claimed, held := start.Context, start.Tip, start.Assignment, start.Claimed, start.Held
	if outputLog := executionLogger(w.Log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
		outputLog.Info("task claimed",
			logger.Str("branch", tip.Branch),
			logger.Str("commit", claimed),
			logger.Str("run", assignment.Run),
			logger.Str("task", assignment.Task),
			logger.Int("attempt", assignment.Attempt),
			logger.Str("kind", assignment.Kind))
	}
	// Remembered before the work starts: an attempt this node took on and then
	// failed to report must not be taken on again.
	if err := w.Seen.Record(assignment.Run, assignment.Task, assignment.Attempt, time.Now()); err != nil {
		// The accepted claim remains pending with its exact proposal and slot.
		// A later poll may repair the record, but no command may start yet.
		return false, err
	}
	// The task's own context is created here rather than inside the goroutine
	// because the party that cancels it is this one: a withdrawal arrives on
	// the poll, and the cancellation has to be reachable from it.
	bounded, stop := resolveTaskDeadlineFrom(ctx, assignment.DeadlineSeconds, start.DeadlineFrom)
	task := &claimedTask{assignment: assignment, tip: tip, claimed: claimed,
		stop: stop, expectedTip: claimed, finalityCtx: ctx, servingCtx: w.servingCtx, ahead: start.Ahead,
		commandEnd: make(chan struct{}), isCommandRefused: start.IsCommandRefused,
		isHeldAhead: !start.DeadlineFrom.IsZero(), claimsAhead: start.ClaimsAhead}
	if len(held) != workerRuntimeNoActiveWork {
		task.slotLease = held[workerRuntimeFirstHeldLeaseIndex]
	}
	forget := w.registerClaim(task)
	w.running.Add(1)
	w.beginTask()
	go func() {
		defer w.running.Done()
		defer w.endTask()
		// After the slot: the next task does not wait for the removal.
		defer task.releaseCheckout()
		defer w.releaseTaskSlot(task)
		defer forget()
		defer stop()
		defer w.recoverTask(ctx, task)
		defer w.settleCommandEnd(task)
		w.answerTask(ctx, bounded, task)
	}()
	return true, nil
}

// recoverTask contains a panic of one task to that task.
//
// The node carries on serving its other tasks. What the run hears depends on
// how far the task got: a task whose command never started reports a failure,
// or acknowledges a withdrawal it was sent, because nothing irreversible
// happened; a task whose command started reports nothing, because only the
// orchestrator's own unknown-outcome path may decide what a started
// publication came to.
func (w *Worker) recoverTask(ctx context.Context, task *claimedTask) {
	recovered := recover()
	if recovered == nil {
		return
	}
	assignment := task.assignment
	log := w.Log.With().Str("run", assignment.Run).Str("task", assignment.Task).
		Int("attempt", assignment.Attempt).Str("branch", task.tip.Branch).Logger()
	if outputLog := executionLogger(log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
		outputLog.Error("the task failed unexpectedly",
			logger.Str("panic", fmt.Sprint(recovered)),
			logger.Str("code", CodeIntegrity),
			logger.Str("category", CategoryIntegrity))
	}
	if assignment.Frame.hasSpans() {
		if _, unsettled := task.commandEndState(); unsettled {
			task.release = nil
			w.rememberTaskReturnFailure(script.ErrProcessGroupUnsettled)
			return
		}
	}
	cancel, _, isCommandStarted := task.readProgress()
	// The checkout goes once the run was told, where nothing of the task
	// can still run in it: its command never started or its process group
	// is known stopped. A command the panic interrupted leaves its folder
	// for the next start of the node to clear.
	if isCommandStarted && !task.hasEndedProcessGroup() {
		task.release = nil
	}
	if isCommandStarted {
		return
	}
	if cancel != "" {
		w.acknowledgeCancellation(ctx, task, log)
		return
	}
	reportCtx, done := context.WithTimeout(context.WithoutCancel(ctx), taskReportTimeout)
	defer done()
	_, err := w.returnTaskResult(reportCtx, task, Result{
		Header: w.formatReplyHeader(assignment.Header), Assignment: task.claimed,
		Status: StatusFailed, FailedPart: resolveCancelledPhase(task.readPhase()),
		Platform: Platform{OS: w.Report.OS, Arch: w.Report.Arch, Dispat: w.Report.Dispat},
	}, nil)
	if err != nil {
		w.rememberTaskReturnFailure(err)
		if outputLog := executionLogger(log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
			outputLog.Error("the failed task could not be reported",
				logger.Err(err),
				logger.Str("code", CodeTransport),
				logger.Str("category", CategoryTransportCleanup))
		}
	}
}

// answerTask runs one claimed assignment and reports what became of it.
//
// The report goes out on a context detached from the run's, bounded by its own
// deadline: a node asked to stop has already had its commands killed by that
// same cancellation, and the one thing it still owes is the sentence saying so.
func (w *Worker) answerTask(ctx context.Context, bounded context.Context, task *claimedTask) {
	assignment, tip := task.assignment, task.tip
	log := w.Log.With().Str("run", assignment.Run).
		Str("task", assignment.Task).Int("attempt", assignment.Attempt).
		Str("branch", tip.Branch).Logger()
	outcome := w.runTask(bounded, task, log)
	if outcome.unsettledEffects {
		w.rememberTaskReturnFailure(script.ErrProcessGroupUnsettled)
		if outputLog := executionLogger(log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
			outputLog.Error(workerRuntimeProcessGroupUnsettledMessage,
				logger.Err(script.ErrProcessGroupUnsettled))
		}
		return
	}
	task.markProcessGroupEnded()
	if cancel, _, _ := task.readProgress(); cancel != "" {
		// The run withdrew the attempt and is waiting to hear that nothing of
		// it is running any more. The commands are gone by now, because the
		// runner kills the process group and waits for it, so the
		// acknowledgement is a statement about this machine rather than a
		// promise: it is the attempt's terminal message, and no result follows
		// it.
		w.acknowledgeCancellation(ctx, task, log)
		return
	}
	if outcome.isAnswered {
		// The attempt is already terminal on the branch: a withdrawal this node
		// acknowledged is the answer, and a result written on top of it would be
		// a second answer to a question both parties have settled.
		if outputLog := executionLogger(log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
			outputLog.Info("task finished",
				logger.Str("status", outcome.status))
		}
		return
	}
	if ctx.Err() != nil && outcome.status != StatusSucceeded {
		// The commands died of the stop rather than of anything about the
		// package, which is a different thing for the run to hear.
		outcome.status, outcome.failedPart = StatusCancelled, ""
	} else if bounded.Err() != nil && outcome.status != StatusSucceeded {
		// The assignment's own deadline, enforced by this node on its own
		// clock: the work stopped because of the bound the run stated and not
		// because of anything about the package (§28.6).
		outcome.failedPart = release.PartDeadline
		if outputLog := executionLogger(log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
			outputLog.Warn("the task reached the deadline its assignment stated and was ended here",
				logger.Str("code", CodeIntegrity),
				logger.Str("category", CategoryIntegrity))
		}
	}
	exports := outcome.transportExports
	if exports == nil {
		exports = formatExports(outcome.exports)
	}
	report := Result{
		Header:      w.formatReplyHeader(assignment.Header),
		Assignment:  task.claimed,
		Status:      outcome.status,
		FailedPart:  outcome.failedPart,
		Exit:        outcome.exit,
		Reason:      string(outcome.reason),
		Platform:    Platform{OS: w.Report.OS, Arch: w.Report.Arch, Dispat: w.Report.Dispat},
		Exports:     exports,
		Outputs:     outcome.outputs,
		StrayWrites: outcome.strayWrites,
	}
	carried := carriedOutputs(outcome.outputs)
	reportCtx, done := context.WithTimeout(context.WithoutCancel(ctx),
		w.resolveReportTimeout(len(carried) > 0))
	defer done()
	reported, err := w.returnTaskResult(reportCtx, task, report, carried)
	if errors.Is(err, errResultWithdrawn) || errors.Is(err, errResultDecidedElsewhere) {
		return
	}
	if err != nil && w.acknowledgeResultWithdrawal(reportCtx, task, task.claimed, log) {
		return
	}
	if err != nil {
		w.rememberTaskReturnFailure(err)
		if outputLog := executionLogger(log, logger.LevelError); outputLog.IsEnabled(logger.LevelError) {
			outputLog.Error("the task result could not be reported",
				logger.Err(err),
				logger.Str("code", CodeTransport),
				logger.Str("category", CategoryTransportCleanup))
		}
		// The checkout is removed once this returns: the watch holds only
		// the lease.
		w.watchFailedReturn(task, log)
		return
	}
	if outputLog := executionLogger(log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
		outputLog.Info("task finished",
			logger.Str("commit", reported),
			logger.Str("status", outcome.status),
			logger.Int("strayWrites", outcome.strayWrites))
	}
}

// acknowledgeResultWithdrawal recognizes an exact Cancel that arrived after
// the task's last progress check. The command processes have ended, so the
// signed Cancel can be acknowledged. A transport error alone proves no such
// cancellation and never authorizes a different result body.
func (w *Worker) acknowledgeResultWithdrawal(ctx context.Context, task *claimedTask,
	resultLease string, log zerolog.Logger) bool {
	if w == nil || w.Mailbox == nil || task == nil {
		return workerRuntimeNoWithdrawal
	}
	head, err := w.Mailbox.Reread(ctx, task.tip.Branch)
	var answer ChainTip
	if err == nil && head.OID != workerRuntimeNoIdentity {
		answer, err = w.Mailbox.Inspect(ctx, head)
	}
	if err != nil || answer.Kind != MessageCancel || answer.PreviousOID != resultLease {
		answer, err = w.readRetainedPickupCancellation(ctx, task)
	}
	if err != nil || answer.Kind != MessageCancel || answer.PreviousOID != resultLease {
		return workerRuntimeNoWithdrawal
	}
	if reason := w.checkWithdrawal(ctx, answer, task.tip, resultLease, task.assignment); reason != "" {
		w.reportRejection(answer, reason)
		return false
	}
	if !task.withdraw(answer.OID) {
		withdrawn, _, _ := task.readProgress()
		if withdrawn != answer.OID {
			return false
		}
	}
	if outputLog := executionLogger(log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug("the result lease lost to this attempt's withdrawal; acknowledging completed work",
			logger.Str("commit", answer.OID))
	}
	w.writeCancellationAcknowledgement(ctx, task, log)
	return true
}

// resolveReportTimeout bounds a finished task's return. An output pack can
// take the configured transfer window; a result without outputs gets the
// shorter bound.
func (w *Worker) resolveReportTimeout(isCarryingOutputs bool) time.Duration {
	if isCarryingOutputs && w.TransferTimeout > taskReportTimeout {
		return w.TransferTimeout
	}
	return taskReportTimeout
}

// checkAssignment applies the acceptance rules to one assignment: the ones
// every message is held to, and the one that is this node's own memory.
func (w *Worker) checkAssignment(assignment Assignment, tip ChainTip) RejectReason {
	if reason := CheckHeaderVersion(HeaderVersionCheck{Header: assignment.Header,
		Binding: Binding{Node: w.Node, Branch: tip.Branch}, Now: time.Now(), Version: assignment.Protocol}); reason != workerRuntimeNoIdentity {
		return reason
	}
	if w.Seen.IsSeen(assignment.Run, assignment.Task, assignment.Attempt) {
		return ReasonReplay
	}
	if assignment.Kind == KindPublish || assignment.Permits.Publish || assignment.Permits.NativeRefs ||
		(assignment.Kind == KindStage && assignment.Stage == StagePublish) {
		return ReasonPermit
	}
	if assignment.Frame.hasSpans() && assignment.Protocol != ChoreographyProtocolVersion {
		return ReasonUnreadable
	}
	if assignment.Kind == KindStage && !isStageName(assignment.Stage) {
		// A frame whose stage has no name would run its hooks as `before` and
		// `post`, which no configuration ever wrote.
		return ReasonUnreadable
	}
	return ""
}

// answerProbe claims the branch and reports what this node is.
//
// A probe runs no command, so it is answered inline and takes no capacity
// slot: it is a question about the node rather than work for it, and a node
// whose capacity was full would otherwise be unable to say so.
func (w *Worker) answerProbe(ctx context.Context, tip ChainTip, assignment Assignment) error {
	if w.ReturnSigner == nil {
		return fmt.Errorf(workerRuntimeProbeSignerError)
	}
	return w.answerProbeByReturn(ctx, tip, assignment)
}

func (w *Worker) answerProbeByReturn(ctx context.Context, tip ChainTip, assignment Assignment) error {
	var bootstrap *RunBootstrap
	if assignment.Protocol == ChoreographyProtocolVersion {
		verified, pinned, err := w.verifyPinnedProbe(ctx, tip.OID)
		if w.refuseUnsupportedMode(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if pinned.CoordinationEndpoint != w.Endpoint {
			return errors.New(workerProbeMailboxEndpointMismatchError)
		}
		assignment, bootstrap = *verified, &pinned
	}
	if assignment.ReturnEndpoint == workerRuntimeNoIdentity || assignment.ReturnCertSHA256 == workerRuntimeNoIdentity ||
		assignment.GraphDigest == workerRuntimeNoIdentity {
		return fmt.Errorf(workerRuntimeProbeIdentityError)
	}
	binding := ChoreographyRunBinding{Run: assignment.Run, Generation: assignment.Generation,
		PlanDigest: assignment.PlanDigest, GraphDigest: assignment.GraphDigest}
	channel, err := w.prepareReturnChannel(binding, assignment.ReturnEndpoint, assignment.ReturnCertSHA256)
	if err != nil {
		return err
	}
	if bootstrap != nil {
		if channel.bootstrapOID != workerRuntimeNoIdentity && channel.bootstrapOID != assignment.BootstrapOID {
			w.closeUnrememberedReturnChannel(channel)
			return fmt.Errorf(workerRuntimeProbeBootstrapError)
		}
		channel.bootstrapOID, channel.bootstrap = assignment.BootstrapOID, bootstrap
	}
	probeCtx, stopProbe := context.WithTimeout(ctx, taskReportTimeout)
	defer stopProbe()
	if err := w.Seen.Persist(); err != nil {
		w.closeUnrememberedReturnChannel(channel)
		w.Mailbox.Reconsider(tip.Branch)
		return err
	}
	report := w.Report
	report.Protocol = assignment.Protocol
	receipt, err := channel.client.SubmitProbe(probeCtx, ChoreographyProbeReply{
		ChoreographyRunBinding: binding, Node: w.Node, Branch: tip.Branch,
		AssignmentOID: tip.OID, Report: report,
	})
	if err != nil {
		w.closeUnrememberedReturnChannel(channel)
		w.Mailbox.Reconsider(tip.Branch)
		return &unansweredProbeError{err: fmt.Errorf(workerRuntimeProbeReturnErrorFormat, err)}
	}
	if !receipt.Accepted || receipt.OID == workerRuntimeNoIdentity {
		w.closeUnrememberedReturnChannel(channel)
		return &unansweredProbeError{err: fmt.Errorf(workerRuntimeProbeReceiptError)}
	}
	// The accepted roster entry survives a later replay-record failure. Keep
	// its authenticated channel so a repaired record can resume this run;
	// the claim gate still requires persistence before any new work.
	w.rememberReturnChannel(channel)
	answeredAt := time.Now()
	w.recordAnsweredProbe(ctx, assignment, bootstrap, answeredAt)
	if err := w.Seen.Record(assignment.Run, assignment.Task, assignment.Attempt, answeredAt); err != nil {
		return err
	}
	if outputLog := executionLogger(w.Log, logger.LevelInfo); outputLog.IsEnabled(logger.LevelInfo) {
		outputLog.Info(workerRuntimePreflightDoneMessage,
			logger.Str(workerRuntimeBranchLogField, tip.Branch),
			logger.Str(workerRuntimeCommitLogField, receipt.OID),
			logger.Str("run", assignment.Run),
			logger.Str("task", assignment.Task),
			logger.Int("attempt", assignment.Attempt),
			logger.Str(workerRuntimeStatusLogField, StatusSucceeded))
	}
	return nil
}

const workerProbeMailboxEndpointMismatchError = "execution: signed preflight coordination endpoint differs from this node's configured mailbox endpoint"

type pinnedProbeVerifier interface {
	ReadVerifiedPinnedProbe(context.Context, string, int64, int64) (*Assignment, RunBootstrap, error)
}

func (w *Worker) verifyPinnedProbe(ctx context.Context, oid string) (*Assignment, RunBootstrap, error) {
	verifier, ok := w.Mailbox.(pinnedProbeVerifier)
	if !ok || w.Report.Limits.MaxManifestBytes <= workerRuntimeNoActiveWork ||
		w.Report.Limits.MaxPackBytes <= workerRuntimeNoActiveWork {
		return nil, RunBootstrap{}, fmt.Errorf(workerRuntimePinnedProbeError)
	}
	assignment, bootstrap, err := verifier.ReadVerifiedPinnedProbe(ctx, oid,
		w.Report.Limits.MaxManifestBytes, w.Report.Limits.MaxPackBytes)
	if err != nil {
		return nil, RunBootstrap{}, fmt.Errorf(workerRuntimeBootstrapErrorFormat, err)
	}
	return assignment, bootstrap, nil
}

func (w *Worker) prepareReturnChannel(binding ChoreographyRunBinding, endpoint, certSHA256 string) (*workerReturnChannel, error) {
	w.returnMu.RLock()
	prior := w.returnChannels[binding.Run]
	w.returnMu.RUnlock()
	if prior != nil && (prior.binding != binding || prior.endpoint != endpoint || prior.certSHA256 != certSHA256) {
		return nil, fmt.Errorf(workerRuntimeReturnIdentityError)
	}
	if prior != nil {
		return prior, nil
	}
	client, err := NewChoreographyReturnClient(ReturnClientOptions{BaseURL: endpoint,
		PinnedCertSHA256: certSHA256, Signer: w.ReturnSigner, Binding: binding,
		MaxResultBytes: w.Report.Limits.MaxPackBytes, Log: w.Log})
	if err != nil {
		return nil, err
	}
	return &workerReturnChannel{binding: binding, endpoint: endpoint, certSHA256: certSHA256, client: client}, nil
}

func (w *Worker) rememberReturnChannel(channel *workerReturnChannel) {
	w.returnMu.Lock()
	defer w.returnMu.Unlock()
	if w.returnChannels == nil {
		w.returnChannels = make(map[string]*workerReturnChannel)
	}
	if prior := w.returnChannels[channel.binding.Run]; prior != nil {
		if prior == channel {
			return
		}
		prior.client.Close()
	}
	w.returnChannels[channel.binding.Run] = channel
}

func (w *Worker) closeUnrememberedReturnChannel(channel *workerReturnChannel) {
	w.returnMu.RLock()
	remembered := w.returnChannels[channel.binding.Run] == channel
	w.returnMu.RUnlock()
	if !remembered {
		channel.client.Close()
	}
}

// returnChannelForTask restores a v3 channel after a serving-node restart.
// The probe may already be in Seen, or its ref may have been retired; neither
// is authority for an ambient URL. The offered task's signed ancestry keeps
// the exact bootstrap, endpoint and TLS pin reachable without answering the
// probe twice or trusting a moving configuration value.
func (w *Worker) returnChannelForTask(ctx context.Context, tip ChainTip,
	assignment Assignment) (*workerReturnChannel, error) {
	w.returnMu.RLock()
	prior := w.returnChannels[assignment.Run]
	w.returnMu.RUnlock()
	if prior != nil || assignment.Protocol != ChoreographyProtocolVersion {
		return w.returnChannelFor(assignment)
	}
	if w.ReturnSigner == nil || w.Report.Limits.MaxManifestBytes <= workerRuntimeNoActiveWork ||
		w.Report.Limits.MaxPackBytes <= workerRuntimeNoActiveWork || assignment.BootstrapOID == workerRuntimeNoIdentity ||
		assignment.GraphDigest == workerRuntimeNoIdentity || assignment.Branch != tip.Branch || tip.OID == workerRuntimeNoIdentity {
		return nil, fmt.Errorf(workerRuntimeTaskAuthorityError)
	}
	mailbox, ok := w.Mailbox.(*GitMailbox)
	if !ok {
		return nil, fmt.Errorf(workerRuntimeTaskReaderError)
	}
	view, err := mailbox.OpenCarriedAssignment(ctx, tip.OID, w.Report.Limits.MaxManifestBytes)
	if err != nil {
		return nil, fmt.Errorf(workerRuntimeTaskCarrierErrorFormat, err)
	}
	if view == nil || !reflect.DeepEqual(view.Assignment, assignment) {
		return nil, fmt.Errorf(workerRuntimeTaskCarrierError)
	}
	bootstrap, err := mailbox.ReadChoreographyBootstrap(ctx, assignment.BootstrapOID,
		w.Report.Limits.MaxManifestBytes, w.Report.Limits.MaxPackBytes)
	if err != nil {
		return nil, fmt.Errorf(workerRuntimeTaskBootstrapFormat, err)
	}
	binding := ChoreographyRunBinding{Run: assignment.Run, Generation: assignment.Generation,
		PlanDigest: assignment.PlanDigest, GraphDigest: assignment.GraphDigest}
	if !DistributionMode(bootstrap.Mode).IsValid() || bootstrap.ChoreographyRunBinding != binding ||
		bootstrap.CoordinationEndpoint != w.Endpoint ||
		bootstrap.ReturnEndpoint == workerRuntimeNoIdentity || bootstrap.ReturnCertSHA256 == workerRuntimeNoIdentity {
		return nil, fmt.Errorf(workerRuntimeTaskReturnIdentity)
	}
	channel, err := w.prepareReturnChannel(binding, bootstrap.ReturnEndpoint, bootstrap.ReturnCertSHA256)
	if err != nil {
		return nil, err
	}
	channel.bootstrapOID, channel.bootstrap = assignment.BootstrapOID, &bootstrap
	w.rememberReturnChannel(channel)
	return channel, nil
}

func (w *Worker) returnChannelFor(assignment Assignment) (*workerReturnChannel, error) {
	w.returnMu.RLock()
	channel := w.returnChannels[assignment.Run]
	w.returnMu.RUnlock()
	if channel == nil || channel.binding.Generation != assignment.Generation ||
		channel.binding.PlanDigest != assignment.PlanDigest ||
		assignment.Protocol == ChoreographyProtocolVersion &&
			(channel.bootstrap == nil || !isChoreographyBootstrapPolicySigned(*channel.bootstrap) ||
				channel.bootstrapOID != assignment.BootstrapOID ||
				assignment.GraphDigest != channel.binding.GraphDigest ||
				channel.bootstrap.ChoreographyRunBinding != channel.binding ||
				channel.bootstrap.CoordinationEndpoint != w.Endpoint) ||
		assignment.Protocol == ProtocolVersion && channel.bootstrap != nil {
		return nil, fmt.Errorf(workerRuntimeTaskPreflightError)
	}
	return channel, nil
}

func (w *Worker) closeReturnChannels() {
	w.returnMu.Lock()
	defer w.returnMu.Unlock()
	for _, channel := range w.returnChannels {
		channel.client.Close()
	}
	w.returnChannels = nil
}

// carriedOutputs is what a result carries beside itself: the tree of the
// files it describes, so that the one push that reports the task also sends
// the bytes of it. A task that produced nothing carries nothing.
func carriedOutputs(manifest *OutputManifest) []gitx.TreeEntry {
	if manifest == nil {
		return nil
	}
	return []gitx.TreeEntry{
		{Mode: gitx.TreeModeDir, Type: "tree", OID: manifest.OutputTree, Name: outputsDir},
	}
}

// formatReplyHeader is the header of everything this node writes back: the
// work's own identity as the assignment stated it, this node's protocol
// version, and this moment.
func (w *Worker) formatReplyHeader(assignment Header) Header {
	return Header{
		Protocol:   assignment.Protocol,
		Kind:       assignment.Kind,
		Run:        assignment.Run,
		PlanDigest: assignment.PlanDigest,
		Task:       assignment.Task,
		Attempt:    assignment.Attempt,
		Generation: assignment.Generation,
		Node:       w.Node,
		Branch:     assignment.Branch,
		IssuedAt:   time.Now().UTC().Format(time.RFC3339),
	}
}

// reportUnusable turns a failed read into either a refusal this node reports
// and carries on from, or a transport failure the loop recovers from.
func (w *Worker) reportUnusable(tip ChainTip, err error) error {
	reason := RejectionReason(err)
	if reason == "" {
		// Not a message this protocol refuses but a read that failed, so the
		// branch is still unread and the next poll has to offer it again.
		w.Mailbox.Reconsider(tip.Branch)
		return err
	}
	w.reportRejection(tip, reason)
	return nil
}

// reportIgnoredTip says why a branch was left alone.
//
// Three cases, and they are told apart because they mean three different
// things to whoever is reading the log. A tip carrying no message at all, and
// an assignment written onto a chain no legal sequence of pushes could have
// produced, are both somebody writing into this node's mailbox and are
// warnings. Everything else is the protocol working: a branch this node
// already answered, or a step it does not write.
func (w *Worker) reportIgnoredTip(tip ChainTip) {
	if tip.Kind == "" && !tip.isProtocol {
		// A commit carrying nothing of this protocol at all is a prepared
		// input state, which is what the source of every dispatched task sits
		// on and is an ordinary thing to find in a mailbox.
		if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
			outputLog.Debug("input state inspected",
				logger.Str("branch", tip.Branch),
				logger.Str("commit", tip.OID))
		}
		return
	}
	if tip.Kind == "" {
		w.reportRejection(tip, ReasonUnreadable)
		return
	}
	if tip.Kind == MessageAssignment {
		w.reportRejection(tip, ReasonChain)
		return
	}
	if outputLog := executionLogger(w.Log, logger.LevelDebug); outputLog.IsEnabled(logger.LevelDebug) {
		outputLog.Debug("assignment inspected",
			logger.Str("branch", tip.Branch),
			logger.Str("commit", tip.OID),
			logger.Str(messageKindLogField, string(tip.Kind)))
	}
}

// reportRejection writes the one line a refused message produces: which
// branch, which commit, and why. Never what it said.
func (w *Worker) reportRejection(tip ChainTip, reason RejectReason) {
	if outputLog := executionLogger(w.Log, logger.LevelWarn); outputLog.IsEnabled(logger.LevelWarn) {
		outputLog.Warn("assignment rejected",
			logger.Str("branch", tip.Branch),
			logger.Str("commit", tip.OID),
			logger.Str("reason", string(reason)),
			logger.Str("code", CodeAuthority),
			logger.Str("category", CategoryAuthority))
	}
}

// FormatNodeReport is a node's description of itself, assembled once at
// startup from the process rather than from the configuration alone: the
// platform is what this binary runs on, and the capacity and the ceilings are
// what its configuration allows.
func FormatNodeReport(version, gitVersion string, capacity int, limits TransferLimits) NodeReport {
	return NodeReport{
		Protocol:   ProtocolVersion,
		Dispat:     version,
		OS:         runtime.GOOS,
		Arch:       runtime.GOARCH,
		Capacity:   capacity,
		GitVersion: gitVersion,
		Limits:     limits,
	}
}
