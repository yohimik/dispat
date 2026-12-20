// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"slices"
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

// readReceiptBranch is where a receipt lookup's task branch sits on the
// remote, fetched when it exists: from the step while the ledger is where
// the step read it, otherwise from one listing and one fetch of every branch
// of the step.
func (g *GitChoreographyPersist) readReceiptBranch(ctx context.Context, branch string) (string, error) {
	step := findReceiptReadStep(ctx, branch)
	if step == nil {
		return g.readAndFetchReceiptBranch(ctx, branch)
	}
	ledgerTip, isSettled := g.settledLedgerTip()
	if !isSettled {
		return g.readAndFetchReceiptBranch(ctx, branch)
	}
	if step.tips != nil && step.ledgerTip == ledgerTip {
		return step.tips[branch], nil
	}
	m := g.opts.Mailbox
	tips, err := m.readRemoteTips(ctx, step.branches)
	if err != nil {
		return choreographyGitAbsentState, err
	}
	present := make([]string, 0, len(step.branches))
	for _, stepBranch := range step.branches {
		if tips[stepBranch] != choreographyGitAbsentState {
			present = append(present, stepBranch)
		}
	}
	if err := m.fetchRefBatches(ctx, present); err != nil {
		return choreographyGitAbsentState, err
	}
	step.tips, step.ledgerTip = tips, ledgerTip
	return tips[branch], nil
}

// readAndFetchReceiptBranch is one lookup's own listing and fetch.
func (g *GitChoreographyPersist) readAndFetchReceiptBranch(ctx context.Context, branch string) (string, error) {
	m := g.opts.Mailbox
	oid, err := m.readRemoteTip(ctx, branch)
	if err != nil {
		return choreographyGitAbsentState, err
	}
	if oid != choreographyGitAbsentState {
		if err := m.fetchRefs(ctx, []string{branch}); err != nil {
			return choreographyGitAbsentState, err
		}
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
