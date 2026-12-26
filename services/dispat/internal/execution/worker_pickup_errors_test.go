//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

const (
	workerPickupErrorsLeaseID    = "lease-under-test"
	workerPickupErrorsClosedMode = 0o000
	workerPickupErrorsReadOnly   = 0o500
	workerPickupErrorsDenied     = "permission denied"
)

// workerPickupErrorsWorker is a worker whose private state lives in a fresh
// folder, with the pickup folder already made.
func workerPickupErrorsWorker(t *testing.T) (*Worker, string) {
	t.Helper()
	w := &Worker{StateDir: t.TempDir()}
	path := w.pickupStatePath(workerPickupErrorsLeaseID)
	require.NoError(t, os.MkdirAll(filepath.Dir(path), workerPickupDirectoryMode))
	return w, path
}

func workerPickupErrorsChmod(t *testing.T, path string, mode, restore os.FileMode) {
	t.Helper()
	require.NoError(t, os.Chmod(path, mode))
	t.Cleanup(func() { _ = os.Chmod(path, restore) })
}

func TestWorkerPickupErrorsStateReadRefusesUnsafeDocuments(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, path string)
		want  string
	}{
		{name: "pickup folder closed", want: workerPickupErrorsDenied,
			setup: func(t *testing.T, path string) {
				workerPickupErrorsChmod(t, filepath.Dir(path), workerPickupErrorsClosedMode, workerPickupDirectoryMode)
			}},
		{name: "state is a link", want: workerPickupStateSymlinkError,
			setup: func(t *testing.T, path string) {
				require.NoError(t, os.Symlink(filepath.Join(filepath.Dir(path), "elsewhere"), path))
			}},
		{name: "state beyond its bound", want: workerPickupStateSizeError,
			setup: func(t *testing.T, path string) {
				require.NoError(t, os.WriteFile(path, []byte(strings.Repeat(" ", workerPickupStateMaximumBytes+1)), workerPickupFileMode))
			}},
		{name: "state unreadable", want: workerPickupErrorsDenied,
			setup: func(t *testing.T, path string) {
				require.NoError(t, os.WriteFile(path, []byte("{}"), workerPickupFileMode))
				workerPickupErrorsChmod(t, path, workerPickupErrorsClosedMode, workerPickupFileMode)
			}},
		{name: "state with an unknown field", want: "unknown field",
			setup: func(t *testing.T, path string) {
				require.NoError(t, os.WriteFile(path, []byte(`{"stolen":true}`), workerPickupFileMode))
			}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			w, path := workerPickupErrorsWorker(t)
			test.setup(t, path)

			state, found, err := w.readPickupState(workerPickupErrorsLeaseID)

			require.ErrorContains(t, err, test.want)
			require.False(t, found)
			require.Equal(t, workerPickupState{}, state)

			_, _, err = w.preparePickupOutcome(t.Context(), pickupOutcomeRequest{
				Task: &claimedTask{slotLease: NodeSlotLease{ID: workerPickupErrorsLeaseID}}})
			require.ErrorContains(t, err, test.want, "an outcome is never prepared over unreadable private state")
		})
	}
}

func TestWorkerPickupErrorsOutcomeNeedsADurableLease(t *testing.T) {
	w, _ := workerPickupErrorsWorker(t)
	for _, task := range []*claimedTask{nil, {}} {
		result, oid, err := w.preparePickupOutcome(t.Context(), pickupOutcomeRequest{Task: task})
		require.ErrorContains(t, err, workerPickupStateError)
		require.Empty(t, oid)
		require.Equal(t, Result{}, result)
	}
}

func TestWorkerPickupErrorsStateWriteNamesTheFailedStep(t *testing.T) {
	tests := []struct {
		name  string
		state workerPickupState
		setup func(t *testing.T, w *Worker, path string)
		want  string
	}{
		{name: "state folder is a file", want: "not a directory",
			state: workerPickupState{LeaseID: workerPickupErrorsLeaseID},
			setup: func(t *testing.T, w *Worker, _ string) {
				w.StateDir = filepath.Join(w.StateDir, "file")
				require.NoError(t, os.WriteFile(w.StateDir, nil, workerPickupFileMode))
			}},
		{name: "state beyond its bound", want: workerPickupStateSizeError,
			state: workerPickupState{LeaseID: workerPickupErrorsLeaseID,
				ResultDocumentDigest: strings.Repeat("d", workerPickupStateMaximumBytes)},
			setup: func(*testing.T, *Worker, string) {}},
		{name: "pickup folder read-only", want: workerPickupErrorsDenied,
			state: workerPickupState{LeaseID: workerPickupErrorsLeaseID},
			setup: func(t *testing.T, _ *Worker, path string) {
				workerPickupErrorsChmod(t, filepath.Dir(path), workerPickupErrorsReadOnly, workerPickupDirectoryMode)
			}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			w, path := workerPickupErrorsWorker(t)
			test.setup(t, w, path)

			require.ErrorContains(t, w.writePickupState(test.state), test.want)

			_, err := os.Lstat(w.pickupStatePath(workerPickupErrorsLeaseID))
			require.Error(t, err, "a refused write leaves no state behind")
		})
	}
}
