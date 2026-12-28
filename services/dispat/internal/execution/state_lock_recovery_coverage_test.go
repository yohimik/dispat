// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

const (
	stateLockRecoveryNode         = "state-recovery-worker"
	stateLockRecoveryEndpoint     = "file:///srv/dispat/recovery.git"
	stateLockRecoveryPayload      = "state claim backing path"
	stateLockRecoveryPayloadFile  = "preserved"
	stateLockRecoveryPIDCharacter = "1"
)

func TestNodeStateRecoversAfterUnreadableLockWithoutDeletingItsContents(t *testing.T) {
	root := t.TempDir()
	lock := filepath.Join(root, stateLockRecoveryNode, stateLockFile)
	require.NoError(t, os.MkdirAll(lock, interpretationCheckoutDirMode))
	payload := filepath.Join(lock, stateLockRecoveryPayloadFile)
	require.NoError(t, os.WriteFile(payload, []byte(stateLockRecoveryPayload), stateStorageFileMode))
	claimer := newNodeStateClaimer()
	claimer.settle = func(time.Duration) {}

	state, release, err := claimer.open(root, stateLockRecoveryNode, stateLockRecoveryEndpoint)
	require.ErrorContains(t, err, lock)
	require.ErrorContains(t, err, "reading the worker state lock")
	require.Nil(t, state)
	require.Nil(t, release)
	require.Equal(t, stateLockRecoveryPayload, readSnapshotFixtureFile(t, lock, stateLockRecoveryPayloadFile))

	require.NoError(t, os.Remove(payload))
	require.NoError(t, os.Remove(lock))
	state, release, err = claimer.open(root, stateLockRecoveryNode, stateLockRecoveryEndpoint)
	require.NoError(t, err)
	require.NoError(t, state.VerifyOwner())
	require.Equal(t, strconv.Itoa(os.Getpid()), readSnapshotFixtureFile(t, state.Dir, stateLockFile))

	oversized := strings.Repeat(stateLockRecoveryPIDCharacter, stateLockOwnerMaxBytes+1)
	require.NoError(t, os.WriteFile(lock, []byte(oversized), stateStorageFileMode))
	err = release()
	require.ErrorContains(t, err, "releasing the worker state lock")
	require.ErrorContains(t, err, "lock owner exceeds")
	require.Equal(t, oversized, readSnapshotFixtureFile(t, state.Dir, stateLockFile))

	require.NoError(t, os.Remove(lock))
	_, release, err = claimer.open(root, stateLockRecoveryNode, stateLockRecoveryEndpoint)
	require.NoError(t, err, "the failed pid-file cleanup still releases the exclusive lock")
	require.NoError(t, os.Remove(lock))
	require.NoError(t, release())
}
