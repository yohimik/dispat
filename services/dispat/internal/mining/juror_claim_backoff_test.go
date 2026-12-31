//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

type claimBackoffRuntime struct {
	*jurorClaimRetryRuntime
	round     uint8
	polls     []uint8
	seatReads int
	jobReads  int
}

func (r *claimBackoffRuntime) Job(ctx context.Context, id string) (marketapi.JobView, error) {
	r.jobReads++
	return r.jurorClaimRetryRuntime.Job(ctx, id)
}

func (r *claimBackoffRuntime) Case(ctx context.Context, id string) (marketapi.CaseView, error) {
	current, err := r.jurorClaimRetryRuntime.Case(ctx, id)
	current.Round = r.round
	return current, err
}

func (r *claimBackoffRuntime) BestTickets(ctx context.Context, id string, round uint8, lock *big.Int, seats int) ([]uint64, error) {
	r.polls = append(r.polls, round)
	return r.jurorClaimRetryRuntime.BestTickets(ctx, id, round, lock, seats)
}

func (r *claimBackoffRuntime) Seats(ctx context.Context, id string, round uint8) ([]string, error) {
	r.seatReads++
	return r.jurorClaimRetryRuntime.Seats(ctx, id, round)
}

func newClaimBackoffFixture() (*duty, *claimBackoffRuntime, *time.Time) {
	juror, retry := newJurorClaimRetry()
	runtime := &claimBackoffRuntime{jurorClaimRetryRuntime: retry}
	juror.market.client = runtime
	now := time.Now().Truncate(time.Second)
	juror.now = func() time.Time { return now }
	return juror, runtime, &now
}

func TestJurorBacksOffAfterRepeatUnresolvedClaims(t *testing.T) {
	for _, test := range []struct {
		name     string
		tickets  []uint64
		failures []error
		attempts []uint64
	}{
		{name: "no currently lockable tickets"},
		{
			name:    "an estimate refusal and a definite revert",
			tickets: []uint64{7, 9},
			failures: []error{
				marketapi.ErrRejectedEstimate, marketapi.ErrContractReverted,
				fmt.Errorf("temporarily refused: %w", marketapi.ErrRejectedEstimate), marketapi.ErrContractReverted,
			},
			attempts: []uint64{7, 9, 7, 9},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			juror, runtime, now := newClaimBackoffFixture()
			interval := paced(juror.market.MiningTiming().DutyInterval)
			runtime.tickets, runtime.failures = test.tickets, test.failures

			checkJurorClaimTick(t, juror)
			*now = now.Add(interval)
			checkJurorClaimTick(t, juror)
			require.Equal(t, []uint8{0, 0}, runtime.polls, "the first retry remains available")
			require.Equal(t, test.attempts, runtime.attempts)
			require.Zero(t, juror.work.backlog())

			runtime.tickets = []uint64{11}
			*now = now.Add(interval)
			checkJurorClaimTick(t, juror)
			require.Len(t, runtime.polls, 2, "a repeated unresolved result skips this ticket poll")
			require.Equal(t, test.attempts, runtime.attempts)
			require.Equal(t, 3, runtime.seatReads, "seat observation continues during backoff")
			require.Equal(t, 6, runtime.jobReads, "case advancement continues during backoff")

			*now = now.Add(interval)
			checkJurorClaimTick(t, juror)
			require.Len(t, runtime.polls, 3, "the next eligible tick reads fresh tickets")
			require.Equal(t, append(test.attempts, 11), runtime.attempts)
			require.Equal(t, 10*time.Second, juror.work.backlog())
		})
	}
}

func TestJurorClaimBackoffLeavesNewRoundsAndFinalIntervalAvailable(t *testing.T) {
	t.Run("a new round does not inherit the previous wait", func(t *testing.T) {
		juror, runtime, now := newClaimBackoffFixture()
		interval := paced(juror.market.MiningTiming().DutyInterval)
		runtime.tickets = nil
		checkJurorClaimTick(t, juror)
		*now = now.Add(interval)
		checkJurorClaimTick(t, juror)

		runtime.round, runtime.tickets = 1, []uint64{17}
		checkJurorClaimTick(t, juror)
		require.Equal(t, []uint8{0, 0, 1}, runtime.polls)
		require.Equal(t, []uint64{17}, runtime.attempts)
	})

	t.Run("there is a last opportunity before claim close", func(t *testing.T) {
		juror, runtime, now := newClaimBackoffFixture()
		interval := paced(juror.market.MiningTiming().DutyInterval)
		runtime.tickets = nil
		claimEnd := time.Unix(int64(runtime.claimEnd), 0)
		*now = claimEnd.Add(-3 * interval)
		checkJurorClaimTick(t, juror)
		*now = now.Add(3 * interval / 2)
		checkJurorClaimTick(t, juror)

		runtime.tickets = []uint64{23}
		*now = claimEnd.Add(-interval)
		checkJurorClaimTick(t, juror)
		require.Len(t, runtime.polls, 3)
		require.Equal(t, []uint64{23}, runtime.attempts)
	})

	t.Run("a late tick inside the backoff still polls before claim close", func(t *testing.T) {
		juror, runtime, now := newClaimBackoffFixture()
		interval := paced(juror.market.MiningTiming().DutyInterval)
		runtime.tickets = nil
		claimEnd := time.Unix(int64(runtime.claimEnd), 0)
		*now = claimEnd.Add(-4 * interval)
		checkJurorClaimTick(t, juror)
		*now = now.Add(interval)
		checkJurorClaimTick(t, juror)
		require.Len(t, runtime.polls, 2)

		// The sweep's work pushed this tick past the plain interval, and the
		// next one lands after claim close: this is the last useful tick.
		runtime.tickets = []uint64{29}
		*now = claimEnd.Add(-interval - time.Second)
		checkJurorClaimTick(t, juror)
		require.Len(t, runtime.polls, 3)
		require.Equal(t, []uint64{29}, runtime.attempts)
	})
}
