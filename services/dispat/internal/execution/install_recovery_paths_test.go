//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	installRecoveryFirstOutput    = "dist/first.txt"
	installRecoverySecondOutput   = "dist/second.txt"
	installRecoverySnapshot       = "old artifact"
	installRecoveryProducer       = "new artifact"
	installRecoverySecondProducer = "other producer artifact"
	installRecoveryOtherRoot      = "z-assets"
	installRecoveryPreviousName   = "old.txt"
	installRecoveryNewName        = "new.txt"
	installRecoveryRoot           = "a-dist"
	installRecoveryOffline        = "offline-producer"
	installRecoveryStageBlocker   = "regular-file"
	installRecoveryRejectedRename = "the verified destination changed during rollback"
	installRecoveryTakeBack       = "could not take back the new root"
	installRecoveryRestore        = "could not put the old root back"
)

func TestMultiStoreInstallRetriesWhenAProducerOrItsStagingPathIsUnavailable(t *testing.T) {
	left := newOutputFixture(t, "packages/core")
	right := newOutputFixture(t, "packages/core")
	left.write(t, installRecoveryFirstOutput, installRecoveryProducer, installErrorsOpenMode)
	right.write(t, installRecoverySecondOutput, installRecoverySecondProducer, installErrorsOpenMode)
	ctx := t.Context()
	a, err := left.capture(t, []string{installErrorsRoot}, testLimits)
	require.NoError(t, err)
	b, err := right.capture(t, []string{installErrorsRoot}, testLimits)
	require.NoError(t, err)
	aObjects, err := readOutputObjects(ctx, InstallRequest{Git: left.git, Manifest: a})
	require.NoError(t, err)
	bObjects, err := readOutputObjects(ctx, InstallRequest{Git: right.git, Manifest: b})
	require.NoError(t, err)
	into, staging := t.TempDir(), filepath.Join(t.TempDir(), stagingDirName)
	require.NoError(t, os.Mkdir(filepath.Join(into, installErrorsRoot), installErrorsOpenMode))
	require.NoError(t, os.WriteFile(filepath.Join(into, installRecoveryFirstOutput),
		[]byte(installRecoverySnapshot), installErrorsOpenMode))
	requests := []InstallRequest{
		{Git: left.git, Manifest: a, Objects: aObjects, Dir: into, Staging: staging, Log: zerolog.Nop()},
		{Git: right.git, Manifest: b, Objects: bObjects, Dir: into, Staging: staging, Log: zerolog.Nop()},
	}
	assertUnchanged := func() {
		t.Helper()
		require.Equal(t, installRecoverySnapshot, readInstalled(t, into, installRecoveryFirstOutput))
		require.NoFileExists(t, filepath.Join(into, installRecoverySecondOutput))
		require.Empty(t, asideLeftovers(t, into))
		require.NoDirExists(t, staging)
	}

	blocker := filepath.Join(t.TempDir(), installRecoveryStageBlocker)
	require.NoError(t, os.WriteFile(blocker, []byte(installRecoverySnapshot), installErrorsOpenMode))
	requests[0].Staging = filepath.Join(blocker, stagingDirName)
	requests[1].Staging = requests[0].Staging
	require.Error(t, InstallOutputSets(ctx, requests))
	assertUnchanged()
	requests[0].Staging, requests[1].Staging = staging, staging

	offline := filepath.Join(t.TempDir(), installRecoveryOffline)
	require.NoError(t, os.Rename(right.git.Dir, offline))
	require.Error(t, InstallOutputSets(ctx, requests))
	assertUnchanged()
	require.NoError(t, os.Rename(offline, right.git.Dir))

	requests[1].Objects = aObjects
	require.Error(t, InstallOutputSets(ctx, requests))
	assertUnchanged()
	requests[1].Objects = bObjects
	require.NoError(t, InstallOutputSets(ctx, requests))
	require.Equal(t, installRecoveryProducer, readInstalled(t, into, installRecoveryFirstOutput))
	require.Equal(t, installRecoverySecondProducer, readInstalled(t, into, installRecoverySecondOutput))
	require.NoDirExists(t, staging)
}

func TestOutputInstallReportsAndRetainsExactOriginalWhenRollbackCannotMoveIt(t *testing.T) {
	for _, block := range []string{installRecoveryTakeBack, installRecoveryRestore} {
		t.Run(block, func(t *testing.T) {
			into, staging := t.TempDir(), t.TempDir()
			destination := filepath.Join(into, installRecoveryRoot)
			require.NoError(t, os.Mkdir(destination, installErrorsOpenMode))
			require.NoError(t, os.WriteFile(filepath.Join(destination, installRecoveryPreviousName),
				[]byte(installRecoverySnapshot), installErrorsOpenMode))
			staged := filepath.Join(staging, installRecoveryRoot)
			require.NoError(t, os.Mkdir(staged, installErrorsOpenMode))
			require.NoError(t, os.WriteFile(filepath.Join(staged, installRecoveryNewName),
				[]byte(installRecoveryProducer), installErrorsOpenMode))

			rollbackErr := errors.New(installRecoveryRejectedRename)
			var originalAside string
			var logs bytes.Buffer
			install := InstallRequest{Dir: into, Staging: staging,
				Manifest: &OutputManifest{Roots: []string{installRecoveryRoot, installRecoveryOtherRoot}},
				Log:      zerolog.New(&logs)}
			install.rename = func(from, to string) error {
				if from == destination && originalAside == "" {
					originalAside = to
				} else if block == installRecoveryTakeBack && from == destination ||
					block == installRecoveryRestore && from == originalAside && to == destination {
					return rollbackErr
				}
				return os.Rename(from, to)
			}
			err := replaceOutputRoots(t.Context(), install)
			require.ErrorContains(t, err, installRecoveryOtherRoot)
			require.Contains(t, logs.String(), rollbackErr.Error())
			require.Contains(t, logs.String(), CodeTransportRetained)
			require.Equal(t, installRecoverySnapshot, readInstalled(t, originalAside, installRecoveryPreviousName))
			if block == installRecoveryTakeBack {
				require.Equal(t, installRecoveryProducer, readInstalled(t, destination, installRecoveryNewName))
			} else {
				require.NoDirExists(t, destination)
			}
			require.Equal(t, []string{filepath.Base(originalAside)}, asideLeftovers(t, into),
				"the named original is preserved for recovery")
		})
	}
}
