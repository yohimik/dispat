//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"math/big"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

type stakeDeskRuntime struct {
	*deskBoundaryRuntime
	writes []string
	read   []string
	stake  marketapi.StakeView
}

func (r *stakeDeskRuntime) CheckDeployment(context.Context) error {
	r.read = append(r.read, "deployment")
	return r.failure("deployment")
}

func (r *stakeDeskRuntime) StakeStatus(context.Context, string) (marketapi.StakeView, error) {
	r.read = append(r.read, "stake")
	return r.stake, r.failure("stake")
}

func (r *stakeDeskRuntime) ReleasableBond(context.Context) (*big.Int, error) {
	r.read = append(r.read, "releasable")
	return big.NewInt(10), r.failure("releasable")
}

func (r *stakeDeskRuntime) ReleaseJurorBond(context.Context) (string, error) {
	r.writes = append(r.writes, "release")
	return "test/release", nil
}

func TestStakeDeskRequiresConfirmedFundsBeforeSubmitting(t *testing.T) {
	amount := big.NewInt(100)
	for _, tc := range []struct {
		name, fail string
		send       func(*Desk, context.Context) (string, error)
	}{
		{"deposit checks deployment", "deployment", func(d *Desk, ctx context.Context) (string, error) { return d.DepositStake(ctx, amount) }},
		{"deposit requires wallet balance", "balance", func(d *Desk, ctx context.Context) (string, error) { return d.DepositStake(ctx, amount) }},
		{"withdrawal request needs free stake", "stake", func(d *Desk, ctx context.Context) (string, error) { return d.RequestStakeWithdrawal(ctx, amount) }},
		{"withdrawal needs maturity or credit", "stake", func(d *Desk, ctx context.Context) (string, error) { return d.WithdrawStake(ctx, "") }},
		{"new juror bond needs its old balance", "stake", func(d *Desk, ctx context.Context) (string, error) { return d.SetJurorBond(ctx, amount) }},
		{"increased juror bond checks deployment", "deployment", func(d *Desk, ctx context.Context) (string, error) { return d.SetJurorBond(ctx, amount) }},
		{"release needs current stake", "stake", (*Desk).ReleaseJurorBond},
		{"release needs unreserved funds", "releasable", (*Desk).ReleaseJurorBond},
		{"unbond needs current stake", "stake", (*Desk).Unbond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &stakeDeskRuntime{deskBoundaryRuntime: newDeskBoundaryRuntime(t, jobStatusOpen),
				stake: marketapi.StakeView{JurorBondWei: big.NewInt(10), MinimumJurorWei: big.NewInt(1),
					ReleasingWei: big.NewInt(20), SeatLockedWei: big.NewInt(3), FreeWei: big.NewInt(100)}}
			r.failStep = tc.fail
			d := &Desk{market: &marketplace{client: r}}
			hash, err := tc.send(d, t.Context())
			require.ErrorIs(t, err, r.fault)
			require.Empty(t, hash)
			require.Empty(t, r.writes)
			if tc.fail == "releasable" {
				require.Equal(t, []string{"stake", "releasable"}, r.read)
				r.failStep = ""
				hash, err = d.ReleaseJurorBond(t.Context())
				require.NoError(t, err)
				require.Equal(t, "test/release", hash)
				require.Equal(t, []string{"release"}, r.writes)
			}
		})
	}
}

func TestCaseCommandsRefuseWhenTheJobCannotBeAuthenticated(t *testing.T) {
	ctx := t.Context()
	r := newDeskBoundaryRuntime(t, jobStatusDisputed)
	r.failStep = "job"
	d := &Desk{market: &marketplace{client: r}}
	send := []struct {
		name string
		run  func() (string, error)
	}{
		{"finalize", func() (string, error) { return d.Finalize(ctx, r.job.ID) }},
		{"escalate", func() (string, error) { return d.Escalate(ctx, r.job.ID) }},
		{"expire", func() (string, error) { return d.Expire(ctx, r.job.ID) }},
		{"draw", func() (string, error) { return d.Draw(ctx, r.job.ID) }},
		{"seat", func() (string, error) { return d.Seat(ctx, r.job.ID) }},
		{"vote", func() (string, error) { return d.Vote(ctx, r.job.ID, NoInputsVote) }},
		{"rule", func() (string, error) { return d.Rule(ctx, r.job.ID) }},
		{"appeal", func() (string, error) { return d.Appeal(ctx, r.job.ID) }},
		{"close", func() (string, error) { return d.CloseCase(ctx, r.job.ID) }},
		{"resolve", func() (string, error) { return d.Resolve(ctx, r.job.ID) }},
		{"next", func() (string, error) { return d.Next(ctx, r.job.ID) }},
	}
	for _, operation := range send {
		t.Run(operation.name, func(t *testing.T) {
			result, err := operation.run()
			require.ErrorIs(t, err, r.fault)
			require.Empty(t, result)
			require.Empty(t, r.rewardScope, "the signer budget is untouched without a job")
		})
	}
	seated, err := d.ClaimSeats(ctx, r.job.ID, zerolog.Nop())
	require.ErrorIs(t, err, r.fault)
	require.Empty(t, seated)
}
