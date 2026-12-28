//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	retirementReturnRecoveryTargetCount      = 1
	retirementReturnRecoveryRepository       = ""
	retirementReturnRecoveryPreparedChanged  = "durable retirement proof changed during recovery"
	retirementReturnRecoveryExactReversed    = "lock return for repository \"\" is no longer established"
	retirementReturnRecoveryProofChanged     = "proof changed after exact return"
	retirementReturnRecoveryLockReversed     = "exact return reversed before readiness"
	retirementReturnRecoveryUpdateRefCommand = "update-ref"
	retirementReturnRecoveryDeleteRefFlag    = "-d"
)

func TestCheckoutRetirementPreservesLocatorOnEvidenceChangesAfterExactReturn(t *testing.T) {
	for _, test := range []struct {
		name, diagnostic string
		change           func(*testing.T, retirementStoreFixture, retirementProof)
	}{
		{
			name:       retirementReturnRecoveryProofChanged,
			diagnostic: retirementReturnRecoveryPreparedChanged,
			change: func(t *testing.T, f retirementStoreFixture, proof retirementProof) {
				proof.Stage = retirementReady
				require.NoError(t, writeRetirementProof(f.journal, proof))
			},
		},
		{
			name:       retirementReturnRecoveryLockReversed,
			diagnostic: retirementReturnRecoveryExactReversed,
			change: func(t *testing.T, f retirementStoreFixture, proof retirementProof) {
				fixtureGit(t, f.remote, retirementReturnRecoveryUpdateRefCommand, retirementReleaseRef,
					f.identity.PreparedLocks[retirementReturnRecoveryRepository].Object)
				fixtureGit(t, f.remote, retirementReturnRecoveryUpdateRefCommand, retirementReturnRecoveryDeleteRefFlag,
					retirementReceiptRef(proof, retirementReturnRecoveryRepository))
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newRetirementStoreFixture(t)
			proof := prepareBoundaryRetirement(t, f)
			ref := retirementReceiptRef(proof, retirementReturnRecoveryRepository)
			object := f.identity.PreparedLocks[retirementReturnRecoveryRepository].Object
			verify := func(ctx context.Context) error {
				lock, receipt, err := f.app.git.RetirementLockRefs(ctx, f.remote, ref)
				if err != nil {
					return err
				}
				if lock == retainedRunAbsentValueText && receipt == object {
					test.change(t, f, proof)
				}
				return nil
			}

			err := f.app.finishRetirement(t.Context(), f.journal, f.identity, f.evidence, verify)

			require.ErrorContains(t, err, test.diagnostic)
			active, err := retirementActiveRun(f.journal)
			require.NoError(t, err)
			require.Equal(t, f.identity.Run, active)
			stored, err := readRetirementProof(f.journal)
			require.NoError(t, err)
			require.Equal(t, proof.Action, stored.Action)

			require.NoError(t, f.app.finishRetirement(t.Context(), f.journal, f.identity, f.evidence,
				func(context.Context) error { return nil }))
			active, err = retirementActiveRun(f.journal)
			require.NoError(t, err)
			require.Empty(t, active)
			stored, err = readRetirementProof(f.journal)
			require.NoError(t, err)
			require.Equal(t, proof.Action, stored.Action)
			require.Equal(t, retirementCompleted, stored.Stage)
			lock, receipt, err := f.app.git.RetirementLockRefs(t.Context(), f.remote, ref)
			require.NoError(t, err)
			require.Empty(t, lock)
			require.Equal(t, object, receipt)
		})
	}
}

func TestCheckoutRetirementRefusesACompletedProofWithAReappearedLocator(t *testing.T) {
	f := newRetirementStoreFixture(t)
	ctx := t.Context()
	require.NoError(t, f.app.finishRetirement(ctx, f.journal, f.identity, f.evidence,
		func(context.Context) error { return nil }))
	path := filepath.Join(filepath.Dir(f.journal.dir), firstRunJournalActiveLocatorFileName)
	require.NoFileExists(t, path)
	require.NoError(t, os.WriteFile(path, []byte(f.identity.Run), firstRunJournalPrivateFileMode))
	require.NoError(t, f.journal.close())

	require.ErrorContains(t, f.app.RetireRun(ctx, f.identity.Run), retirementEvidenceChanged)

	active, err := retirementActiveRun(f.journal)
	require.NoError(t, err)
	require.Equal(t, f.identity.Run, active)
	reopened, err := openRetirementJournal(f.gitDir, f.identity.Run)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, reopened.close()) })
	proof, err := readRetirementProof(reopened)
	require.NoError(t, err)
	require.Equal(t, retirementCompleted, proof.Stage)
	lock, receipt, err := f.app.git.RetirementLockRefs(ctx, f.remote,
		retirementReceiptRef(*proof, retirementReturnRecoveryRepository))
	require.NoError(t, err)
	require.Empty(t, lock)
	require.Equal(t, f.identity.PreparedLocks[retirementReturnRecoveryRepository].Object, receipt)
}

type retirementLocatorCutTransport struct {
	retirementLockTransport
	afterRead func() error
}

func (r retirementLocatorCutTransport) RetirementLockRefs(ctx context.Context, remote, ref string) (string, string, error) {
	lock, receipt, err := r.retirementLockTransport.RetirementLockRefs(ctx, remote, ref)
	if err != nil {
		return lock, receipt, err
	}
	return lock, receipt, r.afterRead()
}

func TestCheckoutRetirementKeepsTheReadyProofWhenLocatorCompletionFails(t *testing.T) {
	const locatorCompletionError = "retiring the checkout locator"
	f := newRetirementStoreFixture(t)
	ctx := t.Context()
	proof := prepareBoundaryRetirement(t, f)
	targets, err := f.app.retirementTargets(ctx, f.identity)
	require.NoError(t, err)
	require.Len(t, targets, retirementReturnRecoveryTargetCount)
	identityPath := filepath.Join(f.journal.dir, firstRunJournalIdentityFileName)
	targets[0].git = retirementLocatorCutTransport{
		retirementLockTransport: targets[0].git,
		afterRead: func() error {
			stored, err := readRetirementProof(f.journal)
			if err != nil {
				return err
			}
			if stored.Stage == retirementReady {
				return os.Remove(identityPath)
			}
			return nil
		},
	}
	verify := func(context.Context) error { return nil }

	err = f.app.returnRetirementLocks(ctx, f.journal, &proof, targets, verify)

	require.ErrorIs(t, err, os.ErrNotExist)
	require.ErrorContains(t, err, locatorCompletionError)
	active, err := retirementActiveRun(f.journal)
	require.NoError(t, err)
	require.Equal(t, f.identity.Run, active)
	stored, err := readRetirementProof(f.journal)
	require.NoError(t, err)
	require.Equal(t, retirementReady, stored.Stage)
	require.Equal(t, proof.Action, stored.Action)
	ref := retirementReceiptRef(proof, retirementReturnRecoveryRepository)
	lock, receipt, err := f.app.git.RetirementLockRefs(ctx, f.remote, ref)
	require.NoError(t, err)
	require.Empty(t, lock)
	require.Equal(t, f.identity.PreparedLocks[retirementReturnRecoveryRepository].Object, receipt)

	require.NoError(t, f.journal.write(f.identity))
	require.NoError(t, f.app.finishRetirement(ctx, f.journal, f.identity, f.evidence, verify))
	active, err = retirementActiveRun(f.journal)
	require.NoError(t, err)
	require.Empty(t, active)
	stored, err = readRetirementProof(f.journal)
	require.NoError(t, err)
	require.Equal(t, retirementCompleted, stored.Stage)
	require.Equal(t, proof.Action, stored.Action)
}
