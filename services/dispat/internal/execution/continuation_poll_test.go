//go:build linux || darwin

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/kit/pkg/clock"
)

func TestRejectedContinuationWakesTheNextClaimBeforeThePollTimer(t *testing.T) {

	const otherRun = "next-run"
	const timerFired = "the released slot had to wait for the next poll timer"
	const missingWake = "the failed report returned its slot without waking the poll"
	mismatch := newContinuationMismatch(t)
	next := newCompiledRefreshFixtureForRun(t, otherRun)
	next.parkClaimsOnCapacity(t)
	// The two runs have separate return channels but compete for one slot.
	next.worker.slots = mismatch.worker.slots
	pick := func() {
		_, err := next.worker.pickCompiledTasks(t.Context(), next.run)
		require.NoError(t, err)
	}
	pick()
	require.Empty(t, next.proposals)
	wake := mismatch.worker.pollNotifications()
	require.Empty(t, wake)
	scheduler := clock.NewMock(clock.MockOptions{})
	timer := scheduler.After(maximumPollInterval)
	require.Equal(t, compiledClaimSettled, mismatch.start(t))
	select {
	case <-wake:
		require.Empty(t, mismatch.worker.slots)
		pick()
		require.NotEmpty(t, next.proposals)
	case <-timer:
		t.Fatal(timerFired)
	default:
		t.Fatal(missingWake)
	}
}
