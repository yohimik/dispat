//go:build !tinygo

package cli

import (
	"bytes"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	public "github.com/yohimik/dispat/pkg/models"
	"github.com/yohimik/dispat/services/dispat/internal/config"
)

func TestSonicEstimateOffline(t *testing.T) {
	var output bytes.Buffer
	log := zerolog.New(&output)
	project := &public.MarketplaceConfig{Rewards: &public.RewardConfig{PerTask: "10 S"}, Verification: &public.Verification{RequiredMatches: 2}}
	cfg := &config.File{Execution: &public.ExecutionConfig{Decentralized: project}}
	args := []string{"marketplace", "estimate"}
	require.NoError(t, runSonic(t.Context(), args, cfg, log))
	require.Contains(t, output.String(), `"commission":"3.5 S"`)
	require.Contains(t, output.String(), `"rankedPayments":["3.575 S","2.925 S"]`)
	output.Reset()
	require.NoError(t, runSonic(t.Context(), append(args, "100 S", "3"), cfg, log))
	require.Contains(t, output.String(), `"rankedPayments":["26 S","22.75 S","16.25 S"]`)
	output.Reset()
	project.Verification = &public.Verification{Mode: "single"}
	require.NoError(t, runSonic(t.Context(), args, cfg, log))
	require.Contains(t, output.String(), `"rankedPayments":["6.5 S"]`)
	require.Contains(t, output.String(), `"trustMode":"pinned miners only"`)
	output.Reset()
	project.OpenMarket = true
	require.NoError(t, runSonic(t.Context(), args, cfg, log))
	require.Contains(t, output.String(), `"trustMode":"bonded open market"`)
	project.OpenMarket = false
	for _, values := range [][]string{{"bad"}, {"1 S", "invalid"}, {"1 S", "4"}, {"1 S", "2", "3"}} {
		require.Error(t, runSonic(t.Context(), append(args, values...), cfg, log))
	}
}

func TestSonicEstimateUsesTheOfferDefaultWithoutAProject(t *testing.T) {
	var output bytes.Buffer
	log := zerolog.New(&output)
	require.NoError(t, runSonic(t.Context(), []string{"marketplace", "estimate", "100 S"}, nil, log))
	require.Contains(t, output.String(), `"rankedPayments":["65 S"]`)
	output.Reset()
	project := &public.MarketplaceConfig{Rewards: &public.RewardConfig{PerTask: "10 S"}}
	cfg := &config.File{Execution: &public.ExecutionConfig{Decentralized: project}}
	require.NoError(t, runSonic(t.Context(), []string{"marketplace", "estimate"}, cfg, log))
	require.Contains(t, output.String(), `"rankedPayments":["6.5 S"]`)
	require.EqualError(t, runSonic(t.Context(), []string{"marketplace", "jobs"}, nil, log), invalidSonicArguments)
	require.EqualError(t, runSonic(t.Context(), []string{"marketplace"}, nil, log), invalidSonicArguments)
}

func TestSonicCommandRequiresLocalAuthority(t *testing.T) {
	cfg := &config.File{}
	for _, args := range [][]string{nil, {"miner", "withdraw"}, {"marketplace", "fund"}, {"unknown", "jobs"}} {
		require.Error(t, runSonic(t.Context(), args, cfg, zerolog.Nop()))
	}
	cfg.Miner = &public.MinerConfig{SignerEnv: "MINER_KEY", Sonic: &public.SonicConfig{ChainID: 146}, Economics: &public.MinerEconomics{MaximumGasPerAttempt: "1 S"}}
	opts, err := sonicOptions(cfg, nil, "miner")
	require.NoError(t, err)
	require.Equal(t, "MINER_KEY", opts.SignerEnv)
	require.Equal(t, uint64(146), opts.ChainID)
	project := &public.MarketplaceConfig{Rewards: &public.RewardConfig{MaximumGasPerRun: "bad"}, Sonic: &public.SonicConfig{SignerEnv: "PROJECT_KEY"}}
	_, err = sonicOptions(cfg, project, "marketplace")
	require.Error(t, err)
	project.Rewards.MaximumGasPerRun = "1 S"
	opts, err = sonicOptions(cfg, project, "marketplace")
	require.NoError(t, err)
	require.Equal(t, "PROJECT_KEY", opts.SignerEnv)
}

func TestSonicRejectsWrongActionBeforeDialing(t *testing.T) {
	for _, args := range [][]string{
		{"miner", "balance"}, {"miner", "estimate"}, {"miner", "refund", "job"}, {"miner", "fund", "job", "1 S"},
		{"marketplace", "withdraw", "a", "b"}, {"marketplace", "status"}, {"marketplace", "earnings"}, {"marketplace", "reputation"}, {"marketplace", "refund"}, {"marketplace", "fund", "job"},
	} {
		require.EqualError(t, runSonic(t.Context(), args, &config.File{}, zerolog.Nop()), invalidSonicArguments, args)
	}
	// A project-only configuration withdraws its refunded escrow credit through the marketplace command.
	require.EqualError(t, runSonic(t.Context(), []string{"marketplace", "withdraw"}, &config.File{}, zerolog.Nop()), missingSonicConfig)
}
