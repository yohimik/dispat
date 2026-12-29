//go:build !tinygo && !windows

// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (c) 2026 yohimik

package ax1proof

import (
	"context"
	"math/big"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/common/hexutil"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/stretchr/testify/require"
	"github.com/yohimik/dispat/services/dispat/internal/marketplace"
)

func refuseLegacyFloorsAndSeatPool(t *testing.T, ctx context.Context, n *fixtureNode, factory marketplace.Factoryx, sponsor marketplace.Runtimex, a fixtureAmounts) {
	t.Helper()
	juror := n.actor(factory, a.gas)
	_, err := juror.client.DepositStake(ctx, parseUnits(t, juror.client, a.stake))
	require.NoError(t, err)
	below := parseUnits(t, juror.client, a.belowBond)
	require.Equal(t, "1099999999999999999", below.String())
	assertContractRefusal(t, ctx, n, juror.client, "InvalidAmount()", func() error {
		_, err := juror.client.SetJurorBond(ctx, below)
		return err
	})
	floor := parseUnits(t, juror.client, a.bond)
	_, err = juror.client.SetJurorBond(ctx, floor)
	require.NoError(t, err)
	stake, err := juror.client.StakeStatus(ctx, "")
	require.NoError(t, err)
	require.Equal(t, "1100000000000000000", stake.MinimumJurorWei.String())
	require.Equal(t, floor.String(), stake.JurorBondWei.String())
	_, err = juror.client.SetJurorBond(ctx, parseUnits(t, juror.client, a.stake))
	require.NoError(t, err, "the pool can reserve all 16 seats for one minimum bonded job")
	n.call("anvil_mine", "0x1")
	belowGross := parseUnits(t, sponsor, a.belowBonded)
	require.Equal(t, "1999999999999999999", belowGross.String())
	assertContractRefusal(t, ctx, n, sponsor, "InvalidJob()", func() error {
		_, _, err := sponsor.OpenJob(ctx, fixtureJob(n, belowGross, 3, true))
		return err
	})
	t.Logf("%s kept bonded gross floor=%s and juror bond floor=%s", n.config.label, "2000000000000000000", floor)
}

func runJob(t *testing.T, ctx context.Context, n *fixtureNode, sponsor marketplace.Runtimex, miners [2]fixtureActor, a fixtureAmounts, bonded bool) marketplace.JobRef {
	t.Helper()
	run, label, mode := byte(1), "pinned", marketplace.Pinned
	input, wantGross := a.pinned, "1000000000000123456"
	wantPayments := []string{"357500000000044136", "292500000000036111", "350000000000043209"}
	if bonded {
		run, label, mode = 2, "bonded", marketplace.Bonded
		input, wantGross = a.bonded, "2000000000000000000"
		wantPayments = []string{"715000000000000000", "585000000000000000", "700000000000000000"}
	}

	payment := parseUnits(t, sponsor, input)
	require.Equal(t, wantGross, payment.String())
	recipients := [3]string{miners[0].wallet.Hex(), miners[1].wallet.Hex(), n.treasury.Hex()}
	var openingCredits [3]*big.Int
	for i, recipient := range recipients {
		account, err := sponsor.Account(ctx, recipient)
		require.NoError(t, err)
		openingCredits[i] = account.CreditWei
	}
	id, tx, err := sponsor.OpenJob(ctx, fixtureJob(n, payment, run, bonded))
	require.NoError(t, err)
	require.NotEmpty(t, tx)
	ref := marketplace.JobRef{Deployment: sponsor.Deployment(), Token: id}
	job, err := sponsor.Inspect(ctx, ref)
	require.NoError(t, err)
	require.Equal(t, marketplace.JobOpen, job.Phase)
	require.Equal(t, mode, job.Spec.Mode)
	require.True(t, job.FullyFunded)
	require.Equal(t, wantGross, job.AmountFunded.BaseUnits())
	require.Equal(t, sponsor.PaymentAsset(), job.Spec.Reward.Asset())
	formatted, err := sponsor.FormatAmount(job.Spec.Reward)
	require.NoError(t, err)
	require.Equal(t, input, formatted)

	digest := [32]byte{41}
	var results [2]marketplace.PendingResult
	for i, miner := range miners {
		if bonded {
			account, err := miner.client.Signer()
			require.NoError(t, err)
			available, err := miner.client.AvailableStake(ctx, marketplace.AssetAccount{Account: account, Asset: miner.client.PaymentAsset()})
			require.NoError(t, err)
			required, err := miner.client.RequiredStake(ctx, ref, i)
			require.NoError(t, err)
			enough, err := available.Compare(required)
			require.NoError(t, err)
			require.Positive(t, enough)
		}
		_, err := miner.client.Claim(ctx, id)
		require.NoError(t, err)
		_, err = sponsor.Confirm(ctx, id, miner.wallet.Hex())
		require.NoError(t, err)
		assignment, err := miner.client.Assignment(ctx, id, miner.wallet.Hex())
		require.NoError(t, err)
		require.Equal(t, marketplace.PhaseExecuting, assignment.Phase)
		results[i] = marketplace.PendingResult{JobID: id, Digest: digest, Salt: [32]byte{byte(i + 1)}}
		_, err = miner.client.CommitResult(ctx, results[i])
		require.NoError(t, err)
	}
	_, err = sponsor.Seal(ctx, id)
	require.NoError(t, err)
	for i, miner := range miners {
		_, err := miner.client.Reveal(ctx, results[i])
		require.NoError(t, err)
	}
	_, err = sponsor.Accept(ctx, id, digest)
	require.NoError(t, err)
	if bonded {
		job, err := sponsor.Inspect(ctx, ref)
		require.NoError(t, err)
		require.Equal(t, marketplace.JobChallengeable, job.Phase)
		assertContractRefusal(t, ctx, n, sponsor, "NotReady()", func() error {
			_, err := sponsor.Finalize(ctx, id)
			return err
		})
		n.call("evm_increaseTime", 3601)
		n.call("evm_mine")
		_, err = sponsor.Finalize(ctx, id)
		require.NoError(t, err)
	}
	settled, err := sponsor.Inspect(ctx, ref)
	require.NoError(t, err)
	require.Equal(t, marketplace.JobSettled, settled.Phase)
	var settlementUnits, displayUnits [3]string
	for i, recipient := range recipients {
		account, err := sponsor.Account(ctx, recipient)
		require.NoError(t, err)
		delta := new(big.Int).Sub(account.CreditWei, openingCredits[i])
		require.Equal(t, wantPayments[i], delta.String())
		amount, err := marketplace.NewAmount(sponsor.PaymentAsset(), delta.String())
		require.NoError(t, err)
		displayUnits[i], err = sponsor.FormatAmount(amount)
		require.NoError(t, err)
		settlementUnits[i] = delta.String()
		if bonded && i != 2 {
			free, err := miners[i].client.StakeStatus(ctx, "")
			require.NoError(t, err)
			require.Equal(t, "100000000000000000000", free.FreeWei.String(), "settlement releases the miner's stake")
		}
	}
	if !bonded {
		require.Equal(t, a.pinnedMiner1, displayUnits[0])
		require.Equal(t, a.pinnedMiner2, displayUnits[1])
	}
	t.Logf("%s %s settled reward=%q base_units=%s job=%s ledger_atoms=%v display=%q",
		n.config.label, label, formatted, wantGross, ref.Token, settlementUnits, displayUnits)
	return ref
}

func assertContractRefusal(t *testing.T, ctx context.Context, n *fixtureNode, signer marketplace.Runtimex, signature string, call func() error) {
	t.Helper()
	account, err := signer.Signer()
	require.NoError(t, err)
	wallet := common.HexToAddress(account.Token)
	before, err := n.rpc.PendingNonceAt(ctx, wallet)
	require.NoError(t, err)
	require.ErrorContains(t, call(), hexutil.Encode(crypto.Keccak256([]byte(signature))[:4]))
	after, err := n.rpc.PendingNonceAt(ctx, wallet)
	require.NoError(t, err)
	require.Equal(t, before, after, "a refused estimate may not submit a transaction")
}
