//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/sys/unix"
)

func TestFirstRunJournalRecoversAfterRefusingANonregularOwnerLock(t *testing.T) {
	gitDir := t.TempDir()
	run := runJournalErrorsRun("a")
	base := filepath.Join(gitDir, firstRunJournalApplicationDirectoryName, firstRunJournalRunsDirectoryName)
	dir := filepath.Join(base, run)
	require.NoError(t, os.MkdirAll(dir, firstRunJournalPrivateDirectoryMode))
	owner := filepath.Join(dir, firstRunJournalOwnerLockFileName)
	require.NoError(t, unix.Mkfifo(owner, uint32(firstRunJournalPrivateFileMode)))
	journal, err := openFirstRunJournal(gitDir, run)
	require.Nil(t, journal)
	require.ErrorContains(t, err, firstRunJournalUnsafeLockFileErrorText)
	locator := filepath.Join(base, firstRunJournalActiveLocatorFileName)
	require.NoFileExists(t, locator)

	require.NoError(t, os.Remove(owner))
	journal, err = openFirstRunJournal(gitDir, run)
	require.NoError(t, err)
	require.NoError(t, journal.write(runJournalErrorsIdentity(t, run)))
	require.NoError(t, journal.close())
	active, err := readActiveRun(locator)
	require.NoError(t, err)
	require.Equal(t, run, active)
}

func TestFirstRunReconciliationFencesAnArmedRunWithOnlyABootstrap(t *testing.T) {
	f := newRetainedRecoveryFixture(t)
	ctx := t.Context()
	require.EqualError(t, f.app.reconcilePriorFirstRun(ctx), priorFirstRunAlreadyActiveError)
	bootstrap := f.bootstrap(t, pinnedPlanningReleaseCommandName, reconcileRecoveryGraph)
	identity := f.armedIdentity(bootstrap.OID, "")
	identity.PreparedLocks = f.preparedLock(t)
	f.save(t, identity)
	require.EqualError(t, f.cold().reconcilePriorFirstRun(ctx),
		fmt.Sprintf(priorFirstRunIncompleteRemoteStateErrorFormat, identity.Run))
	f.requireRetained(t, identity)
}
