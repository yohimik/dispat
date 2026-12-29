//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

type stakeQualificationRuntime struct {
	*memoryMiningRuntime
	fault error
	fail  string
	reads []string
}

func (r *stakeQualificationRuntime) Signer() (marketapi.AccountRef, error) {
	r.reads = append(r.reads, "signer")
	if r.fail == "signer" {
		return marketapi.AccountRef{}, r.fault
	}
	return r.memoryMiningRuntime.Signer()
}

func (r *stakeQualificationRuntime) AvailableStake(ctx context.Context, request marketapi.AssetAccount) (marketapi.Amount, error) {
	r.reads = append(r.reads, "available")
	if r.fail == "available" {
		return marketapi.Amount{}, r.fault
	}
	return r.memoryMiningRuntime.AvailableStake(ctx, request)
}

func (r *stakeQualificationRuntime) RequiredStake(ctx context.Context, job marketapi.JobRef, rank int) (marketapi.Amount, error) {
	r.reads = append(r.reads, "required")
	if r.fail == "required" {
		return marketapi.Amount{}, r.fault
	}
	return r.memoryMiningRuntime.RequiredStake(ctx, job, rank)
}

func (r *stakeQualificationRuntime) FormatAmount(amount marketapi.Amount) (string, error) {
	r.reads = append(r.reads, "format "+amount.BaseUnits())
	if r.fail == "format "+amount.BaseUnits() {
		return "", r.fault
	}
	return r.memoryMiningRuntime.FormatAmount(amount)
}

func TestBondedCommitRequiresQualifiedStakeAtItsObservedRank(t *testing.T) {
	for _, tc := range []struct {
		name, fault string
		reads       []string
	}{
		{"unavailable signer", "signer", []string{"signer"}},
		{"unavailable stake balance", "available", []string{"signer", "available"}},
		{"unavailable lock quote", "required", []string{"signer", "available", "required"}},
		{"gas cannot pay the bond", "wrong asset", []string{"signer", "available", "required"}},
		{"invalid lock notation", "format 2001", []string{"signer", "available", "required", "format 2001"}},
		{"invalid balance notation", "format 2000", []string{"signer", "available", "required", "format 2001", "format 2000"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, work := newMemoryMiningRuntime(t)
			state.view.Bonded, state.phase, state.rank = true, marketapi.PhaseExecuting, 2
			asset := state.PaymentAsset()
			availableAsset := asset
			if tc.fault == "wrong asset" {
				availableAsset = state.GasAsset()
			}
			var err error
			state.stake, err = marketapi.NewAmount(availableAsset, "2000")
			require.NoError(t, err)
			state.required, err = marketapi.NewAmount(asset, "2001")
			require.NoError(t, err)
			r := &stakeQualificationRuntime{memoryMiningRuntime: state, fail: tc.fault, fault: errors.New("stake state unavailable")}
			m := &marketplace{client: r}
			result := marketapi.PendingResult{JobID: work.JobID, Digest: [32]byte{1}, Salt: [32]byte{2}}
			err = m.Commit(t.Context(), work.JobID, result.Digest, result.Salt)
			if tc.fault == "wrong asset" {
				require.Error(t, err)
			} else {
				require.ErrorIs(t, err, r.fault)
			}
			require.Equal(t, tc.reads, r.reads)
			require.Empty(t, state.committed)
			require.Equal(t, marketapi.PhaseExecuting, state.phase)

			state.stake = state.required
			r.fail = ""
			require.NoError(t, m.Commit(t.Context(), work.JobID, result.Digest, result.Salt))
			require.Equal(t, result, state.committed)
			require.Equal(t, state.rank, state.readRank)
			require.Equal(t, marketapi.PhaseCommitted, state.phase)
		})
	}
}
