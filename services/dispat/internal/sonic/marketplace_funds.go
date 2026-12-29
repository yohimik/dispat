//go:build !tinygo

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package sonic

import (
	"context"
	"errors"
	"fmt"
	"math/big"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/rpc"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

const (
	fundsBalanceMethod = "eth_getBalance"
	fundsProfileError  = "Sonic funds require an explicit verified marketplace profile"
	fundsScopeError    = "Sonic funds account or asset belongs to another deployment or network"
	fundsWalletError   = "Sonic funds account reference is not canonical"
	fundsBalanceError  = "Sonic canonical wallet balance is unavailable"
	fundsValueError    = "Sonic canonical funds read returned an invalid amount"
)

// ReadFunds takes one canonical snapshot of a native wallet and the two vaults.
// The verified profile supplies the deployment and its immutable vault addresses.
func (client *runtimeClient) ReadFunds(ctx context.Context, request marketplace.FundsRequest) (marketplace.FundsSnapshot, error) {
	discovery, ok := client.discovery.(*marketplaceDiscovery)
	if !ok || discovery == nil {
		return marketplace.FundsSnapshot{}, errors.New(fundsProfileError)
	}

	account := request.Account
	if account.Account.Deployment != discovery.deployment || account.Asset != discovery.asset {
		return marketplace.FundsSnapshot{}, errors.New(fundsScopeError)
	}
	wallet, err := parseAddress(account.Account.Token)
	if err != nil {
		return marketplace.FundsSnapshot{}, err
	}
	if wallet.Hex() != account.Account.Token {
		return marketplace.FundsSnapshot{}, errors.New(fundsWalletError)
	}

	ctx, cancel := context.WithTimeout(ctx, rpcTimeout)
	defer cancel()

	header, err := discovery.resolveAnchor(ctx, request.Anchor)
	if err != nil {
		return marketplace.FundsSnapshot{}, err
	}
	hash := header.Hash()
	balance, err := discovery.walletBalanceAt(ctx, hash, wallet, account.Asset)
	if err != nil {
		return marketplace.FundsSnapshot{}, err
	}

	result := marketplace.FundsSnapshot{Anchor: discovery.anchorRef(header), WalletBalance: balance}
	vault, escrow := client.vault, client.rewards
	reads := []struct {
		address common.Address
		input   []byte
		field   *marketplace.Amount
	}{
		{client.stake, vault.PackFree(wallet), &result.FreeStake},
		{client.stake, vault.PackLocked(wallet), &result.LockedStake},
		{client.stake, vault.PackJurorBond(wallet), &result.JurorBond},
		{client.stake, vault.PackReleasingBond(wallet), &result.ReleasingBond},
		{discovery.escrow, escrow.PackCredits(wallet), &result.EscrowCredit},
		{client.stake, vault.PackCredits(wallet), &result.StakeCredit},
	}
	for _, read := range reads {
		output, err := discovery.callAt(ctx, hash, read.address, read.input)
		if err != nil {
			return marketplace.FundsSnapshot{}, err
		}
		if len(output) != discoveryWordBytes {
			return marketplace.FundsSnapshot{}, errors.New(fundsValueError)
		}
		amount, err := marketplace.NewAmount(account.Asset, new(big.Int).SetBytes(output).String())
		if err != nil {
			return marketplace.FundsSnapshot{}, err
		}
		*read.field = amount
	}

	if err := discovery.verifyCanonical(ctx, header); err != nil {
		return marketplace.FundsSnapshot{}, err
	}
	return result, nil
}

func (discovery *marketplaceDiscovery) walletBalanceAt(ctx context.Context, hash common.Hash, wallet common.Address, asset marketplace.AssetRef) (marketplace.Amount, error) {
	var balance *hexutil.Big
	block := rpc.BlockNumberOrHashWithHash(hash, true)
	if err := discovery.call(ctx, &balance, fundsBalanceMethod, wallet, block); err != nil {
		return marketplace.Amount{}, fmt.Errorf(causeFormat, fundsBalanceError, endpointCause(err))
	}
	if balance == nil {
		return marketplace.Amount{}, errors.New(fundsValueError)
	}
	return marketplace.NewAmount(asset, balance.ToInt().String())
}
