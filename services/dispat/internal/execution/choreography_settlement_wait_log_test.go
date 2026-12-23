// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package execution

import (
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestASettlementWaitSaysWhetherItEndedAtItsBound: the line of a Result's wait
// for earlier settlements says whether the wait ended at its bound with a
// settlement still to come, or when every earlier one came. The wait that
// ends before its bound has a bound of seconds, and its settlement comes a
// moment after the wait began, so a slow machine cannot reach the bound
// first.
func TestASettlementWaitSaysWhetherItEndedAtItsBound(t *testing.T) {
	const (
		reachedBound = 20 * time.Millisecond
		farBound     = 30 * time.Second
		settlesAfter = 100 * time.Millisecond
	)
	previous := choreographySettlementPriorityWait
	t.Cleanup(func() { choreographySettlementPriorityWait = previous })
	for _, isBounded := range []bool{true, false} {
		choreographySettlementPriorityWait = reachedBound
		if !isBounded {
			choreographySettlementPriorityWait = farBound
		}
		f := newSettlementEntryFixture(t, "core")
		// The preparer logs through the broker's logger; it is stopped before
		// the logger is replaced, and this test needs no preparation.
		f.stopPreparation()
		var logged strings.Builder
		f.broker.log = zerolog.New(zerolog.SyncWriter(&logged)).Level(zerolog.DebugLevel)
		continuation := f.heldContinuation(t)
		query, err := FormatClaimReceiptQuery(continuation)
		require.NoError(t, err)
		entry := f.broker.registerContinuation(t.Context(), nodeAResultOf(f.build.Task), continuation, query.ProposalDigest)
		if !isBounded {
			f.broker.abandonContinuation(entry)
			// An abandoned entry is no longer waited for; register another
			// whose settlement comes while the Result waits.
			entry = f.broker.registerContinuation(t.Context(), nodeAResultOf(f.build.Task), continuation,
				query.ProposalDigest)
			go func() {
				time.Sleep(settlesAfter)
				f.broker.abandonContinuation(entry)
			}()
		}
		stranger, _, _ := f.strangerContinuation(t)
		started := time.Now()
		f.broker.awaitEarlierSettlements(t.Context(), stranger)
		require.Less(t, time.Since(started), farBound, "the wait ended when the settlement came")
		var lines []string
		for line := range strings.SplitSeq(logged.String(), "\n") {
			if strings.Contains(line, choreographyResultWaitedMessage) {
				lines = append(lines, line)
			}
		}
		require.Len(t, lines, 1, logged.String())
		if isBounded {
			assert.Contains(t, lines[0], `"bounded":true`)
		} else {
			assert.Contains(t, lines[0], `"bounded":false`)
		}
	}
}
