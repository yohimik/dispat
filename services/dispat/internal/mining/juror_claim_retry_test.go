//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

const claimRetryJobID = "court/retry"

type jurorClaimRetryRuntime struct {
	*memoryMiningRuntime
	claimEnd uint64
	tickets  []uint64
	failures []error
	attempts []uint64
}

func (*jurorClaimRetryRuntime) Address() (string, error) { return "juror/iris", nil }

func (*jurorClaimRetryRuntime) Case(context.Context, string) (marketapi.CaseView, error) {
	return marketapi.CaseView{Phase: marketapi.CaseClaiming, Fee: big.NewInt(1), VotingSeconds: 3600}, nil
}

func (r *jurorClaimRetryRuntime) JuryRound(context.Context, string, uint8) (marketapi.RoundView, error) {
	return marketapi.RoundView{ClaimEnd: r.claimEnd}, nil
}

func (*jurorClaimRetryRuntime) Seats(context.Context, string, uint8) ([]string, error) {
	return nil, nil
}

func (r *jurorClaimRetryRuntime) BestTickets(context.Context, string, uint8, *big.Int, int) ([]uint64, error) {
	return r.tickets, nil
}

func (r *jurorClaimRetryRuntime) ClaimSeat(_ context.Context, _ string, ticket uint64) (string, error) {
	r.attempts = append(r.attempts, ticket)
	if len(r.failures) != 0 {
		err := r.failures[0]
		r.failures = r.failures[1:]
		if err != nil {
			return "", err
		}
	}
	return "seat/receipt", nil
}

func newJurorClaimRetry() (*duty, *jurorClaimRetryRuntime) {
	runtime := &jurorClaimRetryRuntime{
		memoryMiningRuntime: &memoryMiningRuntime{view: marketapi.JobView{
			ID: claimRetryJobID, Status: jobStatusDisputed, TimeoutSeconds: 10,
		}},
		claimEnd: uint64(time.Now().Add(time.Hour).Unix()),
		tickets:  []uint64{7, 9},
	}
	return &duty{
		market: &marketplace{client: runtime}, log: zerolog.Nop(),
		claimed: map[string]uint8{}, work: newReexecutions(1),
	}, runtime
}

func checkJurorClaimTick(t *testing.T, juror *duty) {
	t.Helper()
	isFinished, err := juror.judge(t.Context(), claimRetryJobID, 1, marketapi.VoteRecord{}, false)
	require.NoError(t, err)
	require.False(t, isFinished, "the current round is still taking claims")
}

func TestJurorRetriesOnlyWhenNoSeatAndAClaimWasUnresolved(t *testing.T) {
	t.Run("transient and generic estimate errors", func(t *testing.T) {
		juror, runtime := newJurorClaimRetry()
		runtime.failures = []error{errors.New("fixture RPC unavailable"), marketapi.ErrRejectedEstimate}
		checkJurorClaimTick(t, juror)
		require.Equal(t, []uint64{7, 9}, runtime.attempts)
		require.Zero(t, juror.work.backlog())

		checkJurorClaimTick(t, juror)
		require.Equal(t, []uint64{7, 9, 7, 9}, runtime.attempts)
		require.Equal(t, 10*time.Second, juror.work.backlog(), "one re-execution for the successful round")
		checkJurorClaimTick(t, juror)
		require.Len(t, runtime.attempts, 4)
	})

	t.Run("a seat suppresses the next claim despite another error", func(t *testing.T) {
		juror, runtime := newJurorClaimRetry()
		runtime.failures = []error{nil, errors.New("fixture journal locked")}
		checkJurorClaimTick(t, juror)
		checkJurorClaimTick(t, juror)
		require.Equal(t, []uint64{7, 9}, runtime.attempts)
		require.Equal(t, 10*time.Second, juror.work.backlog())
	})

	t.Run("a ticket becomes available in an open round", func(t *testing.T) {
		juror, runtime := newJurorClaimRetry()
		runtime.tickets = nil
		checkJurorClaimTick(t, juror)
		require.Empty(t, runtime.attempts)
		runtime.tickets = []uint64{11}
		checkJurorClaimTick(t, juror)
		require.Equal(t, []uint64{11}, runtime.attempts)
	})
}
