//go:build !tinygo

package mining

import (
	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
	marketapi "github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"math/big"
	"strings"
	"testing"
	"time"
)

func TestSignedOfferChecksEveryWorkCommitment(t *testing.T) {
	id := common.Hash{0xab}.Hex()
	work := Work{ID: "partition", Run: "run", Task: "task", Index: 0, Count: 1, Attempt: 1, ExpiresAt: 1000, Image: "image", Terms: Offer{TimeoutSeconds: 30, Matches: 2, MaximumMiners: 3, Reward: "1 S"}}
	spec, err := jobSpec(work)
	require.NoError(t, err)
	network := marketapi.NetworkRef{Backend: "sonic", Token: "146"}
	deployment := marketapi.DeploymentRef{Network: network, Token: "fixture-market"}
	asset := marketapi.AssetRef{Network: network, Token: "native"}
	ref := marketapi.JobRef{Deployment: deployment, Token: id}
	upperRef := marketapi.JobRef{Deployment: deployment, Token: "0x" + strings.ToUpper(id[2:])}
	unprefixedRef := marketapi.JobRef{Deployment: deployment, Token: id[2:]}
	gross, _ := marketapi.NewAmount(asset, spec.Reward.String())
	job := marketapi.Job{Ref: ref, Sponsor: marketapi.AccountRef{Deployment: deployment}, Phase: marketapi.JobOpen, FullyFunded: true, AmountFunded: gross,
		Spec: marketapi.JobSpec{Mode: marketapi.Pinned, Recipe: spec.Recipe, Reward: gross, ExpiresAt: time.Unix(1000, 0), ExecutionTimeout: 30 * time.Second, Matches: 2, MaximumWorkers: 3,
			Work: marketapi.WorkCommitment{Run: spec.Run, Task: spec.Task, Policy: spec.Policy, Attempt: 1}}}
	require.True(t, matchesJob(ref, spec, gross, job))
	require.False(t, matchesJob(upperRef, spec, gross, job), "the offer must name the job as the chain does")
	require.False(t, matchesJob(unprefixedRef, spec, gross, job), "with its 0x prefix")
	work.JobID = "0x1"
	again, err := jobSpec(work)
	require.NoError(t, err)
	require.Equal(t, spec, again)
	work.Image = "different"
	changed, err := jobSpec(work)
	require.NoError(t, err)
	require.False(t, matchesJob(ref, changed, gross, job))
	job.Spec.Reward, _ = marketapi.NewAmount(asset, big.NewInt(0).String())
	require.False(t, matchesJob(ref, spec, gross, job))
	bonded := work
	bonded.Terms = Offer{TimeoutSeconds: 30, Matches: 2, MaximumMiners: 2, Reward: "2 S", IsBonded: true, StakeMultiple: 9, ChallengeWindowSeconds: 3600, DisclosureWindowSeconds: 600}
	spec, err = jobSpec(bonded)
	require.NoError(t, err)
	require.True(t, spec.Bonded)
	require.Equal(t, uint8(9), spec.StakeMultiple)
	require.Equal(t, uint64(3600), spec.ChallengeWindow)
	require.Equal(t, uint64(600), spec.DisclosureWindow)
	gross, _ = marketapi.NewAmount(asset, spec.Reward.String())
	job = marketapi.Job{Ref: ref, Sponsor: marketapi.AccountRef{Deployment: deployment}, Phase: marketapi.JobOpen, FullyFunded: true, AmountFunded: gross,
		Spec: marketapi.JobSpec{Mode: marketapi.Bonded, Recipe: spec.Recipe, Reward: gross, ExpiresAt: time.Unix(1000, 0), ExecutionTimeout: 30 * time.Second, Matches: 2, MaximumWorkers: 2,
			Work:   marketapi.WorkCommitment{Run: spec.Run, Task: spec.Task, Policy: spec.Policy, Attempt: 1},
			Policy: marketapi.JobPolicy{StakeMultiple: 9, ChallengeSeconds: 3600}}}
	require.True(t, matchesJob(ref, spec, gross, job))
	job.Spec.Policy.ChallengeSeconds = 3601
	require.False(t, matchesJob(ref, spec, gross, job), "the challenge window is part of the job")
	for _, change := range []func(*Offer){
		func(o *Offer) { o.MaximumMiners = 3 }, func(o *Offer) { o.MinimumReputation = 1 }, func(o *Offer) { o.StakeMultiple = 2 },
		func(o *Offer) { o.ChallengeWindowSeconds = 60 }, func(o *Offer) { o.Reward = "1.99 S" }, func(o *Offer) { o.IsBonded = false },
		func(o *Offer) { o.DisclosureWindowSeconds = 599 },
	} {
		invalid := bonded
		change(&invalid.Terms)
		_, err = jobSpec(invalid)
		require.ErrorContains(t, err, invalidWorkError)
	}
	work.Terms.Reward = "1"
	_, err = jobSpec(work)
	require.Error(t, err)
	work.Index = 1
	_, err = jobSpec(work)
	require.Error(t, err)
}

func TestInvalidMarketplaceOptionsFailBeforeSigning(t *testing.T) {
	ctx := t.Context()
	log := zerolog.Nop()
	_, err := OpenChain(ctx, nil, log, sonic.MarketplaceFactory{})
	require.Error(t, err)
	_, err = MinerChain(ctx, nil, log, sonic.MarketplaceFactory{})
	require.Error(t, err)
	cfg := &models.MarketplaceConfig{Sonic: &models.SonicConfig{}, Rewards: &models.RewardConfig{MaximumCommission: "101%"}}
	_, err = OpenChain(ctx, cfg, log, sonic.MarketplaceFactory{})
	require.ErrorContains(t, err, "commission")
	cfg.Rewards.MaximumCommission = "35%"
	cfg.Rewards.MaximumPerRun = "1"
	_, err = OpenChain(ctx, cfg, log, sonic.MarketplaceFactory{})
	require.ErrorContains(t, err, "amount")
	cfg.Rewards.MaximumPerRun = "1 S"
	_, err = OpenChain(ctx, cfg, log, sonic.MarketplaceFactory{})
	require.ErrorContains(t, err, "gas limit")
	miner := &models.MinerConfig{SignerEnv: "EMPTY", Sonic: &models.SonicConfig{}, Economics: &models.MinerEconomics{MaximumGasPerAttempt: "1 S"}}
	_, err = MinerChain(ctx, miner, log, sonic.MarketplaceFactory{})
	require.ErrorContains(t, err, "address")
}

func TestCompletedJobFloor(t *testing.T) {
	require.NoError(t, checkCompleted(100, 100))
	require.Error(t, checkCompleted(99, 100))
	require.Error(t, checkCompleted(0, -1))
	require.NoError(t, verifyMinerHistory(t.Context(), nil, "", 0))
	require.Error(t, verifyMinerHistory(t.Context(), nil, "", 1))
}
