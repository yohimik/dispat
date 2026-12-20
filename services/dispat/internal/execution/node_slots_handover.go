// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// A continuation's lease intent may take over the weight of the lease of the
// task whose Result it accompanies (SPEC §28, lease hand-over). Both leases
// stay ordinary lease documents with their true weight; a hand-over record
// beside them names the pair, and every count of the node's slots subtracts
// the weight the two share. While a record exists the summary carries
// nodeSlotHandoverVersion, which a release that knows no hand-over refuses
// to read: it fails closed instead of counting the shared weight twice or
// releasing it once too often. The last record's removal writes
// nodeSlotVersion again, so a journal without hand-overs keeps its format.
const (
	nodeSlotHandoverVersion                   = 2
	nodeSlotHandoverDirectoryName             = "handovers"
	nodeSlotHandoverTransactionKind           = "handover"
	nodeSlotHandoverReleaseTransactionKind    = "handover-release"
	nodeSlotNoExcessWeight                    = 0
	nodeSlotInvalidHandoverErrorText          = "execution: invalid node slot hand-over"
	nodeSlotInvalidHandoverTransactionText    = "execution: invalid node slot hand-over transaction"
	nodeSlotHandoverConflictErrorText         = "execution: conflicting node slot hand-over record"
	nodeSlotUnexpectedHandoverEntryErrorText  = "execution: unexpected node slot hand-over entry"
	nodeSlotHandoverLeaseMissingErrorText     = "execution: node slot hand-over names a lease the journal does not hold"
	nodeSlotHandoverVersionMismatchErrorText  = "execution: node slot summary version disagrees with its hand-over records"
	nodeSlotHandoverPredecessorChangedErrText = "execution: the lease to hand over differs from the held one"
)

// nodeSlotHandover is one hand-over record: the successor's lease intent
// shares the predecessor lease's weight up to the smaller of the two.
type nodeSlotHandover struct {
	Predecessor NodeSlotLease `json:"predecessor"`
	Successor   NodeSlotLease `json:"successor"`
}

// sharedWeight is the weight both leases count and the node holds once.
func (h nodeSlotHandover) sharedWeight() int {
	return min(h.Predecessor.Intent.Weight, h.Successor.Intent.Weight)
}

// excessWeight is what the hand-over adds to the node's used capacity.
func (h nodeSlotHandover) excessWeight() int {
	return max(nodeSlotNoExcessWeight, h.Successor.Intent.Weight-h.Predecessor.Intent.Weight)
}

// isOf reports whether the record names the lease on either side.
func (h nodeSlotHandover) isOf(leaseID string) bool {
	return h.Predecessor.ID == leaseID || h.Successor.ID == leaseID
}

func (h nodeSlotHandover) isValid() bool {
	return h.Predecessor.ID == nodeSlotLeaseID(h.Predecessor.Intent) &&
		h.Successor.ID == nodeSlotLeaseID(h.Successor.Intent) &&
		h.Predecessor.ID != h.Successor.ID &&
		h.Predecessor.Intent.Weight >= nodeSlotMinimumWeight && h.Successor.Intent.Weight >= nodeSlotMinimumWeight &&
		h.Predecessor.Intent.Recovery != nil && h.Successor.Intent.Recovery != nil &&
		h.Predecessor.Intent.Run == h.Successor.Intent.Run
}

// TryReserveHandover reserves a continuation's lease intent on the weight
// of the predecessor lease, which this node still holds for a task whose
// command has ended and whose Result is prepared: the caller vouches for
// both. Used capacity grows only by the successor's excess weight; where
// that does not fit, or the predecessor already takes part in a hand-over,
// nothing is reserved. Releasing either lease later frees only the weight
// the other does not hold.
func (a *NodeSlotAuthority) TryReserveHandover(ctx context.Context, predecessor NodeSlotLease,
	intent NodeSlotIntent) (NodeSlotLease, bool, error) {
	if !a.isReservableIntent(intent) || intent.Recovery == nil {
		return NodeSlotLease{}, nodeSlotLeaseNotAcquiredState, fmt.Errorf(nodeSlotInvalidIntentErrorText)
	}
	handover := nodeSlotHandover{Predecessor: predecessor,
		Successor: NodeSlotLease{ID: nodeSlotLeaseID(intent), Intent: intent}}
	if !handover.isValid() {
		return NodeSlotLease{}, nodeSlotLeaseNotAcquiredState, fmt.Errorf(nodeSlotInvalidHandoverErrorText)
	}
	var acquired bool
	err := a.withLock(ctx, func() error {
		summary, err := a.currentSummary()
		if err != nil {
			return err
		}
		held, err := a.readLease(predecessor.ID)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !equalNodeSlotLease(held, predecessor) {
			return fmt.Errorf(nodeSlotHandoverPredecessorChangedErrText)
		}
		if _, err := os.Lstat(a.leasePath(handover.Successor.ID)); err == nil {
			return fmt.Errorf(nodeSlotAttemptLeaseUnresolvedErrorText)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		records, err := a.listHandovers(summary)
		if err != nil {
			return err
		}
		for _, record := range records {
			if record.isOf(predecessor.ID) {
				return nil
			}
		}
		if handover.excessWeight() > summary.Capacity-summary.Used {
			return nil
		}
		txn := nodeSlotTransaction{Kind: nodeSlotHandoverTransactionKind, Lease: handover.Successor,
			Handover: &handover, Before: summary.Used, After: summary.Used + handover.excessWeight()}
		if err := a.commitTransaction(&summary, txn); err != nil {
			return err
		}
		acquired = nodeSlotLeaseAcquiredState
		return nil
	})
	if err != nil || !acquired {
		return NodeSlotLease{}, nodeSlotLeaseNotAcquiredState, err
	}
	return handover.Successor, nodeSlotLeaseAcquiredState, nil
}

// CountHandovers answers how many hand-overs the journal holds.
func (a *NodeSlotAuthority) CountHandovers(ctx context.Context) (int, error) {
	if a == nil {
		return nodeSlotNoEntriesCount, fmt.Errorf(nodeSlotMissingAuthorityErrorText)
	}
	var count int
	err := a.withLock(ctx, func() error {
		summary, err := a.currentSummary()
		if err != nil {
			return err
		}
		records, err := a.listHandovers(summary)
		count = len(records)
		return err
	})
	return count, err
}

// releaseTransaction is the write-ahead transaction that releases a lease:
// an ordinary release, or, where the lease takes part in a hand-over, one
// that frees only the weight the other lease does not hold and drops the
// record.
func (a *NodeSlotAuthority) releaseTransaction(summary nodeSlotSummary, lease NodeSlotLease,
	evidence string) (nodeSlotTransaction, error) {
	txn := nodeSlotTransaction{Kind: nodeSlotReleaseTransactionKind, Lease: lease, Evidence: evidence,
		Before: summary.Used, After: summary.Used - lease.Intent.Weight}
	records, err := a.listHandovers(summary)
	if err != nil {
		return nodeSlotTransaction{}, err
	}
	for _, record := range records {
		if record.isOf(lease.ID) {
			shared := record
			txn.Kind, txn.Handover = nodeSlotHandoverReleaseTransactionKind, &shared
			txn.After += record.sharedWeight()
			break
		}
	}
	return txn, nil
}

// applyHandover writes the successor's lease and the record, both
// idempotently, so a replay of the write-ahead transaction converges.
func (a *NodeSlotAuthority) applyHandover(txn nodeSlotTransaction) error {
	handover := txn.Handover
	if handover == nil || !handover.isValid() || !equalNodeSlotLease(handover.Successor, txn.Lease) ||
		txn.After-txn.Before != handover.excessWeight() || txn.Evidence != nodeSlotAbsentIdentityText {
		return fmt.Errorf(nodeSlotInvalidHandoverTransactionText)
	}
	if lease, err := a.readLease(txn.Lease.ID); errors.Is(err, os.ErrNotExist) {
		if err := a.writeDocument(a.leasePath(txn.Lease.ID), txn.Lease); err != nil {
			return err
		}
	} else if err != nil {
		return fmt.Errorf(nodeSlotRetainedLeaseUnreadableErrorFormat, err)
	} else if !equalNodeSlotLease(lease, txn.Lease) {
		return fmt.Errorf(nodeSlotLeaseConflictErrorText)
	}
	if err := os.MkdirAll(a.handoverDir(), nodeSlotPrivateDirectoryMode); err != nil {
		return err
	}
	if err := requirePrivateSlotDir(a.handoverDir()); err != nil {
		return err
	}
	var recorded nodeSlotHandover
	exists, err := readSlotDocument(a.handoverPath(txn.Lease.ID), &recorded)
	if err != nil {
		return err
	}
	if !exists {
		return a.writeDocument(a.handoverPath(txn.Lease.ID), *handover)
	}
	if !equalNodeSlotHandover(recorded, *handover) {
		return fmt.Errorf(nodeSlotHandoverConflictErrorText)
	}
	return nil
}

// applyHandoverRelease removes the released lease and the record.
func (a *NodeSlotAuthority) applyHandoverRelease(txn nodeSlotTransaction) error {
	handover := txn.Handover
	if handover == nil || !handover.isValid() || !handover.isOf(txn.Lease.ID) ||
		txn.Before-txn.After != txn.Lease.Intent.Weight-handover.sharedWeight() ||
		txn.Evidence == nodeSlotAbsentIdentityText {
		return fmt.Errorf(nodeSlotInvalidHandoverTransactionText)
	}
	side := handover.Predecessor
	if txn.Lease.ID == handover.Successor.ID {
		side = handover.Successor
	}
	if !equalNodeSlotLease(side, txn.Lease) {
		return fmt.Errorf(nodeSlotReleaseConflictErrorText)
	}
	if lease, err := a.readLease(txn.Lease.ID); err == nil && !equalNodeSlotLease(lease, txn.Lease) {
		return fmt.Errorf(nodeSlotReleaseConflictErrorText)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := a.removeDocument(a.leasePath(txn.Lease.ID)); err != nil {
		return err
	}
	return a.removeDocument(a.handoverPath(handover.Successor.ID))
}

// resolveSummaryVersion is the version the summary must carry once the
// transaction applied: the hand-over version exactly while a record exists.
func (a *NodeSlotAuthority) resolveSummaryVersion(summary nodeSlotSummary, kind string) (int, error) {
	switch kind {
	case nodeSlotHandoverTransactionKind:
		return nodeSlotHandoverVersion, nil
	case nodeSlotHandoverReleaseTransactionKind:
		records, err := a.readHandoverRecords()
		if err != nil {
			return nodeSlotUninitializedVersion, err
		}
		if len(records) == nodeSlotNoEntriesCount {
			return nodeSlotVersion, nil
		}
		return nodeSlotHandoverVersion, nil
	default:
		return summary.Version, nil
	}
}

// listHandovers reads the records of a journal whose summary says it has
// some; a journal at nodeSlotVersion has none and is not listed, which
// keeps ordinary transitions at the summary and one lease document.
func (a *NodeSlotAuthority) listHandovers(summary nodeSlotSummary) ([]nodeSlotHandover, error) {
	if summary.Version != nodeSlotHandoverVersion {
		return nil, nil
	}
	return a.readHandoverRecords()
}

func (a *NodeSlotAuthority) readHandoverRecords() ([]nodeSlotHandover, error) {
	entries, err := os.ReadDir(a.handoverDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	records := make([]nodeSlotHandover, nodeSlotInitialLeaseCount, len(entries))
	for _, entry := range entries {
		id := strings.TrimSuffix(entry.Name(), nodeSlotDocumentExtensionText)
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), nodeSlotDocumentExtensionText) ||
			!validSlotHex(id, nodeSlotSHA256HexCharacters) {
			return nil, fmt.Errorf(nodeSlotUnexpectedHandoverEntryErrorText)
		}
		var record nodeSlotHandover
		exists, err := readSlotDocument(a.handoverPath(id), &record)
		if err != nil {
			return nil, err
		}
		if !exists || !record.isValid() || record.Successor.ID != id {
			return nil, fmt.Errorf(nodeSlotInvalidHandoverErrorText)
		}
		records = append(records, record)
	}
	return records, nil
}

// sharedWeightOf audits the records against the held leases and answers
// the weight they share: each record's two leases are held exactly as it
// names them, no lease takes part in two records, and the summary carries
// the hand-over version exactly while a record exists.
func (a *NodeSlotAuthority) sharedWeightOf(summary nodeSlotSummary, leases []NodeSlotLease) (int, error) {
	records, err := a.readHandoverRecords()
	if err != nil {
		return nodeSlotNoOccupiedWeight, err
	}
	if (len(records) != nodeSlotNoEntriesCount) != (summary.Version == nodeSlotHandoverVersion) {
		return nodeSlotNoOccupiedWeight, fmt.Errorf(nodeSlotHandoverVersionMismatchErrorText)
	}
	held := make(map[string]NodeSlotLease, len(leases))
	for _, lease := range leases {
		held[lease.ID] = lease
	}
	shared := nodeSlotNoOccupiedWeight
	named := make(map[string]bool, len(records)*2)
	for _, record := range records {
		for _, side := range []NodeSlotLease{record.Predecessor, record.Successor} {
			lease, found := held[side.ID]
			if !found || !equalNodeSlotLease(lease, side) {
				return nodeSlotNoOccupiedWeight, fmt.Errorf(nodeSlotHandoverLeaseMissingErrorText)
			}
			if named[side.ID] {
				return nodeSlotNoOccupiedWeight, fmt.Errorf(nodeSlotHandoverConflictErrorText)
			}
			named[side.ID] = true
		}
		shared += record.sharedWeight()
	}
	return shared, nil
}

func equalNodeSlotHandover(a, b nodeSlotHandover) bool {
	return equalNodeSlotLease(a.Predecessor, b.Predecessor) && equalNodeSlotLease(a.Successor, b.Successor)
}

func isNodeSlotVersion(version int) bool {
	return version == nodeSlotVersion || version == nodeSlotHandoverVersion
}

func (a *NodeSlotAuthority) handoverDir() string {
	return filepath.Join(a.dir, nodeSlotHandoverDirectoryName)
}

func (a *NodeSlotAuthority) handoverPath(id string) string {
	return filepath.Join(a.handoverDir(), id+nodeSlotDocumentExtensionText)
}
