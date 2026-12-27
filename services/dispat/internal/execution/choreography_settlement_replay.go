// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import "reflect"

const choreographySettlementReplayConflict = "execution: signed %s for task %q attempt %d differs from its first settlement"

type choreographySettlementKey struct {
	kind    ChoreographyEventKind
	task    string
	attempt int
	pickup  string
}

type choreographySettlementHistory map[choreographySettlementKey]ChoreographyEvent

func choreographySettlementIdentity(event ChoreographyEvent) (choreographySettlementKey, bool) {
	key := choreographySettlementKey{kind: event.Kind, task: event.Task, attempt: event.Attempt}
	switch event.Kind {
	case ChoreographyPickupSettled:
		key.pickup = event.PickupID
	case ChoreographyInertCancelSettled, ChoreographyNoClaimPackageSettled, ChoreographyTaskPackageSettled:
	default:
		return choreographySettlementKey{}, false
	}
	return key, true
}

func (history choreographySettlementHistory) repeat(event ChoreographyEvent) (bool, error) {
	key, settlement := choreographySettlementIdentity(event)
	if !settlement {
		return false, nil
	}
	first, recorded := history[key]
	if !recorded {
		return false, nil
	}
	// The ledger link, cursor and record OID describe the physical record.
	// In particular, PriorTaskOID is part of the signed settlement itself.
	first.Sequence, event.Sequence = choreographyLedgerRootSequence, choreographyLedgerRootSequence
	first.LedgerOID, event.LedgerOID = choreographyLedgerMissingIdentity, choreographyLedgerMissingIdentity
	first.repeatedSettlement, event.repeatedSettlement = false, false
	if !reflect.DeepEqual(first, event) {
		return false, NewDiagnostic(CodeIntegrity, CategoryIntegrity,
			choreographySettlementReplayConflict, key.kind, key.task, key.attempt)
	}
	return true, nil
}

func (history *choreographySettlementHistory) record(event ChoreographyEvent) {
	key, settlement := choreographySettlementIdentity(event)
	if !settlement {
		return
	}
	if *history == nil {
		*history = make(choreographySettlementHistory)
	}
	(*history)[key] = event
}
