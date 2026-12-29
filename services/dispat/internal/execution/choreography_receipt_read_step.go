// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"github.com/yohimik/kit/pkg/logger"
	"slices"
)

const (
	// choreographyReceiptCommitObjectType is the object type of a task
	// branch tip, and choreographyReceiptBlobObjectType that of a message's
	// document and signature.
	choreographyReceiptCommitObjectType = "commit"
	choreographyReceiptBlobObjectType   = "blob"

	choreographyReceiptTipDecisionMessage = "receipt branch tip read here or fetched"
	choreographyReceiptRefetchMessage     = "a receipt branch read here could not be walked; it is fetched and walked again"
	choreographyReceiptBranchLogField     = "branch"
	choreographyReceiptTipLogField        = "tip"
	choreographyReceiptReasonLogField     = "reason"

	// The reasons a listed tip is read here (indexed, reservation) or fetched.
	choreographyReceiptTipIndexedReason               = "indexed task commit held here"
	choreographyReceiptTipReservationReason           = "reservation held here"
	choreographyReceiptTipUnknownBranchReason         = "fetched: no task has this branch"
	choreographyReceiptTipAbsentReason                = "fetched: the tip commit is not held here"
	choreographyReceiptTipNotIndexedReason            = "fetched: the tip is no indexed task commit"
	choreographyReceiptTipReservationIncompleteReason = "fetched: the reservation's objects are not all held here"
)

// receiptReadStep coalesces the receipt lookups of one Result admission
// with a continuation: the continuation's claim is looked up on its task
// branch and the Result on its own, each once a listing and a fetch. The
// step lists both branches in one listing and fetches them in one fetch.
//
// The answer stands only while this process has written nothing: every
// write of a canonical task branch is a ledger transaction of this first
// node, so a step whose listing was made at the ledger tip the process still
// holds sees what a new listing would. Once the ledger moved, or while a
// transaction whose outcome is unknown is pending, the next lookup lists and
// fetches again.
type receiptReadStep struct {
	branches  []string
	ledgerTip string
	tips      map[string]string
	// heldHere marks the branches whose tip was read from this checkout's
	// own store without a fetch.
	heldHere map[string]bool
}

type receiptReadStepKey struct{}

// withReceiptReadStep starts one admission's receipt step over branches.
func withReceiptReadStep(ctx context.Context, branches ...string) context.Context {
	return context.WithValue(ctx, receiptReadStepKey{}, &receiptReadStep{branches: branches})
}

// findReceiptReadStep answers the step ctx carries for branch, and nil when
// there is none or it does not cover branch.
func findReceiptReadStep(ctx context.Context, branch string) *receiptReadStep {
	step, _ := ctx.Value(receiptReadStepKey{}).(*receiptReadStep)
	if step == nil || !slices.Contains(step.branches, branch) {
		return nil
	}
	return step
}

// receiptLookupRead is how one receipt lookup reads its task branch:
// isFetchForced asks for a fetch whatever the tip, isHeldHere answers that
// the tip was read from this checkout's own store without one, and isWalked
// that the walk of the branch finished, so a later failure, such as a
// failed read of the ledger, is not one an absent object caused.
type receiptLookupRead struct {
	isFetchForced bool
	isHeldHere    bool
	isWalked      bool
}

// readReceiptBranch is where a receipt lookup's task branch sits on the
// remote, fetched when it exists and its tip is not already held here
// (isReceiptTipHeld): from the step while the ledger is where the step read
// it, otherwise from one listing and one fetch of every such branch of the
// step. A forced read lists and fetches the branch on its own.
func (g *GitChoreographyPersist) readReceiptBranch(ctx context.Context, branch string,
	read *receiptLookupRead) (string, error) {
	step := findReceiptReadStep(ctx, branch)
	if step == nil || read.isFetchForced {
		return g.readAndFetchReceiptBranch(ctx, branch, read)
	}
	ledgerTip, isSettled := g.settledLedgerTip()
	if !isSettled {
		return g.readAndFetchReceiptBranch(ctx, branch, read)
	}
	if step.tips != nil && step.ledgerTip == ledgerTip {
		read.isHeldHere = step.heldHere[branch]
		return step.tips[branch], nil
	}
	m := g.opts.Mailbox
	tips, err := m.readRemoteTips(ctx, step.branches)
	if err != nil {
		return choreographyGitAbsentState, err
	}
	heldHere := make(map[string]bool, len(step.branches))
	toFetch := make([]string, 0, len(step.branches))
	for _, stepBranch := range step.branches {
		if g.isReceiptTipHeld(ctx, stepBranch, tips[stepBranch]) {
			heldHere[stepBranch] = tips[stepBranch] != choreographyGitAbsentState
			continue
		}
		toFetch = append(toFetch, stepBranch)
	}
	if err := m.fetchRefBatches(ctx, toFetch); err != nil {
		return choreographyGitAbsentState, err
	}
	step.tips, step.heldHere, step.ledgerTip = tips, heldHere, ledgerTip
	read.isHeldHere = heldHere[branch]
	return tips[branch], nil
}

// readAndFetchReceiptBranch is one lookup's own listing and, where its tip is
// not already held here (isReceiptTipHeld) or the read is forced, fetch.
func (g *GitChoreographyPersist) readAndFetchReceiptBranch(ctx context.Context, branch string,
	read *receiptLookupRead) (string, error) {
	m := g.opts.Mailbox
	oid, err := m.readRemoteTip(ctx, branch)
	if err != nil {
		return choreographyGitAbsentState, err
	}
	if oid == choreographyGitAbsentState {
		return oid, nil
	}
	if !read.isFetchForced && g.isReceiptTipHeld(ctx, branch, oid) {
		read.isHeldHere = true
		return oid, nil
	}
	if err := m.fetchRefs(ctx, []string{branch}); err != nil {
		return choreographyGitAbsentState, err
	}
	return oid, nil
}

// settledLedgerTip is the ledger tip this process holds, and false while a
// transaction it pushed has no known outcome: its refs may have moved.
func (g *GitChoreographyPersist) settledLedgerTip() (string, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.ledgerTip, g.pending == nil
}

// isReceiptTipHeld reports whether a receipt lookup can read the listed tip
// of a canonical task branch from this checkout's own store without fetching
// it. The tip is still the one the listing just read from the remote, so the
// receipt read is the durable one; only the copy of objects already held
// here is skipped. A tip is taken as held when the remote holds no such
// branch; when it is a commit here that is the task commit of a settled
// ledger event this process indexed, because every ledger commit names its
// event's task commit as a parent and this process holds a ledger commit
// with every object it reaches (it wrote the objects before pushing the
// transaction, or a replay fetched the ledger with its closure); or when it
// is the task's reservation and the objects its verification reads, the
// reservation's message and the bootstrap's tree, are all present. Any other
// tip is fetched. Only the indexed tip's commit is checked here, not its
// whole closure: where a deeper object is gone after all (a prune with a
// short expiry, a damaged store), the lookup's walk fails and LookupReceipt
// fetches the branch and walks it again.
func (g *GitChoreographyPersist) isReceiptTipHeld(ctx context.Context, branch, oid string) bool {
	if oid == choreographyGitAbsentState {
		return true
	}
	reason := g.findReceiptTipHeldReason(ctx, branch, oid)
	if outputLog := executionLogger(g.opts.Mailbox.log, logger.LevelTrace); outputLog.IsEnabled(logger.LevelTrace) {
		outputLog.Trace(choreographyReceiptTipDecisionMessage,
			logger.Str(choreographyReceiptBranchLogField, branch),
			logger.Str(choreographyReceiptTipLogField, oid),
			logger.Str(choreographyReceiptReasonLogField, reason))
	}
	return reason == choreographyReceiptTipIndexedReason || reason == choreographyReceiptTipReservationReason
}

// findReceiptTipHeldReason names why a listed tip is read here or fetched.
func (g *GitChoreographyPersist) findReceiptTipHeldReason(ctx context.Context, branch, oid string) string {
	task, isIndexed, isKnown := g.findIndexedTaskTip(branch, oid)
	if !isKnown {
		return choreographyReceiptTipUnknownBranchReason
	}
	m := g.opts.Mailbox
	if kind, err := m.plumbing.ObjectType(ctx, oid); err != nil || kind != choreographyReceiptCommitObjectType {
		return choreographyReceiptTipAbsentReason
	}
	if isIndexed {
		return choreographyReceiptTipIndexedReason
	}
	if oid != task.ReservationOID {
		return choreographyReceiptTipNotIndexedReason
	}
	reservation, err := m.readTree(ctx, oid)
	if err != nil || reservation.kind != MessageReservation {
		return choreographyReceiptTipReservationIncompleteReason
	}
	for _, blob := range []string{reservation.document, reservation.signature} {
		if kind, err := m.plumbing.ObjectType(ctx, blob); err != nil || kind != choreographyReceiptBlobObjectType {
			return choreographyReceiptTipReservationIncompleteReason
		}
	}
	if bootstrap, err := m.readTree(ctx, g.opts.BootstrapOID); err != nil || bootstrap.kind != choreographyBootstrapKind {
		return choreographyReceiptTipReservationIncompleteReason
	}
	return choreographyReceiptTipReservationReason
}

// findIndexedTaskTip answers the task whose canonical branch is branch, if
// there is one, and whether oid is the task commit of one of its indexed
// ledger events.
func (g *GitChoreographyPersist) findIndexedTaskTip(branch, oid string) (ChoreographyTaskSpec, bool, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.branchTasks == nil {
		g.branchTasks = make(map[string]string, len(g.tasks))
		for name, spec := range g.tasks {
			g.branchTasks[spec.Branch] = name
		}
	}
	name, isKnown := g.branchTasks[branch]
	if !isKnown {
		return ChoreographyTaskSpec{}, false, false
	}
	for _, position := range g.taskEventPositionsLocked(name) {
		if g.events[position].TaskOID == oid {
			return g.tasks[name], true, true
		}
	}
	return g.tasks[name], false, true
}
