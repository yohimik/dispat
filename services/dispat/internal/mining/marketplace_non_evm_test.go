//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package mining

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/yohimik/dispat/pkg/models"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

const memoryMiningJob = "0x" + "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

var (
	_ marketapi.Factoryx = (*memoryMiningFactory)(nil)
	_ marketapi.Runtimex = (*memoryMiningRuntime)(nil)
)

type memoryMiningFactory struct {
	runtime    *memoryMiningRuntime
	connection marketapi.Connection
}

func (factory *memoryMiningFactory) Connect(_ context.Context, connection marketapi.Connection, _ zerolog.Logger) (marketapi.Runtimex, error) {
	factory.connection = connection
	return factory.runtime, nil
}

func (*memoryMiningFactory) CheckJournal(context.Context, marketapi.Connection, zerolog.Logger) error {
	panic("unexpected journal check")
}

func (*memoryMiningFactory) IsProposalValid(string, string, string, string, string) bool {
	panic("unexpected proposal verification")
}

// A job, assignment and budget in memory. All identities except the job
// token used in signed Work are opaque to the mining caller.
type memoryMiningRuntime struct {
	deployment marketapi.DeploymentRef
	job        marketapi.Job
	view       marketapi.JobView
	phase      marketapi.AssignmentPhase
	stake      marketapi.Amount
	required   marketapi.Amount
	rank       int
	readRank   int
	committed  marketapi.PendingResult
	journal    bool
	closed     bool
}

type memoryMiningBudget struct{}

func newMemoryMiningRuntime(t *testing.T) (*memoryMiningRuntime, Work) {
	t.Helper()
	runtime := &memoryMiningRuntime{
		deployment: marketapi.DeploymentRef{Network: marketapi.NetworkRef{Backend: "memory", Token: "district/east"}, Token: "auction/night"},
		view:       marketapi.JobView{ID: memoryMiningJob, Run: "round/night", Status: jobStatusOpen},
		journal:    true,
	}
	work := Work{
		ID: "slice", Run: "night", Task: "assemble", JobID: memoryMiningJob,
		Count: 1, Attempt: 1, ExpiresAt: 1800000000,
		Terms: Offer{TimeoutSeconds: 30, Matches: 1, MaximumMiners: 1, Reward: "1 S"},
	}
	spec, err := jobSpec(work)
	require.NoError(t, err)
	gross, err := marketapi.NewAmount(runtime.PaymentAsset(), spec.Reward.String())
	require.NoError(t, err)
	runtime.job = marketapi.Job{
		Ref:     marketapi.JobRef{Deployment: runtime.deployment, Token: work.JobID},
		Sponsor: marketapi.AccountRef{Deployment: runtime.deployment, Token: "sponsor/alba"},
		Phase:   marketapi.JobOpen, FullyFunded: true, AmountFunded: gross,
		Spec: marketapi.JobSpec{
			Mode: marketapi.Pinned, Recipe: spec.Recipe, Reward: gross, Matches: 1, MaximumWorkers: 1,
			ExpiresAt: time.Unix(work.ExpiresAt, 0), ExecutionTimeout: 30 * time.Second,
			Work: marketapi.WorkCommitment{Run: spec.Run, Task: spec.Task, Policy: spec.Policy, Attempt: 1},
		},
	}
	return runtime, work
}

func connectMemoryMiner(t *testing.T, runtime *memoryMiningRuntime) *marketplace {
	t.Helper()
	factory := &memoryMiningFactory{runtime: runtime}
	chain, err := MinerChain(t.Context(), &models.MinerConfig{
		Sonic:     &models.SonicConfig{ChainID: 73, Marketplace: "auction/night", RPCEnv: "MEMORY_ENDPOINT", SignerEnv: "MEMORY_SIGNER"},
		Economics: &models.MinerEconomics{MaximumGasPerAttempt: "2.125 pebble"},
	}, zerolog.Nop(), factory)
	require.NoError(t, err)
	t.Cleanup(func() {
		chain.Close()
		require.True(t, runtime.closed)
	})
	require.Equal(t, marketapi.Connection{
		ChainID: 73, Marketplace: "auction/night", RPCEnv: "MEMORY_ENDPOINT", SignerEnv: "MEMORY_SIGNER", GasLimit: "2.125 pebble",
	}, factory.connection)
	connected, ok := chain.(*marketplace)
	require.True(t, ok)
	return connected
}

func TestNonEVMMiningPinnedLifecycle(t *testing.T) {
	runtime, work := newMemoryMiningRuntime(t)
	miner := connectMemoryMiner(t, runtime)
	ctx := t.Context()
	funded := runtime.job.AmountFunded
	runtime.job.AmountFunded, _ = marketapi.NewAmount(runtime.PaymentAsset(), "999")
	_, _, err := miner.Inspect(ctx, work)
	require.ErrorContains(t, err, jobCommitmentError)
	require.Empty(t, runtime.phase)
	runtime.job.AmountFunded = funded

	terms, account, err := miner.Inspect(ctx, work)
	require.NoError(t, err)
	require.Equal(t, "worker/iris", account)
	require.Equal(t, "0.000000000000002125 S", terms.EstimatedGas, "signed offers keep the compatibility gas format")
	require.Equal(t, uint64(7), terms.ClientCompletedTasks)
	require.NoError(t, miner.Claim(ctx, work.JobID))
	_, err = miner.verifyAssignment(ctx, work.JobID, account)
	require.ErrorContains(t, err, unconfirmedAssignmentError)
	require.NoError(t, miner.Confirm(ctx, work.JobID, account))
	deadline, err := miner.verifyAssignment(ctx, work.JobID, account)
	require.NoError(t, err)
	require.EqualValues(t, 1800000012, deadline)

	digest, salt := [32]byte{0x42}, [32]byte{0x79}
	require.NoError(t, miner.Commit(ctx, work.JobID, digest, salt))
	require.Equal(t, marketapi.PendingResult{JobID: work.JobID, Digest: digest, Salt: salt}, runtime.committed)
	require.NoError(t, miner.Reveal(ctx, work.JobID, digest, salt))
	require.Error(t, miner.Accept(ctx, work.JobID, [32]byte{0x43}))
	require.True(t, runtime.journal)
	require.NoError(t, miner.Accept(ctx, work.JobID, digest))
	require.Equal(t, jobStatusAccepted, runtime.view.Status)
	require.False(t, runtime.journal)
}

func TestNonEVMMiningBondedCommitUsesQualifiedStake(t *testing.T) {
	runtime, work := newMemoryMiningRuntime(t)
	runtime.view.Bonded, runtime.phase, runtime.rank = true, marketapi.PhaseExecuting, 2
	runtime.stake, _ = marketapi.NewAmount(runtime.PaymentAsset(), "2000")
	runtime.required, _ = marketapi.NewAmount(runtime.PaymentAsset(), "2001")
	miner := connectMemoryMiner(t, runtime)

	digest, salt := [32]byte{0xa1}, [32]byte{0x33}
	err := miner.Commit(t.Context(), work.JobID, digest, salt)
	require.ErrorContains(t, err, "2.001 pebble")
	require.ErrorContains(t, err, "2.000 pebble")
	require.Equal(t, 2, runtime.readRank)
	require.Equal(t, marketapi.PhaseExecuting, runtime.phase)
	require.Empty(t, runtime.committed)

	runtime.stake = runtime.required
	require.NoError(t, miner.Commit(t.Context(), work.JobID, digest, salt))
	require.Equal(t, marketapi.PendingResult{JobID: work.JobID, Digest: digest, Salt: salt}, runtime.committed)
	require.Equal(t, marketapi.PhaseCommitted, runtime.phase)
}

func (runtime *memoryMiningRuntime) Close()                              { runtime.closed = true }
func (runtime *memoryMiningRuntime) Deployment() marketapi.DeploymentRef { return runtime.deployment }
func (runtime *memoryMiningRuntime) PaymentAsset() marketapi.AssetRef {
	return marketapi.AssetRef{Network: runtime.deployment.Network, Token: "pebbles"}
}
func (runtime *memoryMiningRuntime) GasAsset() marketapi.AssetRef {
	return marketapi.AssetRef{Network: runtime.deployment.Network, Token: "sparks"}
}
func (runtime *memoryMiningRuntime) ConfiguredGasLimit() (marketapi.Amount, error) {
	return marketapi.NewAmount(runtime.GasAsset(), "2125")
}
func (runtime *memoryMiningRuntime) FormatAmount(amount marketapi.Amount) (string, error) {
	if amount.Asset() != runtime.PaymentAsset() {
		return "", fmt.Errorf("unknown stake asset")
	}
	digits := amount.BaseUnits()
	if len(digits) < 4 {
		digits = strings.Repeat("0", 4-len(digits)) + digits
	}
	return digits[:len(digits)-3] + "." + digits[len(digits)-3:] + " pebble", nil
}
func (runtime *memoryMiningRuntime) Inspect(_ context.Context, ref marketapi.JobRef) (marketapi.Job, error) {
	if ref != runtime.job.Ref {
		return marketapi.Job{}, marketapi.ErrUnknownJob
	}
	return runtime.job, nil
}
func (runtime *memoryMiningRuntime) Job(_ context.Context, id string) (marketapi.JobView, error) {
	if id != runtime.view.ID {
		return marketapi.JobView{}, marketapi.ErrUnknownJob
	}
	return runtime.view, nil
}
func (runtime *memoryMiningRuntime) Account(_ context.Context, token string) (marketapi.AccountView, error) {
	switch token {
	case "":
		return marketapi.AccountView{Address: "worker/iris"}, nil
	case runtime.job.Sponsor.Token:
		return marketapi.AccountView{Address: token, ClientCompletedTasks: 7}, nil
	default:
		return marketapi.AccountView{}, fmt.Errorf("unknown memory account")
	}
}
func (*memoryMiningRuntime) WithBudget(ctx context.Context, scope string, _ *big.Int) context.Context {
	return context.WithValue(ctx, memoryMiningBudget{}, scope)
}
func (runtime *memoryMiningRuntime) Claim(ctx context.Context, id string) (string, error) {
	if id != runtime.view.ID || ctx.Value(memoryMiningBudget{}) != id || runtime.phase != "" {
		return "", fmt.Errorf("invalid claim")
	}
	runtime.phase = marketapi.PhaseReserved
	return "memory/claim", nil
}
func (runtime *memoryMiningRuntime) Confirm(ctx context.Context, id, wallet string) (string, error) {
	if id != runtime.view.ID || wallet != "worker/iris" || ctx.Value(memoryMiningBudget{}) != runtime.view.Run || runtime.phase != marketapi.PhaseReserved {
		return "", fmt.Errorf("invalid confirmation")
	}
	runtime.phase = marketapi.PhaseExecuting
	return "memory/confirm", nil
}
func (runtime *memoryMiningRuntime) Assignment(_ context.Context, id, wallet string) (marketapi.AssignmentView, error) {
	if id != runtime.view.ID || wallet != "worker/iris" {
		return marketapi.AssignmentView{}, fmt.Errorf("unknown assignment")
	}
	return marketapi.AssignmentView{Phase: runtime.phase, Deadline: 1800000012}, nil
}
func (runtime *memoryMiningRuntime) CommitResult(ctx context.Context, result marketapi.PendingResult) (string, error) {
	if result.JobID != runtime.view.ID || ctx.Value(memoryMiningBudget{}) != result.JobID || runtime.phase != marketapi.PhaseExecuting {
		return "", fmt.Errorf("invalid commitment")
	}
	runtime.phase = marketapi.PhaseCommitted
	runtime.committed = result
	return "memory/commit", nil
}
func (runtime *memoryMiningRuntime) Reveal(ctx context.Context, result marketapi.PendingResult) (string, error) {
	if result != runtime.committed || ctx.Value(memoryMiningBudget{}) != result.JobID || runtime.phase != marketapi.PhaseCommitted {
		return "", fmt.Errorf("invalid opening")
	}
	runtime.phase = marketapi.PhaseRevealed
	return "memory/reveal", nil
}
func (runtime *memoryMiningRuntime) Accept(ctx context.Context, id string, digest [32]byte) (string, error) {
	if id != runtime.view.ID || ctx.Value(memoryMiningBudget{}) != id || digest != runtime.committed.Digest || runtime.phase != marketapi.PhaseRevealed {
		return "", fmt.Errorf("invalid acceptance")
	}
	runtime.view.Status, runtime.view.Result = jobStatusAccepted, digest
	return "memory/accept", nil
}
func (runtime *memoryMiningRuntime) ForgetOpened(_ context.Context, id string) error {
	if id != runtime.view.ID || runtime.view.Status != jobStatusAccepted {
		return fmt.Errorf("invalid journal cleanup")
	}
	runtime.journal = false
	return nil
}
func (runtime *memoryMiningRuntime) Signer() (marketapi.AccountRef, error) {
	return marketapi.AccountRef{Deployment: runtime.deployment, Token: "worker/iris"}, nil
}
func (runtime *memoryMiningRuntime) AvailableStake(_ context.Context, request marketapi.AssetAccount) (marketapi.Amount, error) {
	account, err := runtime.Signer()
	if err != nil {
		return marketapi.Amount{}, err
	}
	if request.Account != account || request.Asset != runtime.PaymentAsset() {
		return marketapi.Amount{}, fmt.Errorf("wrong stake qualification")
	}
	return runtime.stake, nil
}
func (runtime *memoryMiningRuntime) RequiredStake(_ context.Context, job marketapi.JobRef, rank int) (marketapi.Amount, error) {
	runtime.readRank = rank
	if job != runtime.job.Ref || rank != runtime.rank {
		return marketapi.Amount{}, fmt.Errorf("wrong job or commitment rank")
	}
	return runtime.required, nil
}
func (runtime *memoryMiningRuntime) Commitments(_ context.Context, id string) (int, error) {
	if id != runtime.view.ID {
		return 0, marketapi.ErrUnknownJob
	}
	return runtime.rank, nil
}
