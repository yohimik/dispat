//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"bytes"
	"context"
	"math/big"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

type jurorDutyRuntime struct {
	*deskBoundaryRuntime
	state    marketapi.DutyProgress
	vote     marketapi.VoteRecord
	commits  []marketapi.VoteRecord
	reveals  []string
	forgot   []string
	bond     *big.Int
	isSeated bool
}

func (r *jurorDutyRuntime) DutyState(context.Context) (marketapi.DutyProgress, error) {
	return r.state, r.failure("duty state")
}

func (r *jurorDutyRuntime) SaveDutyState(_ context.Context, state marketapi.DutyProgress) error {
	if err := r.failure("save state"); err != nil {
		return err
	}
	r.state = state
	return nil
}

func (r *jurorDutyRuntime) PendingVotes(context.Context) ([]marketapi.VoteRecord, error) {
	if r.vote.JobID != "" {
		return []marketapi.VoteRecord{r.vote}, r.failure("pending votes")
	}
	return nil, r.failure("pending votes")
}

func (r *jurorDutyRuntime) Seats(ctx context.Context, id string, round uint8) ([]string, error) {
	_, err := r.deskBoundaryRuntime.Seats(ctx, id, round)
	if err == nil && r.isSeated {
		return []string{r.wallet}, nil
	}
	return nil, err
}

func (r *jurorDutyRuntime) CommitVote(ctx context.Context, id string, round uint8, digest [32]byte) (string, error) {
	require.Equal(r.t, r.job.ID, id)
	require.Equal(r.t, id, ctx.Value(deskBoundaryBudgetKey{}))
	require.Equal(r.t, r.current.Round, round)
	r.commits = append(r.commits, marketapi.VoteRecord{JobID: id, Round: round, Digest: digest})
	if err := r.failure("commit"); err != nil {
		return "", err
	}
	r.vote = r.commits[len(r.commits)-1]
	return "test/commit", nil
}

func (r *jurorDutyRuntime) RevealVote(ctx context.Context, id string) (string, error) {
	require.Equal(r.t, r.vote.JobID, id)
	require.Equal(r.t, id, ctx.Value(deskBoundaryBudgetKey{}))
	r.reveals = append(r.reveals, id)
	return "test/reveal", r.failure("reveal")
}

func (r *jurorDutyRuntime) ForgetVote(_ context.Context, id string) error {
	r.forgot = append(r.forgot, id)
	if err := r.failure("forget vote"); err != nil {
		return err
	}
	r.vote = marketapi.VoteRecord{}
	return nil
}

func (r *jurorDutyRuntime) BondBefore(context.Context, string, uint64) (*big.Int, error) {
	return r.bond, r.failure("bond before")
}

func (r *jurorDutyRuntime) LockableBond(context.Context, string) (*big.Int, error) {
	return r.bond, r.failure("lockable bond")
}

func jurorDutyBoundaryFixture(t *testing.T) (*duty, *jurorDutyRuntime, *bytes.Buffer) {
	t.Helper()
	r := &jurorDutyRuntime{deskBoundaryRuntime: newDeskBoundaryRuntime(t, jobStatusDisputed), isSeated: true, bond: big.NewInt(220)}
	// Head is block 17 in the injected backend. The case is already journaled.
	r.state = marketapi.DutyProgress{Next: 18, Cases: []string{r.job.ID}}
	r.current.Phase = marketapi.CaseVoting
	r.round.CommitEnd = r.round.ClaimEnd
	r.round.RevealEnd = r.round.CommitEnd + 3600
	log := new(bytes.Buffer)
	d := newDuty(&marketplace{client: r}, minerCapacity{}, &models.MinerConfig{Juror: true}, zerolog.New(log))
	t.Cleanup(d.work.stop)
	return d, r, log
}

func TestJurorRefusesVotingOnUnavailableDutyEvidence(t *testing.T) {
	for _, step := range []string{"duty state", "save state", "pending votes", "job", "case", "round", "wallet", "seats", "bond before", "lockable bond"} {
		t.Run(step, func(t *testing.T) {
			d, r, log := jurorDutyBoundaryFixture(t)
			r.failStep = step
			expected := r.state
			if step == "bond before" || step == "lockable bond" {
				r.current.Phase = marketapi.CaseSeeding
			}
			err := d.serveJury(t.Context())
			switch step {
			case "duty state", "save state", "pending votes":
				require.ErrorIs(t, err, r.fault)
			default:
				require.NoError(t, err, "other cases can still be served")
				require.Contains(t, log.String(), r.fault.Error())
				require.Contains(t, log.String(), r.job.ID)
			}
			require.Equal(t, expected, r.state)
			require.Empty(t, r.commits)
			require.Empty(t, r.reveals)
			require.Empty(t, r.forgot)
		})
	}
}

func TestJurorRetriesUnconfirmedCommitAndRevealWithoutDuplicatingThem(t *testing.T) {
	d, r, logs := jurorDutyBoundaryFixture(t)
	digest := [32]byte{0x71}
	key := reexecutionKey{job: r.job.ID}
	// Supply the finished command's digest without starting a runner or clock.
	d.work.runs[key] = &reexecution{isStarted: true, done: true, digest: digest, cancel: func() {}}
	for _, step := range []string{"commit", "reveal"} {
		t.Run(step, func(t *testing.T) {
			if step == "reveal" {
				r.round.CommitEnd = 1
			}
			r.failStep = step
			logs.Reset()
			require.NoError(t, d.serveJury(t.Context()))
			require.Contains(t, logs.String(), r.fault.Error())
			require.Contains(t, r.state.Cases, r.job.ID)
			r.failStep = ""
			require.NoError(t, d.serveJury(t.Context()))
			require.NoError(t, d.serveJury(t.Context()), "the subsequent pass cannot repeat the confirmed call")
		})
	}
	committed := marketapi.VoteRecord{JobID: r.job.ID, Digest: digest}
	require.Equal(t, []marketapi.VoteRecord{committed, committed}, r.commits)
	require.Equal(t, committed, r.vote)
	require.Equal(t, []string{r.job.ID, r.job.ID}, r.reveals)
	require.Empty(t, r.forgot)
}

func TestJurorOnlyDropsObsoleteCaseAfterTerminalJobRead(t *testing.T) {
	for _, status := range []string{jobStatusAccepted, jobStatusExpired} {
		t.Run(status, func(t *testing.T) {
			d, r, _ := jurorDutyBoundaryFixture(t)
			r.job.Status = status
			r.vote = marketapi.VoteRecord{JobID: r.job.ID, Digest: [32]byte{0x71}}
			r.failStep = "forget vote"
			require.ErrorIs(t, d.serveJury(t.Context()), r.fault)
			require.Equal(t, []string{r.job.ID}, r.forgot)
			require.Equal(t, []string{r.job.ID}, r.state.Cases)
			r.failStep = ""
			require.NoError(t, d.serveJury(t.Context()))
			require.Empty(t, r.state.Cases)
			require.Equal(t, []string{r.job.ID, r.job.ID}, r.forgot)
			require.Empty(t, r.commits)
			require.Empty(t, r.reveals)
		})
	}
}

func TestJurorSkipsAnAppealSeatBarredToItsAppellant(t *testing.T) {
	d, r, _ := jurorDutyBoundaryFixture(t)
	r.current.Phase, r.current.Round = marketapi.CaseClaiming, 1
	r.current.Appellant = "Juror/Iris"
	r.round.ClaimEnd = uint64(time.Now().Add(time.Hour).Unix())
	done, err := d.judge(t.Context(), r.job.ID, 17, marketapi.VoteRecord{}, false)
	require.NoError(t, err)
	require.True(t, done, "an appellant without this round's vote has no jury duty in its own appeal")
	require.EqualValues(t, 2, d.claimed[r.job.ID])
	require.Empty(t, r.attempted)
	require.Empty(t, r.commits)
}
