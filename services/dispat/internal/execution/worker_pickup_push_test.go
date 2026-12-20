// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
)

const workerPickupListingArgument = `"ls-remote"`

// TestWorkerPickupCreateIsNotPrecededByAListing: a pickup ref is confirmed by
// its create-only push alone. The push refuses a branch carrying another
// object and answers success for this exact one, so no listing comes before
// it: on a hosted remote each listing is a round trip before the command can
// start.
func TestWorkerPickupCreateIsNotPrecededByAListing(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	var trace bytes.Buffer
	fixture.remote.git.Log = zerolog.New(&trace).Level(zerolog.TraceLevel)
	state, err := fixture.worker.ensurePickupPending(t.Context(), fixture.task)
	require.NoError(t, err)
	require.Zero(t, strings.Count(trace.String(), workerPickupListingArgument),
		"a create the push reports applied is confirmed without a listing")
	fixture.remote.git.Log = zerolog.Nop()
	tip, err := fixture.worker.pickupRemoteTip(t.Context(), state.PendingBranch)
	require.NoError(t, err)
	require.Equal(t, state.PendingOID, tip, "the pending ref is at its exact signed object")
}

// TestWorkerPickupCreateRefusesABranchCarryingAnotherObject: without a read
// before the push, a pending branch that already carries another object is
// still refused: the create-only push is rejected, the read that settles it
// finds the other object, and nothing on the branch moves.
func TestWorkerPickupCreateRefusesABranchCarryingAnotherObject(t *testing.T) {
	fixture := newWorkerPickupFixture(t)
	hook := filepath.Join(fixture.remote.endpoint, "hooks", "pre-receive")
	require.NoError(t, os.WriteFile(hook, []byte(workerPickupTestRejectHook), 0o700))
	_, err := fixture.worker.ensurePickupPending(t.Context(), fixture.task)
	require.Error(t, err)
	state, found, err := fixture.worker.readPickupState(fixture.task.slotLease.ID)
	require.NoError(t, err)
	require.True(t, found)
	require.NoError(t, os.Remove(hook))
	foreign := fixture.task.claimed
	require.NotEqual(t, state.PendingOID, foreign)
	require.NoError(t, fixture.remote.git.PushCreate(t.Context(), fixture.remote.endpoint,
		foreign, state.PendingBranch), "another object took the pending branch")

	_, err = fixture.restartedWorker().ensurePickupPending(t.Context(), fixture.task)
	require.ErrorContains(t, err, "carries another object")
	tip, err := fixture.worker.pickupRemoteTip(t.Context(), state.PendingBranch)
	require.NoError(t, err)
	require.Equal(t, foreign, tip, "the refused create moved nothing")
}
