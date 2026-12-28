//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package app

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const (
	probeRetirementMissingKeyCase         = "missing signing key"
	probeRetirementWrongKeyCase           = "wrong signing key"
	probeRetirementWrongRunCase           = "another run"
	probeRetirementRefusalCase            = "remote refuses exact deletion"
	probeRetirementUnavailableCase        = "mailbox is unavailable"
	probeRetirementDisplacedDirectoryName = "displaced-mailbox"
	probeRetirementRefusalWarning         = "a probe branch of a run that is over could not be deleted"
	probeRetirementOtherRunDigit          = "8"
	probeRetirementFileScheme             = "file://"
	probeRetirementHooksDirectoryName     = "hooks"
	probeRetirementPreReceiveFileName     = "pre-receive"
	probeRetirementRefusalScript          = "#!/bin/sh\nexit 1\n"
	retirementReadRefCommand              = "rev-parse"
	probeRetirementWarningField           = `"level":"warn"`
)

func TestPriorProbeRetirementPreservesTheExactRefUntilVerifiedAndAccepted(t *testing.T) {
	for _, test := range []struct {
		name, warning string
	}{
		{probeRetirementMissingKeyCase, retainedRunProbeRetireSkippedMessage},
		{probeRetirementWrongKeyCase, retainedRunProbeRetireSkippedMessage},
		{probeRetirementWrongRunCase, retainedRunProbeRetireOtherRunMessage},
		{probeRetirementRefusalCase, probeRetirementRefusalWarning},
		{probeRetirementUnavailableCase, retainedRunProbeRetireFailedMessage},
	} {
		t.Run(test.name, func(t *testing.T) {
			f := newRetainedRecoveryFixture(t)
			t.Cleanup(f.app.git.CloseLocalRemotes)
			f.settings.Execution.SecretEnv = probeReconcileSecretEnvName
			t.Setenv(probeReconcileSecretEnvName, probeReconcileSecretText)
			ref := offerProbeForInterruptedFirstRun(t, f.app, probeRetirementFileScheme+f.remote)
			tip := recordGit(t, f.remote, retirementReadRefCommand, ref)
			identity, err := f.journal.read()
			require.NoError(t, err)
			fromJournal := identity
			var log bytes.Buffer
			cold := newTestApp(f.root, f.settings, zerolog.New(&log))
			t.Cleanup(cold.git.CloseLocalRemotes)
			expectedRemote := f.remote
			hook := filepath.Join(f.remote, probeRetirementHooksDirectoryName, probeRetirementPreReceiveFileName)
			switch test.name {
			case probeRetirementMissingKeyCase:
				t.Setenv(probeReconcileSecretEnvName, retainedRunAbsentValueText)
			case probeRetirementWrongKeyCase:
				t.Setenv(probeReconcileSecretEnvName, reconcileRecoveryOtherSigner)
			case probeRetirementWrongRunCase:
				fromJournal.Run = runJournalErrorsRun(probeRetirementOtherRunDigit)
			case probeRetirementRefusalCase:
				require.NoError(t, os.WriteFile(hook, []byte(probeRetirementRefusalScript), probeReconcileHookPermissions))
			case probeRetirementUnavailableCase:
				expectedRemote = filepath.Join(t.TempDir(), probeRetirementDisplacedDirectoryName)
				require.NoError(t, os.Rename(f.remote, expectedRemote))
			}

			cold.retireOverRunProbes(t.Context(), fromJournal)
			require.Contains(t, log.String(), probeRetirementWarningField)
			require.Contains(t, log.String(), test.warning)
			require.Equal(t, tip, recordGit(t, expectedRemote, retirementReadRefCommand, ref))
			retained, err := f.journal.read()
			require.NoError(t, err)
			require.Equal(t, identity, retained)

			if test.name == probeRetirementRefusalCase {
				require.NoError(t, os.Remove(hook))
			}
			if test.name == probeRetirementUnavailableCase {
				require.NoError(t, os.Rename(expectedRemote, f.remote))
			}
			t.Setenv(probeReconcileSecretEnvName, probeReconcileSecretText)
			log.Reset()
			cold.retireOverRunProbes(t.Context(), identity)
			require.NotContains(t, log.String(), probeRetirementWarningField)
			require.Empty(t, recordGitRefsForProbeReconcile(t, f.remote))
		})
	}
}
