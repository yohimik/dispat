//go:build !tinygo && !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package ax1proof

import (
	"context"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/rs/zerolog"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/chainprofile"
	"github.com/yohimik/dispat/services/dispat/internal/config"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
)

type fixtureAmounts struct {
	gas, pinned, bonded, belowBonded, bond, belowBond, stake string
	subUnit, wrongAsset, pinnedMiner1, pinnedMiner2          string
}

type fixtureActor struct {
	client marketplace.Runtimex
	wallet common.Address
}

func TestTwoAnvilNetworksThroughOneProfiledRuntime(t *testing.T) {
	anvil, anvilSet := os.LookupEnv("AX1_PROOF_ANVIL")
	artifacts, artifactsSet := os.LookupEnv("AX1_PROOF_ARTIFACTS")
	if !anvilSet && !artifactsSet {
		t.Skip("set AX1_PROOF_ANVIL and AX1_PROOF_ARTIFACTS to run the local chain proof")
	}
	require.NotEmpty(t, anvil, "AX1_PROOF_ANVIL must name the Anvil executable")
	require.NotEmpty(t, artifacts, "AX1_PROOF_ARTIFACTS must name the contract artifacts directory")

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(t.TempDir(), "xdg"))
	rapid := startNode(t, ctx, fixtureConfig{
		label: "rapid", id: 31610, startTime: 1700000000, blockTime: time.Second,
		asset: chainprofile.Asset{ID: "native", Symbol: "S", Decimals: 18},
	})
	steady := startNode(t, ctx, fixtureConfig{
		label: "steady", id: 31611, startTime: 1700000500, blockTime: 2 * time.Second,
		asset: chainprofile.Asset{ID: "native", Symbol: "AX6", Decimals: 6},
	})
	require.NotEqual(t, rapid.network.Genesis, steady.network.Genesis)
	book, err := chainprofile.NewAddressBook(
		[]chainprofile.Network{rapid.network, steady.network},
		[]chainprofile.Deployment{rapid.deployment, steady.deployment},
	)
	require.NoError(t, err)
	factory := sonic.MarketplaceFactory{Profiles: book}

	amounts := [2]fixtureAmounts{{
		gas: "20 S", pinned: "1.000000000000123456 S", bonded: "2 S",
		belowBonded: "1.999999999999999999 S", bond: "1.1 S", belowBond: "1.099999999999999999 S", stake: "100 S",
		subUnit: "0.0000000000000000001 S", wrongAsset: "1 AX6",
		pinnedMiner1: "0.357500000000044136 S", pinnedMiner2: "0.292500000000036111 S",
	}, {
		gas: "20000000000000 AX6", pinned: "1000000000000.123456 AX6", bonded: "2000000000000 AX6",
		belowBonded: "1999999999999.999999 AX6", bond: "1100000000000 AX6", belowBond: "1099999999999.999999 AX6",
		stake: "100000000000000 AX6", subUnit: "0.0000001 AX6", wrongAsset: "1 S",
		pinnedMiner1: "357500000000.044136 AX6", pinnedMiner2: "292500000000.036111 AX6",
	}}
	clients, connections := participants(t, ctx, factory, rapid, steady, amounts[0].gas, amounts[1].gas)
	nodes := [2]*fixtureNode{rapid, steady}
	refuseWrongProfiles(t, ctx, nodes, clients, connections[0], connections[1], factory)
	var refs [2][2]marketplace.JobRef
	for i, n := range []*fixtureNode{rapid, steady} {
		t.Run(n.config.label, func(t *testing.T) {
			a, sponsor := amounts[i], clients[i]
			gas, err := sponsor.ConfiguredGasLimit()
			require.NoError(t, err)
			require.Equal(t, "20000000000000000000", gas.BaseUnits())
			formatted, err := sponsor.FormatAmount(gas)
			require.NoError(t, err)
			require.Equal(t, a.gas, formatted)
			before := signerNonces(t, ctx, nodes, clients)
			_, err = sponsor.ParseAmount(sponsor.PaymentAsset(), a.subUnit)
			require.Error(t, err, "fractional base units must be refused")
			require.Equal(t, before, signerNonces(t, ctx, nodes, clients))
			_, err = sponsor.ParseAmount(sponsor.PaymentAsset(), a.wrongAsset)
			require.Error(t, err, "the other network's unit is not interchangeable")
			require.Equal(t, before, signerNonces(t, ctx, nodes, clients))

			miners := [2]fixtureActor{n.actor(factory, a.gas), n.actor(factory, a.gas)}
			refs[i][0] = runJob(t, ctx, n, sponsor, miners, a, false)
			refuseLegacyFloorsAndSeatPool(t, ctx, n, factory, sponsor, a)
			for _, m := range miners {
				_, err := m.client.DepositStake(ctx, parseUnits(t, m.client, a.stake))
				require.NoError(t, err)
			}
			refs[i][1] = runJob(t, ctx, n, sponsor, miners, a, true)
		})
	}

	before := signerNonces(t, ctx, nodes, clients)
	for i, client := range clients {
		for _, foreign := range refs[1-i] {
			_, err := client.Inspect(ctx, foreign)
			require.ErrorContains(t, err, "another deployment")
			require.Equal(t, before, signerNonces(t, ctx, nodes, clients))
			_, err = client.Inspect(ctx, marketplace.JobRef{Deployment: client.Deployment(), Token: foreign.Token})
			require.ErrorIs(t, err, marketplace.ErrUnknownJob)
			require.Equal(t, before, signerNonces(t, ctx, nodes, clients))
		}
		amount, err := clients[1-i].ParseAmount(clients[1-i].PaymentAsset(), amounts[1-i].bonded)
		require.NoError(t, err)
		_, err = client.FormatAmount(amount)
		require.Error(t, err, "cross-network native amounts must not be relabeled")
		require.Equal(t, before, signerNonces(t, ctx, nodes, clients))
	}
	t.Log("both sponsors' pending nonces on both chains stayed fixed through every input, profile and cross-network refusal")
}

func participants(t *testing.T, ctx context.Context, factory marketplace.Factoryx, rapid, steady *fixtureNode, gasRapid, gasSteady string) ([2]marketplace.Runtimex, [2]marketplace.Connection) {
	t.Helper()
	rSign, _, _ := rapid.signer()
	sSign, _, _ := steady.signer()
	dir := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(dir, "packages"), 0700))
	path := filepath.Join(dir, "dispat.yaml")
	yaml := fmt.Sprintf(`spaces:
  libs:
    path: packages
execution:
  decentralized:
    chain:
      backend: sonic
      network: rapid
      networks:
        rapid:
          chainId: %d
          marketplace: "%s"
          rpcEnv: %s
          signerEnv: %s
        steady:
          chainId: %d
          marketplace: "%s"
          rpcEnv: %s
          signerEnv: %s
`, rapid.config.id, rapid.market, rapid.rpcEnv, rSign, steady.config.id, steady.market, steady.rpcEnv, sSign)
	require.NoError(t, os.WriteFile(path, []byte(yaml), 0600))
	var clients [2]marketplace.Runtimex
	var connections [2]marketplace.Connection
	for i, gas := range []string{gasRapid, gasSteady} {
		flags := pflag.NewFlagSet("fixture", pflag.ContinueOnError)
		flags.String(config.NetworkFlag, "", "")
		if i == 1 {
			require.NoError(t, flags.Set(config.NetworkFlag, "steady"))
		}
		cfg, err := config.Load(path, flags)
		require.NoError(t, err)
		settings := cfg.Execution.Decentralized.Sonic
		selection, ok := config.FindSonicNetwork(cfg, config.ProjectSonicBlock)
		require.True(t, ok)
		require.Equal(t, i == 1, selection.IsOverridden)
		connections[i] = marketplace.Connection{
			ChainID: settings.ChainID, Marketplace: settings.Marketplace, RPCEnv: settings.RPCEnv, SignerEnv: settings.SignerEnv, GasLimit: gas,
		}
		client, err := factory.Connect(ctx, connections[i], zerolog.Nop())
		require.NoError(t, err)
		t.Cleanup(client.Close)
		clients[i] = client
		t.Logf("%s selected auth profile chain=%d marketplace=%s override=%t", selection.Name, settings.ChainID, settings.Marketplace, selection.IsOverridden)
	}
	return clients, connections
}

func signerNonces(t *testing.T, ctx context.Context, nodes [2]*fixtureNode, clients [2]marketplace.Runtimex) [2][2]uint64 {
	t.Helper()
	var nonces [2][2]uint64
	for i, client := range clients {
		signer, err := client.Signer()
		require.NoError(t, err)
		for j, node := range nodes {
			nonce, err := node.rpc.PendingNonceAt(ctx, common.HexToAddress(signer.Token))
			require.NoError(t, err)
			nonces[i][j] = nonce
		}
	}
	return nonces
}

func refuseWrongProfiles(t *testing.T, ctx context.Context, nodes [2]*fixtureNode, clients [2]marketplace.Runtimex, r, s marketplace.Connection, factory sonic.MarketplaceFactory) {
	t.Helper()
	rapid, steady := nodes[0], nodes[1]
	before := signerNonces(t, ctx, nodes, clients)
	wrongGenesis := rapid.network
	wrongGenesis.Genesis = steady.network.Genesis
	book, err := chainprofile.NewAddressBook([]chainprofile.Network{wrongGenesis}, []chainprofile.Deployment{rapid.deployment})
	require.NoError(t, err)
	_, err = (sonic.MarketplaceFactory{Profiles: book}).Connect(ctx, r, zerolog.Nop())
	require.ErrorContains(t, err, "genesis differs")
	require.Equal(t, before, signerNonces(t, ctx, nodes, clients))

	wrongCreation := rapid.deployment
	wrongCreation.Creation = steady.deployment.Creation
	book, err = chainprofile.NewAddressBook([]chainprofile.Network{rapid.network}, []chainprofile.Deployment{wrongCreation})
	require.NoError(t, err)
	_, err = (sonic.MarketplaceFactory{Profiles: book}).Connect(ctx, r, zerolog.Nop())
	require.ErrorContains(t, err, "creation transaction unavailable")
	require.Equal(t, before, signerNonces(t, ctx, nodes, clients))

	wrongChain := r
	wrongChain.RPCEnv = s.RPCEnv
	_, err = factory.Connect(ctx, wrongChain, zerolog.Nop())
	require.ErrorContains(t, err, "configured chain ID differs")
	require.Equal(t, before, signerNonces(t, ctx, nodes, clients))

	wrongGas := s
	wrongGas.GasLimit = r.GasLimit
	_, err = factory.Connect(ctx, wrongGas, zerolog.Nop())
	require.Error(t, err)
	require.Equal(t, before, signerNonces(t, ctx, nodes, clients))
	wrongGas.GasLimit = "0.0000001 AX6"
	_, err = factory.Connect(ctx, wrongGas, zerolog.Nop())
	require.Error(t, err)
	require.Equal(t, before, signerNonces(t, ctx, nodes, clients))
	t.Log("wrong genesis, wrong creation, wrong chain ID, wrong gas symbol and sub-base-unit gas all refused")
}

func (n *fixtureNode) actor(factory marketplace.Factoryx, gas string) fixtureActor {
	n.t.Helper()
	env, _, wallet := n.signer()
	client, err := factory.Connect(n.ctx, marketplace.Connection{
		ChainID: n.config.id, Marketplace: n.market.Hex(), RPCEnv: n.rpcEnv, SignerEnv: env, GasLimit: gas,
	}, zerolog.Nop())
	require.NoError(n.t, err)
	n.t.Cleanup(client.Close)
	return fixtureActor{client: client, wallet: wallet}
}

func parseUnits(t *testing.T, client marketplace.Runtimex, text string) *big.Int {
	t.Helper()
	amount, err := client.ParseAmount(client.PaymentAsset(), text)
	require.NoError(t, err)
	units, ok := new(big.Int).SetString(amount.BaseUnits(), 10)
	require.True(t, ok)
	return units
}

func fixtureJob(n *fixtureNode, reward *big.Int, run byte, bonded bool) marketplace.JobCommitment {
	spec := marketplace.JobCommitment{
		Run: [32]byte{run}, Task: [32]byte{2}, Recipe: [32]byte{3}, Policy: [32]byte{4},
		Attempt: 1, Timeout: 300, ExpiresAt: n.now() + 4*3600, Matches: 2, MaximumMiners: 2,
		Reward: reward, Bonded: bonded,
	}
	if bonded {
		spec.StakeMultiple, spec.ChallengeWindow, spec.DisclosureWindow = 3, 3600, 600
	}
	return spec
}
