// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic_test

import (
	"testing"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
	"github.com/yohimik/dispat/services/dispat/internal/sonic"
	"github.com/yohimik/dispat/services/dispat/internal/sonic/sonictest"
)

func TestMarketplaceAssignmentReadsTypedDeploymentAndFunding(t *testing.T) {
	const fixtureChainID = 17612
	node := sonictest.NewOnChain(fixtureChainID)
	server, err := node.Serve()
	require.NoError(t, err)
	t.Cleanup(server.Close)
	t.Setenv("AX1_INSPECT_RPC", server.URL)
	key, err := crypto.GenerateKey()
	require.NoError(t, err)
	t.Setenv("AX1_INSPECT_SIGNER", hexutil.Encode(crypto.FromECDSA(key)))

	runtime, err := (sonic.MarketplaceFactory{}).Connect(t.Context(), marketplace.Connection{
		ChainID: fixtureChainID, Marketplace: sonictest.MarketAddress.Hex(), RPCEnv: "AX1_INSPECT_RPC",
		SignerEnv: "AX1_INSPECT_SIGNER", GasLimit: "1 S",
	}, zerolog.Nop())
	require.NoError(t, err)
	t.Cleanup(runtime.Close)

	network := marketplace.NetworkRef{Backend: "sonic", Token: "17612"}
	deployment := marketplace.DeploymentRef{Network: network, Token: sonictest.MarketAddress.Hex()}
	require.Equal(t, deployment, runtime.Deployment())
	asset := marketplace.AssetRef{Network: network, Token: "native"}
	require.Equal(t, asset, runtime.PaymentAsset())
	require.Equal(t, asset, runtime.GasAsset())
	gas, err := runtime.ConfiguredGasLimit()
	require.NoError(t, err)
	require.Equal(t, "1000000000000000000", gas.BaseUnits())
	fractional, err := runtime.ParseAmount(asset, "0.000000000000000001 S")
	require.NoError(t, err)
	rendered, err := runtime.FormatAmount(fractional)
	require.NoError(t, err)
	require.Equal(t, "0.000000000000000001 S", rendered)
	_, err = runtime.ParseAmount(asset, "1 LAB")
	require.ErrorContains(t, err, "nonnegative amount in S")
	_, err = runtime.Discovery()
	require.ErrorContains(t, err, "requires an explicit verified marketplace profile")
	sponsor := common.Address{4}
	gross := sonictest.Wei(4)
	id := common.Hash{0xab}
	node.AddJob(sonictest.JobOptions{
		ID: id, Client: sponsor, Reward: (*hexutil.Big)(gross), Status: sonictest.StatusOpen,
		TimeoutSecond: 95, ChallengeSeconds: 3700, StakeMultiple: 10,
	})
	ref := marketplace.JobRef{Deployment: deployment, Token: id.Hex()}
	job, err := runtime.Inspect(t.Context(), ref)
	require.NoError(t, err)
	require.Equal(t, ref, job.Ref)
	require.Equal(t, marketplace.AccountRef{Deployment: deployment, Token: sponsor.Hex()}, job.Sponsor)
	require.Equal(t, marketplace.JobOpen, job.Phase)
	require.Equal(t, marketplace.Bonded, job.Spec.Mode)
	require.Equal(t, gross.String(), job.Spec.Reward.BaseUnits())
	require.Equal(t, asset, job.Spec.Reward.Asset())
	require.True(t, job.FullyFunded)
	require.Equal(t, job.Spec.Reward, job.AmountFunded)
	require.Equal(t, 95*time.Second, job.Spec.ExecutionTimeout)
	require.Equal(t, 3700, job.Spec.Policy.ChallengeSeconds)
	require.Equal(t, 10, job.Spec.Policy.StakeMultiple)

	wrong := ref
	wrong.Deployment.Network.Token = "146"
	_, err = runtime.Inspect(t.Context(), wrong)
	require.ErrorContains(t, err, "another deployment")
	wrong = ref
	wrong.Token = "0xAB" + wrong.Token[4:]
	_, err = runtime.Inspect(t.Context(), wrong)
	require.ErrorContains(t, err, "not canonical")

	signer, err := runtime.Signer()
	require.NoError(t, err)
	require.Equal(t, deployment, signer.Deployment)
	wallet := crypto.PubkeyToAddress(key.PublicKey)
	require.Equal(t, wallet.Hex(), signer.Token)
	node.Deposit(wallet, sonictest.Wei(50))
	account := marketplace.AssetAccount{Account: signer, Asset: asset}
	free, err := runtime.AvailableStake(t.Context(), account)
	require.NoError(t, err)
	require.Equal(t, sonictest.Wei(50).String(), free.BaseUnits())
	lock, err := runtime.RequiredStake(t.Context(), ref, 0)
	require.NoError(t, err)
	require.Equal(t, asset, lock.Asset())
	require.NotEmpty(t, lock.BaseUnits())
	account.Asset.Token = "other-asset"
	_, err = runtime.AvailableStake(t.Context(), account)
	require.ErrorContains(t, err, "account or asset belongs to another deployment or network")

	unknown := ref
	unknown.Token = (common.Hash{9}).Hex()
	_, err = runtime.Inspect(t.Context(), unknown)
	require.ErrorIs(t, err, marketplace.ErrUnknownJob)
	require.ErrorIs(t, err, sonic.ErrUnknownJob)
}
