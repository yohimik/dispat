// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const nodeSlotRetirementDirectoryName = "retired-leases"
const nodeSlotRetirementProofInvalid = "execution: original authority has an invalid or conflicting retirement lease disposition"

// NodeSlotRetirementDisposition keeps the authenticated settlement of one
// exact lease under its original authority even after the slot is returned.
type NodeSlotRetirementDisposition struct {
	Lease    NodeSlotLease `json:"lease"`
	Claim    string        `json:"claim,omitempty"`
	Evidence string        `json:"evidence"`
}

func (a *NodeSlotAuthority) retirementDirectory(run string) string {
	digest := sha256.Sum256([]byte(run))
	return filepath.Join(a.dir, nodeSlotRetirementDirectoryName, hex.EncodeToString(digest[:]))
}

// DisposeRetirementLease persists an exact verified settlement before the
// weighted release. A retry of the same disposition may complete either half.
func (a *NodeSlotAuthority) DisposeRetirementLease(ctx context.Context, disposition NodeSlotRetirementDisposition) error {
	if !validRetirementDisposition(disposition) {
		return errors.New(nodeSlotRetirementProofInvalid)
	}
	return a.withLock(ctx, func() error {
		summary, err := a.currentSummary()
		if err != nil {
			return err
		}
		dir := a.retirementDirectory(disposition.Lease.Intent.Run)
		for _, private := range []string{filepath.Dir(dir), dir} {
			if err := os.Mkdir(private, nodeSlotPrivateDirectoryMode); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
			if err := requirePrivateSlotDir(private); err != nil {
				return err
			}
		}
		for _, parent := range []string{a.dir, filepath.Dir(dir)} {
			if err := syncNodeSlotDir(parent); err != nil {
				return err
			}
		}
		path := filepath.Join(dir, disposition.Lease.ID+nodeSlotDocumentExtensionText)
		var previous NodeSlotRetirementDisposition
		exists, err := readSlotDocument(path, &previous)
		if err != nil {
			return err
		}
		if exists && !equalRetirementDisposition(previous, disposition) {
			return errors.New(nodeSlotRetirementProofInvalid)
		}
		lease, err := a.readLease(disposition.Lease.ID)
		if exists && errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if !equalNodeSlotLease(lease, disposition.Lease) {
			return errors.New(nodeSlotRetirementProofInvalid)
		}
		if exists {
			if err := syncRetirementDisposition(path); err != nil {
				return err
			}
		} else if err := a.writeDocument(path, disposition); err != nil {
			return err
		}
		if err := a.releaseLease(&summary, lease, disposition.Evidence); err != nil {
			return err
		}
		nodeSlotReleases.broadcast()
		return nil
	})
}

func syncRetirementDisposition(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return err
	}
	return syncNodeSlotDir(filepath.Dir(path))
}

func isRetirementDispositionTemp(entry os.DirEntry) bool {
	id, number, found := strings.Cut(entry.Name(), nodeSlotDocumentExtensionText+".tmp-")
	if !found || !validSlotHex(id, nodeSlotSHA256HexCharacters) {
		return false
	}
	if _, err := strconv.ParseUint(number, 10, 64); err != nil {
		return false
	}
	info, err := entry.Info()
	return err == nil && info.Mode().IsRegular() && info.Mode().Perm()&nodeSlotOtherUsersPermissionMask == nodeSlotNoPermissionBits
}

func validRetirementDisposition(disposition NodeSlotRetirementDisposition) bool {
	lease := disposition.Lease
	return lease.Intent.Run != nodeSlotAbsentIdentityText && lease.ID == nodeSlotLeaseID(lease.Intent) &&
		validRetirementEvidenceOID(disposition.Evidence) &&
		(disposition.Claim == nodeSlotAbsentIdentityText || validRetirementEvidenceOID(disposition.Claim))
}

func validRetirementEvidenceOID(oid string) bool {
	return validSlotHex(oid, nodeSlotSHA1HexCharacters) || validSlotHex(oid, nodeSlotSHA256HexCharacters)
}

func equalRetirementDisposition(left, right NodeSlotRetirementDisposition) bool {
	return equalNodeSlotLease(left.Lease, right.Lease) && left.Claim == right.Claim && left.Evidence == right.Evidence
}

// RetirementDispositions lists the durable per-lease evidence for this
// generation, including dispositions completed on an earlier invocation.
func (a *NodeSlotAuthority) RetirementDispositions(ctx context.Context, run string) ([]NodeSlotRetirementDisposition, error) {
	var dispositions []NodeSlotRetirementDisposition
	err := a.withLock(ctx, func() error {
		if _, err := a.currentSummary(); err != nil {
			return err
		}
		dir := a.retirementDirectory(run)
		for _, private := range []string{filepath.Dir(dir), dir} {
			if err := requirePrivateSlotDir(private); err != nil {
				if errors.Is(err, os.ErrNotExist) {
					return nil
				}
				return err
			}
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if isRetirementDispositionTemp(entry) {
				continue
			}
			var disposition NodeSlotRetirementDisposition
			exists, err := readSlotDocument(filepath.Join(dir, entry.Name()), &disposition)
			if err != nil {
				return err
			}
			if !exists || !validRetirementDisposition(disposition) || disposition.Lease.Intent.Run != run ||
				entry.Name() != disposition.Lease.ID+nodeSlotDocumentExtensionText {
				return fmt.Errorf(nodeSlotRetirementProofInvalid)
			}
			dispositions = append(dispositions, disposition)
		}
		return nil
	})
	return dispositions, err
}
