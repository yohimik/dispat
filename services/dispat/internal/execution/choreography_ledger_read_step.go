// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import "context"

// ledgerReadStep coalesces the reads of the canonical ledger tip within one
// decision step of the first node: a claim admission, a Result's admission,
// an attempt's decision, a package settlement or a task's preparation. One
// step used to list the ledger branch several times within milliseconds,
// once per check it made; on a hosted remote each listing is a network round
// trip. Within the step the tip read first, or
// the tip this process has just pushed and seen land, stands for the remote
// tip. Nothing is kept across steps: the next step lists the ledger again.
// The release-lock ownership check reads other refs and is not coalesced.
type ledgerReadStep struct {
	tip string
}

type ledgerReadStepKey struct{}

// withLedgerReadStep starts one admission step on ctx.
func withLedgerReadStep(ctx context.Context) context.Context {
	return context.WithValue(ctx, ledgerReadStepKey{}, &ledgerReadStep{})
}

// findLedgerReadStep answers the step ctx carries, and nil outside a step.
func findLedgerReadStep(ctx context.Context) *ledgerReadStep {
	step, _ := ctx.Value(ledgerReadStepKey{}).(*ledgerReadStep)
	return step
}

// isCurrent reports whether this step already knows the remote ledger tip to
// be the one this process holds. The persistence lock serializes the step's
// reads and writes, so the step itself needs none.
func (s *ledgerReadStep) isCurrent(localTip string) bool {
	return s != nil && s.tip != "" && s.tip == localTip
}

// remember records the remote ledger tip this step read or wrote.
func (s *ledgerReadStep) remember(tip string) {
	if s != nil {
		s.tip = tip
	}
}
