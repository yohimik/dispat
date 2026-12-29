// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package marketplace_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func fundedFixture(t *testing.T, asset marketplace.AssetRef, wallet string) fixtureFunds {
	t.Helper()
	zero := amount(t, asset, "0")
	return fixtureFunds{
		WalletBalance: amount(t, asset, wallet), FreeStake: zero, LockedStake: zero,
		JurorBond: zero, ReleasingBond: zero, EscrowCredit: zero, StakeCredit: zero,
	}
}

func checkFixtureFunds(t *testing.T, funds marketplace.Fundsx, request marketplace.FundsRequest, wallet, free, bond, escrow string) marketplace.FundsSnapshot {
	t.Helper()
	got, err := funds.ReadFunds(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, request.Account.Account.Deployment, got.Anchor.Deployment)
	require.NotEmpty(t, got.Anchor.Token)
	want := fundedFixture(t, request.Account.Asset, wallet)
	want.Anchor = got.Anchor
	want.FreeStake = amount(t, request.Account.Asset, free)
	want.JurorBond = amount(t, request.Account.Asset, bond)
	want.EscrowCredit = amount(t, request.Account.Asset, escrow)
	require.Equal(t, marketplace.FundsSnapshot(want), got)
	return got
}

func TestNonEVMFundsBondConsumesAvailableStake(t *testing.T) {
	memory := newMemoryMarketplace(fixtureDeployment())
	asset, owner := assetOnFixture(), account("sponsor/cart")
	key := marketplace.AssetAccount{Account: owner, Asset: asset}
	memory.funds[key] = fundedFixture(t, asset, "30")
	request := marketplace.FundsRequest{Account: key}
	deposit := marketplace.TransferRequest{Intent: intent("deposit eight"), Account: owner, Amount: amount(t, asset, "8")}
	evidence, err := memory.DepositStake(t.Context(), deposit)
	accepted(t, evidence, err)
	before := checkFixtureFunds(t, memory, request, "22", "8", "0", "0")
	bond := marketplace.TransferRequest{Intent: intent("bond nine"), Account: owner, Amount: amount(t, asset, "9")}
	evidence, err = memory.SetBond(t.Context(), bond)
	refused(t, evidence, err)
	require.Equal(t, errFreeStake.Error(), evidence.Refusal.Message)
	require.Equal(t, before, checkFixtureFunds(t, memory, request, "22", "8", "0", "0"))
	bond.Intent, bond.Amount = intent("bond eight"), amount(t, asset, "8")
	evidence, err = memory.SetBond(t.Context(), bond)
	accepted(t, evidence, err)
	checkFixtureFunds(t, memory, request, "22", "0", "8", "0")
	deposit.Intent, deposit.Amount = intent("deposit five more"), amount(t, asset, "5")
	evidence, err = memory.DepositStake(t.Context(), deposit)
	accepted(t, evidence, err)
	bond.Intent, bond.Amount = intent("bond thirteen with stake"), amount(t, asset, "13")
	evidence, err = memory.SetBond(t.Context(), bond)
	accepted(t, evidence, err)
	checkFixtureFunds(t, memory, request, "17", "0", "13", "0")
}

func TestNonEVMFundsPartialFundingAndRefundReplay(t *testing.T) {
	memory := newMemoryMarketplace(fixtureDeployment())
	asset, owner := assetOnFixture(), account("sponsor/cart")
	key := marketplace.AssetAccount{Account: owner, Asset: asset}
	memory.funds[key] = fundedFixture(t, asset, "30")
	request := marketplace.FundsRequest{Account: key}
	discoveryAnchor := memory.anchor
	job := openJob(t, memory, "refund partial funding", marketplace.Pinned)
	fund := marketplace.FundRequest{
		JobIntent: marketplace.JobIntent{Intent: intent("fund part"), Job: job}, Sponsor: owner, Amount: amount(t, asset, "2"),
	}
	evidence, err := memory.Fund(t.Context(), fund)
	accepted(t, evidence, err)
	part := checkFixtureFunds(t, memory, request, "28", "0", "0", "0")
	replayed, err := memory.Fund(t.Context(), fund)
	require.NoError(t, err)
	require.Equal(t, evidence, replayed)
	require.Equal(t, part, checkFixtureFunds(t, memory, request, "28", "0", "0", "0"))
	current, err := memory.Inspect(t.Context(), job)
	require.NoError(t, err)
	require.Equal(t, marketplace.JobFunding, current.Phase)
	require.Equal(t, amount(t, asset, "2"), current.AmountFunded)
	fund.Intent, fund.Amount = intent("fund rest"), amount(t, asset, "3")
	evidence, err = memory.Fund(t.Context(), fund)
	accepted(t, evidence, err)
	old := marketplace.FundsRequest{Account: key, Anchor: part.Anchor}
	_, err = memory.ReadFunds(t.Context(), old)
	require.ErrorIs(t, err, errHistory)
	currentFunds := checkFixtureFunds(t, memory, request, "25", "0", "0", "0")
	anchored := marketplace.FundsRequest{Account: key, Anchor: currentFunds.Anchor}
	require.Equal(t, currentFunds, checkFixtureFunds(t, memory, anchored, "25", "0", "0", "0"))
	anchored.Anchor.Deployment.Token += "/other"
	_, err = memory.ReadFunds(t.Context(), anchored)
	require.ErrorIs(t, err, errHistory)
	evidence, err = memory.Cancel(t.Context(), marketplace.JobIntent{Intent: intent("cancel before work"), Job: job})
	accepted(t, evidence, err)
	refund := marketplace.RefundRequest{
		JobIntent: marketplace.JobIntent{Intent: intent("refund funded pot"), Job: job}, Sponsor: owner, Asset: asset,
	}
	evidence, err = memory.Refund(t.Context(), refund)
	accepted(t, evidence, err)
	credited := checkFixtureFunds(t, memory, request, "25", "0", "0", "5")
	replayed, err = memory.Refund(t.Context(), refund)
	require.NoError(t, err)
	require.Equal(t, evidence, replayed)
	require.Equal(t, credited, checkFixtureFunds(t, memory, request, "25", "0", "0", "5"))
	ledger := memory.funds[key]
	ledger.StakeCredit = amount(t, asset, "9")
	memory.saveFunds(key, ledger)
	before, err := memory.ReadFunds(t.Context(), request)
	require.NoError(t, err)
	withdraw := marketplace.TransferRequest{Intent: intent("more than escrow"), Account: owner, Amount: amount(t, asset, "6")}
	evidence, err = memory.Withdraw(t.Context(), withdraw)
	refused(t, evidence, err)
	after, err := memory.ReadFunds(t.Context(), request)
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.Equal(t, amount(t, asset, "9"), after.StakeCredit)
	require.Equal(t, discoveryAnchor, memory.anchor)
}
