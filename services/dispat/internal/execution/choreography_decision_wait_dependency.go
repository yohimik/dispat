// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

// decisionDependencyPush names the immutable records of a transaction that
// may have landed before a failure, even though its reply was unresolved.
type decisionDependencyPush struct {
	firstSequence uint64
	ledgerOIDs    []string
}

func (p *decisionDependencyPush) includes(event ChoreographyEvent) bool {
	if p == nil || event.Sequence < p.firstSequence {
		return false
	}
	offset := event.Sequence - p.firstSequence
	return offset < uint64(len(p.ledgerOIDs)) && event.LedgerOID == p.ledgerOIDs[offset]
}

// An authoritative observation of the exact old tip proves this push had
// not landed by the waits already recorded. Later waits still need their
// own evidence because the outstanding push may land after this read.
func (g *GitChoreographyPersist) observeUnlandedDecisionPushLocked(pending *choreographyAtomicPush) {
	b := g.decisionDependencyBroker
	uncertain := pending.uncertainDecisionPush
	if b == nil || uncertain == nil || g.ledgerTip != pending.oldLedger ||
		b.decisionWaits.open.Load() == decisionWaitNoneOpen {
		return
	}
	waits := &b.decisionWaits
	waits.mu.Lock()
	defer waits.mu.Unlock()
	for _, records := range waits.byDecision {
		for i := range records {
			if records[i].uncertainPush == uncertain {
				records[i].uncertainPush = nil
			}
		}
	}
}

func (g *GitChoreographyPersist) bindDecisionDependencyWaits(b *FirstNodeBroker) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.decisionDependencyBroker = b
}

// Resolve waits from the confirmed ledger before the writer releases g.mu.
// Recording a failure takes the same lock, so it cannot make an earlier
// dependency appear newer than that individual failure.
func (g *GitChoreographyPersist) resolveDecisionDependenciesLocked() {
	b := g.decisionDependencyBroker
	if b == nil || b.decisionWaits.open.Load() == decisionWaitNoneOpen {
		return
	}
	for key, settled := range b.decisionWaits.resolveDependencies(g) {
		b.logDecisionWaitSettlement(key, settled)
	}
}

func (w *decisionWaits) resolveDependencies(g *GitChoreographyPersist) map[decisionWaitKey]settledDecisionWait {
	w.mu.Lock()
	defer w.mu.Unlock()
	var resolved map[decisionWaitKey]settledDecisionWait
	for key := range w.byDecision {
		if key.kind != decisionWaitKindClaim && key.kind != decisionWaitKindContinuation {
			continue
		}
		settled, ok := w.retireLocked(key, func(wait decisionWait) bool {
			return g.provesDecisionDependencyLocked(key, wait)
		})
		if ok {
			if resolved == nil {
				resolved = make(map[decisionWaitKey]settledDecisionWait)
			}
			settled.byDependency = true
			resolved[key] = settled
		}
	}
	if len(resolved) != decisionWaitNoneOpen {
		w.rearmLocked()
	}
	return resolved
}

// A later dependency counts only where it first determines the exact stale
// refusal. In particular a newer event cannot freshen evidence that had
// already overtaken the proposal when its wait opened.
func (g *GitChoreographyPersist) provesDecisionDependencyLocked(key decisionWaitKey, wait decisionWait) bool {
	q := wait.claimQuery
	if q.Kind != choreographyClaimKind || q.Task != key.task || q.ProposalDigest == choreographyGitAbsentState ||
		q.ProposalID == choreographyGitAbsentState || q.ChoreographyRunBinding != g.opts.Binding ||
		q.GraphRootOID != g.opts.GraphRootOID || g.tasks[key.task].Branch != q.Branch {
		return false
	}
	bound, known := g.eventIndex[q.ExpectedLedgerOID]
	dependencies := g.claimDependencies()
	if !known || bound >= g.sequence || dependencies.tasks[key.task] <= wait.ledgerSequence ||
		!g.decisionDependencyAuthenticatesClaimLocked(q, bound) {
		return false
	}
	// The zero-based slice starts with the ledger record just after bound.
	for _, event := range g.events[bound:] {
		if dependencies.scoped {
			if !isClaimDependencyEvent(event) ||
				(event.Task != key.task && event.Task != choreographyRunTaskID &&
					(event.Task != choreographyMembershipTaskID || event.Node != q.Node)) {
				continue
			}
		}
		return event.Task == key.task && isClaimDependencyEvent(event) &&
			event.Sequence > wait.ledgerSequence && !wait.uncertainPush.includes(event)
	}
	return false
}

func (g *GitChoreographyPersist) decisionDependencyAuthenticatesClaimLocked(q ChoreographyReceiptQuery, bound uint64) bool {
	spec := g.tasks[q.Task]
	isExpected := q.ExpectedOID == spec.ReservationOID && q.Attempt == choreographyGitFirstAttempt
	for _, index := range g.taskEvents[q.Task] {
		event := g.events[index]
		// Either the ledger already answers this identity or it binds the
		// ID to a different message. Neither is a derived stale refusal.
		if q.ProposalID == event.ProposalID {
			switch event.Kind {
			case ChoreographyClaimAccepted, ChoreographyClaimRefused, ChoreographyResultAccepted, ChoreographyAckAccepted:
				return false
			}
		}
		if q.ExpectedOID != event.TaskOID || event.Sequence > bound {
			continue
		}
		switch event.Kind {
		case ChoreographyAssignmentOffered:
			isExpected = isExpected || event.Attempt == q.Attempt && event.Node == q.Node
		case ChoreographyRetryReady:
			isExpected = isExpected || event.Attempt+choreographyGitFirstAttempt == q.Attempt
		}
	}
	return isExpected
}
