// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

//go:build !tinygo

package sonic

import (
	"context"
	"math/big"
)

// classifyRuntimeEffect adds the neutral classification without discarding the
// Sonic error or any transaction identifier required to reconcile the write.
func classifyRuntimeEffect(transaction string, err error) (string, error) {
	return transaction, classifyRuntimeError(err)
}

func (client *runtimeClient) DepositStake(ctx context.Context, amount *big.Int) (string, error) {
	return classifyRuntimeEffect(client.Client.DepositStake(ctx, amount))
}

func (client *runtimeClient) RequestStakeWithdrawal(ctx context.Context, amount *big.Int) (string, error) {
	return classifyRuntimeEffect(client.Client.RequestStakeWithdrawal(ctx, amount))
}

func (client *runtimeClient) WithdrawStake(ctx context.Context, recipient string) (string, error) {
	return classifyRuntimeEffect(client.Client.WithdrawStake(ctx, recipient))
}

func (client *runtimeClient) SetJurorBond(ctx context.Context, amount *big.Int) (string, error) {
	return classifyRuntimeEffect(client.Client.SetJurorBond(ctx, amount))
}

func (client *runtimeClient) ReleaseJurorBond(ctx context.Context) (string, error) {
	return classifyRuntimeEffect(client.Client.ReleaseJurorBond(ctx))
}

func (client *runtimeClient) Refund(ctx context.Context, id string) (string, error) {
	return classifyRuntimeEffect(client.Client.Refund(ctx, id))
}
