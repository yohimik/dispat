package mining

import (
	"math/big"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/pkg/models"
)

func TestRankedPaymentConservation(t *testing.T) {
	for gross := int64(32); gross < 512; gross++ {
		for count := 1; count <= 3; count++ {
			fee, shares, err := SplitReward(big.NewInt(gross), count)
			require.NoError(t, err)
			require.Equal(t, gross*35/100, fee.Int64())
			total := new(big.Int).Set(fee)
			for i, share := range shares {
				require.Positive(t, share.Sign())
				if i > 0 {
					require.Positive(t, shares[i-1].Cmp(share))
				}
				total.Add(total, share)
			}
			require.Equal(t, gross, total.Int64())
		}
	}
}

func TestOfferFiltering(t *testing.T) {
	budget := &models.MinerEconomics{MinimumReward: "2 S", MinimumRewardPerHour: "4 S/h", MaximumGasPerAttempt: "0.5 S"}
	config := &models.MinerConfig{MaxTryDuration: "30m", Economics: budget}
	repo := models.MinerRepository{URL: "git@example.org:project/source.git", MaxTryDuration: "45m"}
	offer := Offer{Reward: "10 S", EstimatedGas: "0.5 S", TimeoutSeconds: 1800, Matches: 2, MaximumMiners: 2, MinerScore: 1, MinimumReputation: 1, ClientScore: 10}
	require.NoError(t, Eligible(config, repo, offer))
	disputing := offer
	disputing.ClientCompletedTasks, disputing.ClientDisputes = 10, 1
	require.NoError(t, Eligible(config, repo, disputing), "one dispute in ten paid tasks is within the limit")
	for _, tc := range []struct {
		reason string
		change func(*Offer)
	}{
		{"timeout", func(job *Offer) { job.TimeoutSeconds++ }},
		{"gas", func(job *Offer) { job.EstimatedGas = "0.51 S" }},
		{"miner reputation", func(job *Offer) { job.MinerScore = 0 }},
		{"client reputation", func(job *Offer) { job.ClientScore = 9 }},
		{"client reputation", func(job *Offer) { job.GroupReward = "100 S" }},
		{"client reputation", func(job *Offer) { job.GroupReward = "1000 S"; job.ClientScore = 59 }},
		{"group", func(job *Offer) { job.GroupReward = "1 S" }},
		{"unpaid", func(job *Offer) { job.Reward = "0 S" }},
		{"invalid", func(job *Offer) { job.MaximumMiners = 4 }},
		{"invalid", func(job *Offer) { job.MinimumReputation = 110 }},
		{"minimum reward", func(job *Offer) { job.MaximumMiners = 3 }},
		{"gas", func(job *Offer) { job.Reward = "0.1 S" }},
		{"32 wei", func(job *Offer) { job.Reward = "0.000000000000000001 S" }},
		{"disputes", func(job *Offer) { job.ClientCompletedTasks, job.ClientDisputes = 9, 1 }},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			job := offer
			tc.change(&job)
			require.ErrorContains(t, Eligible(config, repo, job), tc.reason)
		})
	}
	budget.MinimumRewardPerHour = "5 S/h"
	require.ErrorContains(t, Eligible(config, repo, offer), "hourly")
	budget.MinimumRewardPerHour = "1"
	require.ErrorContains(t, Eligible(config, repo, offer), "S/h")
	budget.MinimumRewardPerHour = ""
	repo.MinimumReward = "2.425000000000000001 S"
	require.ErrorContains(t, Eligible(config, repo, offer), "minimum reward")
	repo.MinimumReward = "2.425 S"
	require.NoError(t, Eligible(config, repo, offer))
	budget.StandardRewardFrom = "20 S"
	offer.ClientScore = 1
	require.NoError(t, Eligible(config, repo, offer))
	budget.HighRewardFrom = "1 S"
	require.ErrorContains(t, Eligible(config, repo, offer), "increasing")
}

func TestStarterAndPrivateAssignmentsRequireApproval(t *testing.T) {
	config := &models.MinerConfig{}
	offer := Offer{Reward: "0 S", TimeoutSeconds: 60, Matches: 1, MaximumMiners: 1, IsPrivate: true}
	repo := models.MinerRepository{}
	require.ErrorContains(t, Eligible(config, repo, offer), "explicitly configured")
	repo.URL = "git@example.org:project/source.git"
	require.ErrorContains(t, Eligible(config, repo, offer), "unpaid")
	approve := true
	repo.AllowUnpaid = &approve
	require.NoError(t, Eligible(config, repo, offer))
	// economics.allowUnpaid covers every entry that sets no value of its own; an entry's false opts it out.
	deny := false
	unpaid := &models.MinerConfig{Economics: &models.MinerEconomics{AllowUnpaid: true}}
	require.NoError(t, Eligible(unpaid, models.MinerRepository{URL: repo.URL}, offer))
	require.ErrorContains(t, Eligible(unpaid, models.MinerRepository{URL: repo.URL, AllowUnpaid: &deny}, offer), "unpaid")
	offer.IsPrivate = false
	require.NoError(t, Eligible(config, repo, offer))
	threshold := 1
	config.Economics = &models.MinerEconomics{MinimumProjectReputation: &threshold}
	require.ErrorContains(t, Eligible(config, repo, offer), "client reputation")
	offer.ClientScore = 1
	require.NoError(t, Eligible(config, repo, offer))
	threshold = 101
	require.ErrorContains(t, Eligible(config, repo, offer), "invalid")
}

func TestMalformedOfferAndLimits(t *testing.T) {
	offer := Offer{Reward: "1 S", TimeoutSeconds: 10, Matches: 1, MaximumMiners: 1, ClientScore: 1}
	repo := models.MinerRepository{}
	for _, policy := range []models.MinerEconomics{
		{StandardRewardFrom: "1"}, {MediumRewardFrom: "1"}, {HighRewardFrom: "1"}, {MinimumReward: "1"}, {MinimumRewardPerHour: "1/h"},
	} {
		require.Error(t, Eligible(&models.MinerConfig{Economics: &policy}, repo, offer))
	}
	require.Error(t, Eligible(&models.MinerConfig{MaxTryDuration: "1"}, repo, offer))
	require.Error(t, Eligible(&models.MinerConfig{}, models.MinerRepository{MaxTryDuration: "1"}, offer))
	offer.EstimatedGas = "1"
	require.Error(t, Eligible(&models.MinerConfig{}, repo, offer))
	offer.Reward = "1"
	require.Error(t, Eligible(&models.MinerConfig{}, repo, offer))
}

func TestPrivateZeroBudgetSonicRequiresClientHistory(t *testing.T) {
	minScore := 12
	config := &models.MinerConfig{Economics: &models.MinerEconomics{AllowUnpaid: true, MinimumProjectReputation: &minScore, MaximumGasPerAttempt: "0.1 S"}}
	job := Offer{IsPrivate: true, EstimatedGas: "0.1 S", Reward: "0 S", TimeoutSeconds: 30, Matches: 1, MaximumMiners: 1}
	repo := models.MinerRepository{URL: "git@example.org:project/source.git"}
	require.ErrorContains(t, Eligible(config, repo, job), "client reputation")
	job.ClientScore = minScore
	require.NoError(t, Eligible(config, repo, job))
}

func TestBondedJobOfANewProjectNeedsOnlyTheMinersOwnReputationFloor(t *testing.T) {
	config := &models.MinerConfig{}
	repo := models.MinerRepository{URL: "git@example.org:project/source.git"}
	pinned := Offer{Reward: "2 S", TimeoutSeconds: 60, Matches: 2, MaximumMiners: 2}
	require.ErrorContains(t, Eligible(config, repo, pinned), "client reputation 0 is below the required 1")
	none := 0
	config.Economics = &models.MinerEconomics{MinimumProjectReputation: &none}
	require.NoError(t, Eligible(config, repo, pinned), "an explicit floor of 0 serves the first paid job of a new project")
	pinned.Reward = "1000 S"
	require.NoError(t, Eligible(config, repo, pinned), "and replaces every reward tier")
	pinned.Reward = "2 S"
	config.Economics = nil
	named := repo
	named.ProjectKey = "c2lnbmluZy1rZXk"
	require.NoError(t, Eligible(config, named, pinned), "a project the miner names by its key skips the default tiers")
	floor := 3
	config.Economics = &models.MinerEconomics{MinimumProjectReputation: &floor}
	require.ErrorContains(t, Eligible(config, named, pinned), "client reputation 0 is below the required 3", "an explicit floor still applies")
	config.Economics = nil
	bonded := pinned
	bonded.IsBonded = true
	require.NoError(t, Eligible(config, repo, bonded), "a bonded job's escrow, stake and jury answer for a project with no history")
	config.Economics = &models.MinerEconomics{MinimumProjectReputation: &floor}
	require.ErrorContains(t, Eligible(config, repo, bonded), "client reputation 0 is below the required 3")
}

func TestAMinerOfARefusedBuildTakesNoBondedJob(t *testing.T) {
	previous := bondedModeOverride
	bondedModeOverride = bondedModeRefused
	t.Cleanup(func() { bondedModeOverride = previous })
	repo := models.MinerRepository{URL: "git@example.org:project/source.git"}
	bonded := Offer{Reward: "2 S", TimeoutSeconds: 60, Matches: 2, MaximumMiners: 2, IsBonded: true}
	require.EqualError(t, Eligible(&models.MinerConfig{}, repo, bonded), bondedModeRefusedError)
	pinned := Offer{Reward: "0 S", TimeoutSeconds: 60, Matches: 1, MaximumMiners: 1, IsPrivate: true}
	approve := true
	repo.AllowUnpaid = &approve
	require.NoError(t, Eligible(&models.MinerConfig{}, repo, pinned), "pinned work goes on")
}
