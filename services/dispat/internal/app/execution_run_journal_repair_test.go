//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestFirstRunJournalRetainsLocatorWhenItsIdentityCannotBeReplaced(t *testing.T) {
	f := newRetainedRecoveryFixture(t)
	ctx := t.Context()
	identityPath := filepath.Join(f.journal.dir, firstRunJournalIdentityFileName)
	saved := identityPath + ".saved"
	require.NoError(t, os.Rename(identityPath, saved))
	require.NoError(t, os.Mkdir(identityPath, firstRunJournalPrivateDirectoryMode))
	t.Cleanup(func() {
		if _, err := os.Stat(saved); err == nil {
			require.NoError(t, os.Remove(identityPath))
			require.NoError(t, os.Rename(saved, identityPath))
		}
	})
	changed := f.initial
	changed.Listen = "127.0.0.1:49192"
	require.Error(t, f.journal.write(changed))
	loaded, err := f.journal.read()
	require.EqualError(t, err, firstRunJournalUnsafeIdentityFileErrorText)
	require.Zero(t, loaded)
	locator := filepath.Join(filepath.Dir(f.journal.dir), firstRunJournalActiveLocatorFileName)
	run, err := readActiveRun(locator)
	require.NoError(t, err)
	require.Equal(t, f.initial.Run, run)

	require.NoError(t, os.Remove(identityPath))
	require.NoError(t, os.Rename(saved, identityPath))
	loaded, err = f.journal.read()
	require.NoError(t, err)
	require.Equal(t, f.initial, loaded)
	require.NoError(t, f.journal.write(changed))
	require.NoError(t, f.journal.close())
	reopened, loaded, err := reopenActiveFirstRunIdentity(ctx, f.app.git)
	require.NoError(t, err)
	require.NotNil(t, reopened)
	t.Cleanup(func() { require.NoError(t, reopened.close()) })
	require.Equal(t, changed, loaded)
}

func TestFirstRunJournalDoesNotTreatAnUnreadableLocatorParentAsMissing(t *testing.T) {
	dir := t.TempDir()
	blocked := filepath.Join(dir, "run-journals")
	require.NoError(t, os.WriteFile(blocked, []byte("not a directory"), 0o600))
	path := filepath.Join(blocked, firstRunJournalActiveLocatorFileName)
	run, err := readActiveRun(path)
	require.Error(t, err)
	require.Empty(t, run)
	require.Error(t, requirePrivateDirectory(path))
	require.Error(t, syncRunDirectory(path))

	require.NoError(t, os.Remove(blocked))
	require.NoError(t, os.Mkdir(blocked, firstRunJournalPrivateDirectoryMode))
	require.ErrorIs(t, requirePrivateDirectory(path), fs.ErrNotExist)
	run, err = readActiveRun(path)
	require.NoError(t, err)
	require.Empty(t, run)
	exact := runJournalErrorsRun("a")
	require.NoError(t, os.WriteFile(path, []byte(exact), firstRunJournalPrivateFileMode))
	require.NoError(t, syncRunDirectory(blocked))
	run, err = readActiveRun(path)
	require.NoError(t, err)
	require.Equal(t, exact, run)
}
