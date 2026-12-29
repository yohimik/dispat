//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"bytes"
	"context"
	"errors"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

type revealResumeRuntime struct {
	*deskBoundaryRuntime
	phase             marketapi.AssignmentPhase
	pending           []marketapi.PendingResult
	revealed          []marketapi.PendingResult
	forgot            []string
	forgotUncommitted []string
	closed            bool
}

func (r *revealResumeRuntime) Job(ctx context.Context, id string) (marketapi.JobView, error) {
	switch r.failStep {
	case "unknown":
		return marketapi.JobView{}, marketapi.ErrUnknownJob
	case "unknown cleanup":
		return marketapi.JobView{}, marketapi.ErrUnknownJob
	default:
		return r.deskBoundaryRuntime.Job(ctx, id)
	}
}

func (r *revealResumeRuntime) Assignment(_ context.Context, id, wallet string) (marketapi.AssignmentView, error) {
	r.t.Helper()
	require.Equal(r.t, r.job.ID, id)
	require.Equal(r.t, r.wallet, wallet)
	return marketapi.AssignmentView{Phase: r.phase}, r.failure("assignment")
}

func (r *revealResumeRuntime) ForgetReveal(_ context.Context, id string) error {
	r.forgot = append(r.forgot, id)
	return r.failure("unknown cleanup")
}

func (r *revealResumeRuntime) ForgetUncommittedReveal(_ context.Context, id string) error {
	r.forgotUncommitted = append(r.forgotUncommitted, id)
	return r.failure("forget uncommitted")
}

func (r *revealResumeRuntime) IsDisclosable(_ context.Context, id string) (bool, error) {
	r.t.Helper()
	require.Equal(r.t, r.job.ID, id)
	return true, r.failure("disclosure")
}

func (r *revealResumeRuntime) Reveal(ctx context.Context, result marketapi.PendingResult) (string, error) {
	r.t.Helper()
	require.Equal(r.t, r.job.ID, result.JobID)
	require.Equal(r.t, result.JobID, ctx.Value(deskBoundaryBudgetKey{}))
	r.revealed = append(r.revealed, result)
	return "test/reveal", r.failure("reveal")
}

func (r *revealResumeRuntime) PendingReveals(context.Context) ([]marketapi.PendingResult, error) {
	return r.pending, r.failure("pending")
}

func (r *revealResumeRuntime) Close() { r.closed = true }

func (r *revealResumeRuntime) ConfiguredGasLimit() (marketapi.Amount, error) {
	return marketapi.Amount{}, r.fault
}

type journalResumeFactory struct {
	marketapi.Factoryx
	runtime marketapi.Runtimex
	err     error
}

func (f journalResumeFactory) Connect(context.Context, marketapi.Connection, zerolog.Logger) (marketapi.Runtimex, error) {
	return f.runtime, f.err
}

func TestRestartRevealPreservesEvidenceUntilTheAssignmentIsKnown(t *testing.T) {
	for _, tc := range []struct {
		name            string
		status          string
		phase           marketapi.AssignmentPhase
		fault           string
		wantError       bool
		wantDelete      bool
		wantUncommitted bool
		wantReveal      bool
	}{
		{name: "unknown job", fault: "unknown", wantDelete: true},
		{name: "unknown job cleanup failed", fault: "unknown cleanup", wantDelete: true, wantError: true},
		{name: "job read failed", status: jobStatusOpen, fault: "job", wantError: true},
		{name: "assignment read failed", status: jobStatusOpen, fault: "assignment", wantError: true},
		{name: "silenced holds challenge evidence", status: jobStatusSilenced, phase: marketapi.PhaseRevealed},
		{name: "uncommitted opening requires guarded cleanup", status: jobStatusOpen, phase: marketapi.PhaseExecuting, wantUncommitted: true},
		{name: "uncommitted cleanup failed", status: jobStatusOpen, phase: marketapi.PhaseExecuting, fault: "forget uncommitted", wantUncommitted: true, wantError: true},
		{name: "accepted job removes obsolete opening", status: jobStatusAccepted, phase: marketapi.PhaseRevealed, wantDelete: true},
		{name: "disclosure read failed", status: jobStatusOpen, phase: marketapi.PhaseCommitted, fault: "disclosure", wantError: true},
		{name: "reveals the original opening", status: jobStatusOpen, phase: marketapi.PhaseCommitted, wantReveal: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &revealResumeRuntime{deskBoundaryRuntime: newDeskBoundaryRuntime(t, tc.status), phase: tc.phase}
			r.failStep = tc.fault
			market := &marketplace{client: r}
			result := marketapi.PendingResult{JobID: r.job.ID, Digest: [32]byte{0x31}, Salt: [32]byte{0x29}}
			err := market.resumeReveal(t.Context(), r.wallet, result)
			if tc.wantError {
				require.ErrorIs(t, err, r.fault)
			} else {
				require.NoError(t, err)
			}
			if tc.wantDelete {
				require.Equal(t, []string{result.JobID}, r.forgot)
			} else {
				require.Empty(t, r.forgot)
			}
			if tc.wantUncommitted {
				require.Equal(t, []string{result.JobID}, r.forgotUncommitted)
			} else {
				require.Empty(t, r.forgotUncommitted)
			}
			if tc.wantReveal {
				require.Equal(t, []marketapi.PendingResult{result}, r.revealed)
			} else {
				require.Empty(t, r.revealed)
			}
		})
	}
}

func TestRestartRevealReportsUnavailableStateWithoutSubmitting(t *testing.T) {
	cfg := &models.MinerConfig{
		Sonic:     &models.SonicConfig{ChainID: 7, Marketplace: "auction/test"},
		Economics: &models.MinerEconomics{MaximumGasPerAttempt: "1 S"},
	}
	for _, tc := range []struct {
		step      string
		wantFatal bool
	}{
		{step: "connection", wantFatal: true},
		{step: "pending", wantFatal: true},
		{step: "wallet", wantFatal: true},
		{step: "assignment"},
	} {
		t.Run(tc.step, func(t *testing.T) {
			r := &revealResumeRuntime{deskBoundaryRuntime: newDeskBoundaryRuntime(t, jobStatusOpen), phase: marketapi.PhaseCommitted}
			result := marketapi.PendingResult{JobID: r.job.ID, Digest: [32]byte{1}, Salt: [32]byte{2}}
			r.pending, r.failStep = []marketapi.PendingResult{result}, tc.step
			factory := journalResumeFactory{runtime: r}
			if tc.step == "connection" {
				factory.err = r.fault
			}
			var log bytes.Buffer
			err := resumeReveals(t.Context(), cfg, zerolog.New(&log), factory)
			if tc.wantFatal {
				require.ErrorIs(t, err, r.fault)
			} else {
				require.NoError(t, err)
				require.Contains(t, log.String(), r.job.ID)
				require.Contains(t, log.String(), "journaled Sonic reveal not completed")
			}
			require.Equal(t, tc.step != "connection", r.closed)
			require.Empty(t, r.forgot)
			require.Empty(t, r.forgotUncommitted)
			require.Empty(t, r.revealed)
			require.Equal(t, []marketapi.PendingResult{result}, r.pending)
		})
	}
}

func TestMinerChainClosesRuntimeWhenTaggedGasCannotBeRead(t *testing.T) {
	r := &revealResumeRuntime{deskBoundaryRuntime: newDeskBoundaryRuntime(t, jobStatusOpen)}
	cfg := &models.MinerConfig{
		Sonic:     &models.SonicConfig{ChainID: 7, Marketplace: "auction/test"},
		Economics: &models.MinerEconomics{MaximumGasPerAttempt: "2.125 pebble"},
	}
	chain, err := MinerChain(t.Context(), cfg, zerolog.Nop(), journalResumeFactory{runtime: r})
	require.ErrorIs(t, err, r.fault)
	require.Nil(t, chain)
	require.True(t, r.closed)

	untouched := errors.New("legacy gas should not ask for a tagged amount")
	r.closed, r.fault = false, untouched
	cfg.Economics.MaximumGasPerAttempt = "1 S"
	chain, err = MinerChain(t.Context(), cfg, zerolog.Nop(), journalResumeFactory{runtime: r})
	require.NoError(t, err)
	require.Equal(t, "1 S", chain.(*marketplace).configuredGasBudget())
	require.False(t, r.closed)
	require.Nil(t, r.rewardLimit)
	chain.Close()
	require.True(t, r.closed)
}
