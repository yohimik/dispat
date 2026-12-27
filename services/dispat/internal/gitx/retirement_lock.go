// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package gitx

import (
	"context"
	"fmt"
	"strings"
)

const (
	retirementLockRef       = "refs/tags/" + LockTagName
	retirementReceiptPrefix = "refs/dispat/retirement-locks/"
)

// RetirementLockRefs reads the unpeeled lock and its proof-scoped return
// receipt from one advertisement. An absent lock alone proves no return.
func (c *LocalGitx) RetirementLockRefs(ctx context.Context, remote, receiptRef string) (lock, receipt string, err error) {
	if err := validateRetirementReceiptRef(receiptRef); err != nil {
		return "", "", err
	}
	out, err := c.run(ctx, "ls-remote", "--refs", "--", remote, retirementLockRef, receiptRef)
	if err != nil {
		return "", "", transportError(err, remote, "reading retirement lock and receipt")
	}
	for line := range strings.Lines(out) {
		oid, ref, ok := strings.Cut(strings.TrimSpace(line), "\t")
		if !ok || !transportOID(oid) {
			return "", "", fmt.Errorf("gitx: invalid retirement lock advertisement")
		}
		var value *string
		switch ref {
		case retirementLockRef:
			value = &lock
		case receiptRef:
			value = &receipt
		default:
			continue
		}
		if *value != "" && *value != oid {
			return "", "", fmt.Errorf("gitx: conflicting retirement lock advertisements for %s", ref)
		}
		*value = oid
	}
	return lock, receipt, nil
}

// ReturnRetirementLock deletes the exact owned lock and creates the durable
// receipt in one remote ref transaction. The caller verifies both refs after
// any reply, including a failed transport after the remote committed.
func (c *LocalGitx) ReturnRetirementLock(ctx context.Context, remote, receiptRef, expected string) error {
	if err := validateRetirementReceiptRef(receiptRef); err != nil {
		return err
	}
	if !transportOID(expected) {
		return fmt.Errorf("gitx: invalid retirement lock object")
	}
	_, err := c.run(ctx, "push", "--atomic", "--no-follow-tags",
		"--force-with-lease="+retirementLockRef+":"+expected,
		"--force-with-lease="+receiptRef+":", "--", remote, ":"+retirementLockRef, expected+":"+receiptRef)
	if err != nil {
		return transportError(err, remote, "returning release lock with retirement receipt")
	}
	return nil
}

func validateRetirementReceiptRef(ref string) error {
	if !strings.HasPrefix(ref, retirementReceiptPrefix) {
		return fmt.Errorf("gitx: invalid retirement receipt namespace")
	}
	return validRefName(ref)
}
