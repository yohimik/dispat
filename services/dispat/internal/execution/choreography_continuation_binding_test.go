// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	continuationBindingTarget      = "consumer"
	continuationBindingSettled     = "provider"
	continuationBindingOther       = "other"
	continuationBindingPreparedRef = "prepared"
	continuationBindingSettledRef  = "settled"
	continuationBindingEarlierRef  = "earlier"
)

// continuationBindingLedger is an in-memory ledger whose positions are named
// p<sequence>; marks name the positions a scenario refers to.
type continuationBindingLedger struct {
	persist *GitChoreographyPersist
	marks   map[string]string
}

func newContinuationBindingLedger() *continuationBindingLedger {
	return &continuationBindingLedger{persist: &GitChoreographyPersist{
		opts:      GitChoreographyOptions{BootstrapProtocol: ChoreographyDependencyScopedProtocolVersion},
		ledgerTip: "p0", eventIndex: map[string]uint64{"p0": 0}}, marks: map[string]string{}}
}

func (l *continuationBindingLedger) append(kind ChoreographyEventKind, task, mark string) {
	g := l.persist
	g.sequence++
	event := ChoreographyEvent{Sequence: g.sequence, Task: task, Kind: kind}
	g.ledgerTip = "p" + strconv.FormatUint(g.sequence, 10)
	event.LedgerOID = g.ledgerTip
	g.events = append(g.events, event)
	g.eventIndex[g.ledgerTip] = g.sequence
	g.indexTaskEventLocked(event)
	if mark != "" {
		l.marks[mark] = g.ledgerTip
	}
}

// TestContinuationClaimReaderExemptsOnlyItsOwnTransaction: a continuation
// claim that names its settlement transaction is not stale for the
// transaction's own preparation of the claimed task, and is stale for any
// event of that task between its bound position and the transaction. A
// claim that names another transaction, or names none, gets no exemption.
func TestContinuationClaimReaderExemptsOnlyItsOwnTransaction(t *testing.T) {
	for _, row := range []struct {
		name string
		// between is the event between the bound position and the
		// transaction; empty for none.
		between   string
		reference string
		isValid   bool
	}{
		{name: "own transaction", reference: continuationBindingSettledRef, isValid: true},
		{name: "unrelated event before the transaction", between: continuationBindingOther,
			reference: continuationBindingSettledRef, isValid: true},
		{name: "dependency before the transaction", between: continuationBindingTarget,
			reference: continuationBindingSettledRef},
		{name: "another transaction", reference: continuationBindingEarlierRef},
		{name: "a preparation, not a settlement", reference: continuationBindingPreparedRef},
		{name: "no reference"},
	} {
		t.Run(row.name, func(t *testing.T) {
			ledger := newContinuationBindingLedger()
			ledger.append(ChoreographyTaskPackageSettled, continuationBindingOther, continuationBindingEarlierRef)
			ledger.append(ChoreographyFrameReady, continuationBindingOther, "")
			ledger.append(ChoreographyClaimAccepted, continuationBindingOther, "bound")
			if row.between != "" {
				ledger.append(ChoreographyInputInvalidation, row.between, "")
			}
			ledger.append(ChoreographyTaskPackageSettled, continuationBindingSettled, continuationBindingSettledRef)
			ledger.append(ChoreographyFrameReady, continuationBindingTarget, continuationBindingPreparedRef)
			claim := ChoreographyClaimProposal{Task: continuationBindingTarget, Node: claimBindingPeerA,
				ExpectedLedgerOID: ledger.marks["bound"]}
			event := ChoreographyEvent{Kind: ChoreographyClaimAccepted, Task: continuationBindingTarget,
				SettlementLedgerOID: ledger.marks[row.reference]}
			require.Equal(t, row.isValid,
				ledger.persist.isReplayedClaimBindingValidLocked(claim, event, ledger.persist.ledgerTip))
		})
	}
}
