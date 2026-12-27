//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/services/dispat/internal/execution"
	"github.com/yohimik/dispat/services/dispat/internal/release"
)

func TestChoreographyAdmissionKeepsTheGateInertThroughJournalReadFailure(t *testing.T) {
	f := newRetainedRecoveryFixture(t)
	ctx := t.Context()
	identity := f.armedIdentity(runJournalErrorsOID("a"), runJournalErrorsOID("b"))
	identity.AdmissionState = firstRunAdmissionInertState
	require.NoError(t, f.journal.write(identity))
	coordinator := &execution.Coordinator{Run: identity.Run, Generation: identity.Generation,
		BootstrapOID: identity.BootstrapOID, ReturnEndpoint: identity.Endpoint, ReturnCertSHA256: identity.CertPin}
	incomplete, err := f.app.choreographyFirstCheck(coordinator, "")
	require.EqualError(t, err, choreographyIncompleteFirstOwnershipErrorText)
	require.Nil(t, incomplete)
	check, err := f.app.choreographyFirstCheck(coordinator, identity.LedgerRootOID)
	require.NoError(t, err)
	require.NoError(t, check(ctx))
	inert, err := f.app.isUnboundChoreographyInert()
	require.NoError(t, err)
	require.True(t, inert)

	path := filepath.Join(f.journal.dir, firstRunJournalIdentityFileName)
	document, err := os.ReadFile(path)
	require.NoError(t, err)
	require.NoError(t, os.Remove(path))
	inert, err = f.app.isUnboundChoreographyInert()
	require.ErrorIs(t, err, fs.ErrNotExist)
	require.False(t, inert, "missing proof cannot authorize retiring the old run")
	require.ErrorIs(t, f.journal.armChoreographyAdmission(), fs.ErrNotExist)
	failed, err := f.app.choreographyFirstCheck(coordinator, identity.LedgerRootOID)
	require.ErrorIs(t, err, fs.ErrNotExist)
	require.Nil(t, failed)
	require.ErrorIs(t, check(ctx), fs.ErrNotExist, "an earlier successful read cannot authorize a later write")
	require.NoFileExists(t, path)
	require.FileExists(t, filepath.Join(filepath.Dir(f.journal.dir), firstRunJournalActiveLocatorFileName))

	require.NoError(t, os.WriteFile(path, document, firstRunJournalPrivateFileMode))
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	require.ErrorIs(t, check(cancelled), context.Canceled)
	require.NoError(t, check(ctx))
	require.NoError(t, f.journal.armChoreographyAdmission())
	loaded, err := f.journal.read()
	require.NoError(t, err)
	require.Equal(t, firstRunAdmissionArmedState, loaded.AdmissionState)
	require.Equal(t, identity.BootstrapOID, loaded.BootstrapOID)
	require.Equal(t, identity.LedgerRootOID, loaded.LedgerRootOID)
}

func TestFirstRunPreparedReleaseKeepsItsLocatorUntilExactLockDeletion(t *testing.T) {
	f := newRetainedRecoveryFixture(t)
	ctx := t.Context()
	identity := f.initial
	require.Equal(t, firstRunAdmissionInertState, identity.AdmissionState)
	// Exercise a retained locator without the newer admission marker. The
	// prepared lock is still authoritative even before protocol refs exist.
	identity.AdmissionState = ""
	identity.PreparedLocks = f.preparedLock(t)
	f.save(t, identity)
	cold := f.cold()
	t.Cleanup(cold.git.CloseLocalRemotes)
	hook := filepath.Join(f.remote, "hooks", "pre-receive")
	require.NoError(t, os.WriteFile(hook, []byte("#!/bin/sh\nexit 1\n"), 0o700))

	require.ErrorContains(t, cold.reconcilePriorFirstRun(ctx), "cannot be settled after delete")
	f.requireRetained(t, identity)
	require.NoError(t, os.Remove(hook))
	require.NoError(t, cold.reconcilePriorFirstRun(ctx))
	lock, err := f.app.git.RemoteTagObject(ctx, f.remote, release.LockTagName)
	require.NoError(t, err)
	require.Empty(t, lock)
	journal, _, err := reopenActiveFirstRunIdentity(ctx, f.app.git)
	require.NoError(t, err)
	require.Nil(t, journal)
}
