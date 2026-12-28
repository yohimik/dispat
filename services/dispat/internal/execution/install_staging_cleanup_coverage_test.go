//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	installStagingRecoveryPackagePath   = "packages/core"
	installStagingRecoverySiblingFile   = "dist/distinct.txt"
	installStagingRecoverySiblingBytes  = "independent output"
	installStagingRecoveryBlockedFolder = "retained-staging"
	installStagingRecoveryRetainedFile  = "leftover"
	installStagingRecoveryClearError    = "clearing the staging folder"
	installStagingRecoveryWarning       = "a staging folder was not removed"
)

func TestOutputInstallSeparatesStagingRefusalFromCleanupAfterSuccessfulMove(t *testing.T) {
	for _, install := range []struct {
		name         string
		run          func(context.Context, InstallRequest) error
		keepsSibling bool
	}{
		{name: "replace roots", run: InstallOutputs},
		{name: "merge files", run: MergeInstallOutputs, keepsSibling: true},
	} {
		t.Run(install.name, func(t *testing.T) {
			fixture := newOutputFixture(t, installStagingRecoveryPackagePath)
			fixture.write(t, installErrorsPath, installRecoveryProducer, installErrorsOpenMode)
			manifest, err := fixture.capture(t, []string{installErrorsRoot}, testLimits)
			require.NoError(t, err)
			destination := t.TempDir()
			require.NoError(t, os.Mkdir(filepath.Join(destination, installErrorsRoot), installErrorsOpenMode))
			require.NoError(t, os.WriteFile(filepath.Join(destination, installErrorsPath),
				[]byte(installRecoverySnapshot), installErrorsOpenMode))
			require.NoError(t, os.WriteFile(filepath.Join(destination, installStagingRecoverySiblingFile),
				[]byte(installStagingRecoverySiblingBytes), installErrorsOpenMode))

			staging := filepath.Join(t.TempDir(), stagingDirName)
			blocked := filepath.Join(staging, installStagingRecoveryBlockedFolder)
			retained := filepath.Join(blocked, installStagingRecoveryRetainedFile)
			require.NoError(t, os.MkdirAll(blocked, installErrorsOpenMode))
			require.NoError(t, os.WriteFile(retained, []byte(installRecoverySnapshot), installErrorsOpenMode))
			require.NoError(t, os.Chmod(blocked, installErrorsReadOnly))
			t.Cleanup(func() { _ = os.Chmod(blocked, installErrorsOpenMode) })
			logs := &lockedBuffer{}
			request := InstallRequest{Git: fixture.git, Manifest: manifest,
				Dir: destination, Staging: staging, Log: zerolog.New(logs)}

			err = install.run(t.Context(), request)
			require.ErrorContains(t, err, installStagingRecoveryClearError)
			require.ErrorIs(t, err, os.ErrPermission)
			require.Equal(t, installRecoverySnapshot, readInstalled(t, destination, installErrorsPath))
			require.Equal(t, installStagingRecoverySiblingBytes, readInstalled(t, destination, installStagingRecoverySiblingFile))
			require.FileExists(t, retained)

			require.NoError(t, os.Chmod(blocked, installErrorsOpenMode))
			request.rename = func(from, to string) error {
				if err := os.Rename(from, to); err != nil {
					return err
				}
				switch from {
				case filepath.Join(staging, installErrorsRoot), filepath.Join(staging, installErrorsPath):
					require.NoError(t, os.Mkdir(blocked, installErrorsOpenMode))
					require.NoError(t, os.WriteFile(retained, []byte(installRecoverySnapshot), installErrorsOpenMode))
					require.NoError(t, os.Chmod(blocked, installErrorsReadOnly))
				}
				return nil
			}
			require.NoError(t, install.run(t.Context(), request))
			require.Equal(t, installRecoveryProducer, readInstalled(t, destination, installErrorsPath))
			if install.keepsSibling {
				require.Equal(t, installStagingRecoverySiblingBytes, readInstalled(t, destination, installStagingRecoverySiblingFile))
			} else {
				require.NoFileExists(t, filepath.Join(destination, installStagingRecoverySiblingFile))
			}
			require.FileExists(t, retained)
			warnings := logs.lines(t, installStagingRecoveryWarning)
			require.Len(t, warnings, 1)
			require.Equal(t, "warn", warnings[0]["level"])
			require.Equal(t, CodeTransportRetained, warnings[0]["code"])
		})
	}
}
