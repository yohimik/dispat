// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import (
	"context"
	"errors"
	"fmt"
	"math/big"
	"slices"

	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/yohimik/dispat/services/dispat/internal/chainprofile"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

const (
	verifiedLegacyProtocol = "legacy-native"
	verifiedLegacyFinality = "finalized"
)

// verifyMarketplaceProfile authenticates a declared native deployment without using the
// legacy signer's deployment-check cache. Explicit records must name direct creation.
func (client *runtimeClient) verifyMarketplaceProfile(ctx context.Context, entry chainprofile.Entry) error {
	if entry.Deployment.Ref != client.Deployment() || entry.Network.Ref != entry.Deployment.Ref.Network ||
		entry.Deployment.ProtocolVersion != verifiedLegacyProtocol || entry.Network.Finality != verifiedLegacyFinality {
		return errors.New("Sonic marketplace profile has an unsupported deployment or finality policy")
	}
	legacy := chainprofile.LegacySonic()
	if entry.Profile.GasAsset.ID != legacy.GasAsset.ID || entry.Profile.PaymentAsset.ID != legacy.PaymentAsset.ID ||
		!sameNativeEconomics(entry.Profile.Economics, legacy.Economics) {
		return errors.New("Sonic marketplace profile does not match the legacy native economic terms")
	}
	genesis, err := parseHash(entry.Network.Genesis)
	if err != nil || genesis.Hex() != entry.Network.Genesis {
		return errors.New("Sonic marketplace profile has an invalid or noncanonical genesis commitment")
	}
	first, err := client.rpc.HeaderByNumber(ctx, big.NewInt(0))
	if err != nil {
		return fmt.Errorf("Sonic marketplace profile genesis unavailable: %w", endpointCause(err))
	}
	if first == nil || first.Number == nil || first.Number.Sign() != 0 || first.Hash() != genesis {
		return errors.New("Sonic marketplace profile genesis differs from the endpoint")
	}
	checks, err := client.Client.VerifyDeployment(ctx)
	if err != nil {
		return err
	}
	for _, check := range checks {
		if !check.IsPassed {
			return fmt.Errorf("Sonic marketplace profile deployment check %s failed: %s", check.Name, check.Problem)
		}
	}
	if entry.Deployment.Escrow != client.escrow.Hex() || entry.Deployment.Reputation != client.reputation.Hex() ||
		entry.Deployment.Stake != client.stake.Hex() || entry.Deployment.Jury != client.jury.Hex() {
		return errors.New("Sonic marketplace profile names different deployment peers")
	}
	return client.checkProfileCreation(ctx, entry.Deployment.Creation)
}

func (client *runtimeClient) checkProfileCreation(ctx context.Context, token string) error {
	creation, err := parseHash(token)
	if err != nil || creation.Hex() != token {
		return errors.New("Sonic marketplace profile has an invalid or noncanonical creation transaction")
	}
	tx, pending, err := client.rpc.TransactionByHash(ctx, creation)
	if err != nil {
		return fmt.Errorf("Sonic marketplace profile creation transaction unavailable: %w", endpointCause(err))
	}
	if tx == nil || pending || tx.Hash() != creation || tx.To() != nil || !tx.Protected() || tx.ChainId().Cmp(client.chainID) != 0 {
		return errors.New("Sonic marketplace profile requires a mined direct creation transaction")
	}
	receipt, err := client.rpc.TransactionReceipt(ctx, creation)
	if err != nil {
		return fmt.Errorf("Sonic marketplace profile creation receipt unavailable: %w", endpointCause(err))
	}
	if !isMinedReceipt(creation, receipt) || receipt.BlockNumber.Sign() <= 0 ||
		receipt.Status != types.ReceiptStatusSuccessful || len(receipt.PostState) != 0 || receipt.ContractAddress != client.market {
		return errors.New("Sonic marketplace profile creation receipt does not identify this deployment")
	}
	block, err := client.rpc.BlockByHash(ctx, receipt.BlockHash)
	if err != nil {
		return fmt.Errorf("Sonic marketplace profile creation block body unavailable: %w", endpointCause(err))
	}
	if block == nil || block.Hash() != receipt.BlockHash || block.Number().Cmp(receipt.BlockNumber) != 0 ||
		receipt.TransactionIndex >= uint(len(block.Transactions())) || block.Transactions()[receipt.TransactionIndex].Hash() != creation {
		return errors.New("Sonic marketplace profile creation transaction is absent at its receipt position")
	}
	finalized, err := client.rpc.HeaderByNumber(ctx, big.NewInt(int64(rpc.FinalizedBlockNumber)))
	if err != nil {
		return fmt.Errorf("Sonic marketplace profile finalized head unavailable: %w", endpointCause(err))
	}
	if finalized == nil || finalized.Number == nil || finalized.Number.Cmp(receipt.BlockNumber) < 0 {
		return errors.New("Sonic marketplace profile creation has not reached finality")
	}
	canonical, err := client.rpc.HeaderByNumber(ctx, receipt.BlockNumber)
	if err != nil {
		return fmt.Errorf("Sonic marketplace profile creation block unavailable: %w", endpointCause(err))
	}
	if canonical == nil || canonical.Number == nil || canonical.Number.Cmp(receipt.BlockNumber) != 0 || canonical.Hash() != receipt.BlockHash {
		return errors.New("Sonic marketplace profile creation receipt is no longer canonical")
	}
	return nil
}

func sameNativeEconomics(first, second chainprofile.Economics) bool {
	if first.CommissionBPS != second.CommissionBPS || first.JurorFeeBPS != second.JurorFeeBPS || first.MinimumGross != second.MinimumGross ||
		first.MinimumNet != second.MinimumNet || first.MinimumBondedGross != second.MinimumBondedGross || first.MinimumJurorBond != second.MinimumJurorBond ||
		first.MinimumFee != second.MinimumFee || first.MaxBits != second.MaxBits {
		return false
	}
	for rank, shares := range first.RankBPS {
		if !slices.Equal(shares, second.RankBPS[rank]) {
			return false
		}
	}
	return true
}

func sonicAssetDisplay(network marketplace.NetworkRef, asset chainprofile.Asset, bits uint16) marketplace.AssetDisplay {
	return marketplace.AssetDisplay{
		Asset:  marketplace.AssetRef{Network: network, Token: asset.ID},
		Symbol: asset.Symbol, Decimals: asset.Decimals, MaximumBits: bits,
	}
}

func (client *runtimeClient) profileAsset() marketplace.AssetRef {
	return client.paymentDisplay().Asset
}

func (client *runtimeClient) paymentDisplay() marketplace.AssetDisplay {
	return sonicAssetDisplay(client.Deployment().Network, client.profile.PaymentAsset, client.profile.Economics.MaxBits)
}

func (client *runtimeClient) gasDisplay() marketplace.AssetDisplay {
	return sonicAssetDisplay(client.Deployment().Network, client.profile.GasAsset, client.profile.Economics.MaxBits)
}

func (client *runtimeClient) GasAsset() marketplace.AssetRef {
	return client.gasDisplay().Asset
}

func (client *runtimeClient) assetDisplay(asset marketplace.AssetRef) (marketplace.AssetDisplay, error) {
	gas := client.gasDisplay()
	if asset == gas.Asset {
		return gas, nil
	}
	payment := client.paymentDisplay()
	if asset == payment.Asset {
		return payment, nil
	}
	return marketplace.AssetDisplay{}, errors.New("Sonic amount names an asset outside the selected deployment")
}

func (client *runtimeClient) ParseAmount(asset marketplace.AssetRef, raw string) (marketplace.Amount, error) {
	display, err := client.assetDisplay(asset)
	if err != nil {
		return marketplace.Amount{}, err
	}
	return display.Parse(raw)
}

func (client *runtimeClient) FormatAmount(amount marketplace.Amount) (string, error) {
	display, err := client.assetDisplay(amount.Asset())
	if err != nil {
		return "", err
	}
	return display.Format(amount)
}

func (client *runtimeClient) ConfiguredGasLimit() (marketplace.Amount, error) {
	return marketplace.NewAmount(client.GasAsset(), client.cfg.MaximumGasWei.String())
}

func (client *runtimeClient) Discovery() (marketplace.Discoveryx, error) {
	if client.discovery == nil {
		return nil, errors.New("Sonic discovery requires an explicit verified marketplace profile")
	}
	return client.discovery, nil
}
